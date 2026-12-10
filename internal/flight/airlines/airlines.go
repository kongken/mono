// Package airlines validates and canonicalises the pilot airline catalog seed of
// the flight business (kongken/mono#135).
//
// The seed is a small, hand-maintained JSON file. Names and IATA/ICAO codes are
// leads taken from Wikidata (CC0, properties P229 and P230); operating model,
// group and hubs are filled in only with an official citation. The package only
// reads the bytes it is given: no network, no database, no clock, so the same
// input always gives the same diagnostics and the same canonical bytes.
package airlines

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// SchemaVersion is the version of the JSON document handled here.
const SchemaVersion = 1

// Wikidata source facts that every seed must state verbatim.
const (
	SourceName        = "Wikidata"
	SourceURL         = "https://www.wikidata.org/"
	SourceLicense     = "CC0 1.0"
	SourceLicenseURL  = "https://www.wikidata.org/wiki/Wikidata:Licensing"
	SourceIATAProp    = "P229"
	SourceICAOProp    = "P230"
	dateLayout        = "2006-01-02"
	OperatingUnknown  = "Unknown"
	ScopeUndetermined = "undetermined"
	ScopeExplicit     = "explicit"
)

// Operating models. Unknown is the only value that carries no evidence.
var operatingModels = []string{"LCC", "FSC", "Hybrid", "Other", OperatingUnknown}

// Evidence kinds. Wikidata and Wikipedia are never evidence for a claim.
const (
	KindAirlineOfficial = "airline_official"
	KindGroupDisclosure = "group_disclosure"
	KindRegulator       = "regulator"
	KindAirportOfficial = "airport_official"
)

// Diagnostic codes. Errors make Parse fail; warnings are returned next to the catalog.
const (
	CodeUnsupportedSchema   = "unsupported_schema_version"
	CodeInvalidSource       = "invalid_source"
	CodeInvalidScope        = "invalid_scope"
	CodeScopeUndetermined   = "scope_undetermined_with_airlines"
	CodeScopeWithoutAirline = "explicit_scope_without_airlines"
	CodeInvalidWikidataID   = "invalid_wikidata_id"
	CodeDuplicateWikidataID = "duplicate_wikidata_id"
	CodeInvalidName         = "invalid_name"
	CodeMissingCodes        = "missing_codes"
	CodeInvalidIATACode     = "invalid_iata_code"
	CodeInvalidICAOCode     = "invalid_icao_code"
	CodeDuplicateIATACode   = "duplicate_iata_code"
	CodeDuplicateICAOCode   = "duplicate_icao_code"
	CodeInvalidDate         = "invalid_date"
	CodeMissingEvidence     = "missing_evidence"
	CodeInvalidEvidence     = "invalid_evidence"
	CodeUnexpectedEvidence  = "unexpected_evidence"
	CodeInvalidOperating    = "invalid_operating_model"
	CodeInvalidGroup        = "invalid_group"
	CodeInvalidHub          = "invalid_hub"
	CodeDuplicateHub        = "duplicate_hub"
	CodeMissingPilotBasis   = "missing_pilot_basis"

	CodeMissingIATACode = "missing_iata_code"
	CodeMissingICAOCode = "missing_icao_code"
	CodeNotCanonical    = "not_canonical"
)

// Severity of a Diagnostic.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Diagnostic is one finding. Path points into the input document, using the
// input order of the airlines (for example "airlines[2].iata_code").
type Diagnostic struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Path     string `json:"path"`
	Message  string `json:"message"`
}

// DiagnosticsError is returned by Parse when the document is well-formed JSON
// but breaks at least one rule. It carries every error found, not only the first.
type DiagnosticsError struct {
	Diagnostics []Diagnostic
}

func (e *DiagnosticsError) Error() string {
	lines := make([]string, 0, len(e.Diagnostics))
	for _, d := range e.Diagnostics {
		lines = append(lines, fmt.Sprintf("%s: %s: %s", d.Path, d.Code, d.Message))
	}
	return strings.Join(lines, "\n")
}

// Catalog is the seed document.
type Catalog struct {
	SchemaVersion int       `json:"schema_version"`
	Source        Source    `json:"source"`
	Scope         Scope     `json:"scope"`
	Airlines      []Airline `json:"airlines"`
}

// Source describes the CC0 structured data the names and codes are leads from.
type Source struct {
	Name         string `json:"name"`
	URL          string `json:"url"`
	License      string `json:"license"`
	LicenseURL   string `json:"license_url"`
	IATAProperty string `json:"iata_property"`
	ICAOProperty string `json:"icao_property"`
}

// Scope states which airlines the seed may contain. Status "undetermined" means
// no verified pilot list exists yet: the airline list must then be empty, so a
// made-up list cannot pass as coverage. Basis names the list (when explicit) or
// the dependency and the gap (when undetermined).
type Scope struct {
	Status     string `json:"status"`
	Basis      string `json:"basis"`
	ReviewedAt string `json:"reviewed_at"`
}

// Airline is one operating airline. Two airlines of the same group are two
// entries; nothing is inferred from brand, code sharing or marketing codes.
type Airline struct {
	// Wikidata (CC0) fields.
	WikidataID         string  `json:"wikidata_id"`
	Name               string  `json:"name"`
	IATACode           *string `json:"iata_code"`
	ICAOCode           *string `json:"icao_code"`
	WikidataReviewedAt string  `json:"wikidata_reviewed_at"`

	// Manually verified fields; each carries its own citation.
	PilotBasis     Claim   `json:"pilot_basis"`
	OperatingModel Claim   `json:"operating_model"`
	Group          *Claim  `json:"group"`
	Hubs           []Claim `json:"hubs"`
}

// Claim is a value together with the evidence it rests on. Evidence is null
// exactly when the value is Unknown.
type Claim struct {
	Value    string    `json:"value"`
	Evidence *Evidence `json:"evidence"`
}

// Evidence cites an official source: the page, what kind of source it is, the
// date the statement applies to and the date it was reviewed.
//
// AsOf is the date the source says its statement applies to. Many official
// pages give none; then AsOf is null (the canonical form; an empty string is
// read as null and rewritten). A review date is never a substitute: ReviewedAt
// is always required and says only when a person checked the page.
type Evidence struct {
	Kind       string  `json:"kind"`
	SourceURL  string  `json:"source_url"`
	AsOf       *string `json:"as_of"`
	ReviewedAt string  `json:"reviewed_at"`
}

// Parse decodes, normalises and validates a seed. On success the returned
// catalog is canonical (normalised codes, stable order) and the warnings are
// returned beside it. Malformed JSON gives a plain error; rule violations give
// a *DiagnosticsError listing every one of them.
func Parse(data []byte) (*Catalog, []Diagnostic, error) {
	if !utf8.Valid(data) {
		return nil, nil, errors.New("airline seed is not valid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c Catalog
	if err := dec.Decode(&c); err != nil {
		return nil, nil, fmt.Errorf("decode airline seed: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, nil, errors.New("decode airline seed: unexpected data after the JSON document")
	}

	v := &validator{}
	v.catalog(&c)
	if len(v.errs) > 0 {
		return nil, nil, &DiagnosticsError{Diagnostics: v.errs}
	}
	sortCatalog(&c)
	warnings := v.warns
	if canon, err := Marshal(&c); err != nil {
		return nil, nil, err
	} else if !bytes.Equal(canon, data) {
		warnings = append(warnings, Diagnostic{
			Severity: SeverityWarning, Code: CodeNotCanonical, Path: "",
			Message: "the file is not in canonical form (normalised codes, stable order, two-space indent); rewrite it with -canonical",
		})
	}
	return &c, warnings, nil
}

// Marshal writes the canonical form: two-space indent, no HTML escaping, a
// trailing newline, empty lists as [] and absent values as null.
func Marshal(c *Catalog) ([]byte, error) {
	out := *c
	if out.Airlines == nil {
		out.Airlines = []Airline{}
	}
	out.Airlines = slices.Clone(out.Airlines)
	for i := range out.Airlines {
		if out.Airlines[i].Hubs == nil {
			out.Airlines[i].Hubs = []Claim{}
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(&out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// normalizeCode trims and upper-cases an airline designator.
func normalizeCode(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

var (
	wikidataIDRe = regexp.MustCompile(`^Q[1-9][0-9]*$`)
	iataRe       = regexp.MustCompile(`^[A-Z0-9]{2}$`)
	icaoRe       = regexp.MustCompile(`^[A-Z]{3}$`)
	airportRe    = regexp.MustCompile(`^[A-Z]{3}$`)
)

type validator struct {
	errs  []Diagnostic
	warns []Diagnostic
}

func (v *validator) err(path, code, format string, args ...any) {
	v.errs = append(v.errs, Diagnostic{Severity: SeverityError, Code: code, Path: path, Message: fmt.Sprintf(format, args...)})
}

func (v *validator) warn(path, code, format string, args ...any) {
	v.warns = append(v.warns, Diagnostic{Severity: SeverityWarning, Code: code, Path: path, Message: fmt.Sprintf(format, args...)})
}

func (v *validator) catalog(c *Catalog) {
	if c.SchemaVersion != SchemaVersion {
		v.err("schema_version", CodeUnsupportedSchema, "schema_version is %d, want %d", c.SchemaVersion, SchemaVersion)
	}
	want := Source{
		Name: SourceName, URL: SourceURL, License: SourceLicense, LicenseURL: SourceLicenseURL,
		IATAProperty: SourceIATAProp, ICAOProperty: SourceICAOProp,
	}
	if c.Source != want {
		v.err("source", CodeInvalidSource, "source must state the Wikidata CC0 source verbatim: %+v", want)
	}

	c.Scope.Status = strings.TrimSpace(c.Scope.Status)
	c.Scope.Basis = strings.TrimSpace(c.Scope.Basis)
	switch c.Scope.Status {
	case ScopeUndetermined, ScopeExplicit:
	default:
		v.err("scope.status", CodeInvalidScope, "scope.status must be %q or %q, got %q", ScopeUndetermined, ScopeExplicit, c.Scope.Status)
	}
	if !validText(c.Scope.Basis) {
		v.err("scope.basis", CodeInvalidScope, "scope.basis is required: name the verified pilot list, or the dependency and gap")
	}
	c.Scope.ReviewedAt = v.date("scope.reviewed_at", c.Scope.ReviewedAt)
	switch {
	case c.Scope.Status == ScopeUndetermined && len(c.Airlines) > 0:
		v.err("airlines", CodeScopeUndetermined, "scope is undetermined, so the seed must list no airlines; a made-up list would pass as coverage")
	case c.Scope.Status == ScopeExplicit && len(c.Airlines) == 0:
		v.err("airlines", CodeScopeWithoutAirline, "scope is explicit but no airline is listed")
	}

	seenID := map[string]int{}
	seenIATA := map[string]int{}
	seenICAO := map[string]int{}
	for i := range c.Airlines {
		v.airline(i, &c.Airlines[i], seenID, seenIATA, seenICAO)
	}
}

func (v *validator) airline(i int, a *Airline, seenID, seenIATA, seenICAO map[string]int) {
	p := fmt.Sprintf("airlines[%d]", i)

	a.WikidataID = strings.ToUpper(strings.TrimSpace(a.WikidataID))
	if !wikidataIDRe.MatchString(a.WikidataID) {
		v.err(p+".wikidata_id", CodeInvalidWikidataID, "%q is not a Wikidata entity id like Q123", a.WikidataID)
	} else if j, dup := seenID[a.WikidataID]; dup {
		v.err(p+".wikidata_id", CodeDuplicateWikidataID, "%s is already used by airlines[%d]", a.WikidataID, j)
	} else {
		seenID[a.WikidataID] = i
	}

	a.Name = strings.TrimSpace(a.Name)
	if !validText(a.Name) {
		v.err(p+".name", CodeInvalidName, "name is required, single-line and free of control characters")
	}

	a.IATACode = v.code(p+".iata_code", a.IATACode, iataRe, CodeInvalidIATACode, "two letters or digits", seenIATA, CodeDuplicateIATACode, i)
	if a.IATACode != nil && !strings.ContainsAny(*a.IATACode, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		v.err(p+".iata_code", CodeInvalidIATACode, "%q has no letter", *a.IATACode)
	}
	a.ICAOCode = v.code(p+".icao_code", a.ICAOCode, icaoRe, CodeInvalidICAOCode, "three letters", seenICAO, CodeDuplicateICAOCode, i)
	switch {
	case a.IATACode == nil && a.ICAOCode == nil:
		v.err(p, CodeMissingCodes, "an airline needs at least one of iata_code and icao_code; nothing is invented")
	case a.IATACode == nil:
		v.warn(p+".iata_code", CodeMissingIATACode, "no IATA code recorded for %s; left null, not guessed", a.WikidataID)
	case a.ICAOCode == nil:
		v.warn(p+".icao_code", CodeMissingICAOCode, "no ICAO code recorded for %s; left null, not guessed", a.WikidataID)
	}

	a.WikidataReviewedAt = v.date(p+".wikidata_reviewed_at", a.WikidataReviewedAt)

	// Why the airline is in the pilot: a short statement with an official citation.
	a.PilotBasis.Value = strings.TrimSpace(a.PilotBasis.Value)
	if !validText(a.PilotBasis.Value) {
		v.err(p+".pilot_basis.value", CodeMissingPilotBasis, "pilot_basis.value must say why this airline is in the pilot list")
	}
	v.evidence(p+".pilot_basis", a.PilotBasis.Evidence, true, KindAirlineOfficial, KindGroupDisclosure, KindRegulator, KindAirportOfficial)

	// Operating model.
	om := &a.OperatingModel
	om.Value = canonicalChoice(om.Value, operatingModels)
	switch {
	case om.Value == "":
		v.err(p+".operating_model.value", CodeInvalidOperating, "operating_model must be one of %s", strings.Join(operatingModels, ", "))
	case om.Value == OperatingUnknown:
		if om.Evidence != nil {
			v.err(p+".operating_model.evidence", CodeUnexpectedEvidence, "Unknown carries no evidence; set evidence to null")
		}
	default:
		v.evidence(p+".operating_model", om.Evidence, true, KindAirlineOfficial, KindGroupDisclosure, KindRegulator)
	}

	// Group: null when unknown.
	if a.Group != nil {
		a.Group.Value = strings.TrimSpace(a.Group.Value)
		if !validText(a.Group.Value) {
			v.err(p+".group.value", CodeInvalidGroup, "group.value is required; use null when the group is unknown")
		}
		v.evidence(p+".group", a.Group.Evidence, true, KindAirlineOfficial, KindGroupDisclosure, KindRegulator)
	}

	// Hubs: empty when unknown.
	seenHub := map[string]int{}
	for h := range a.Hubs {
		hp := fmt.Sprintf("%s.hubs[%d]", p, h)
		hub := &a.Hubs[h]
		hub.Value = strings.ToUpper(strings.TrimSpace(hub.Value))
		if !airportRe.MatchString(hub.Value) {
			v.err(hp+".value", CodeInvalidHub, "%q is not an airport IATA code of three letters", hub.Value)
		} else if j, dup := seenHub[hub.Value]; dup {
			v.err(hp+".value", CodeDuplicateHub, "hub %s is already listed at hubs[%d]", hub.Value, j)
		} else {
			seenHub[hub.Value] = h
		}
		v.evidence(hp, hub.Evidence, true, KindAirlineOfficial, KindGroupDisclosure, KindRegulator)
	}
}

// code normalises an optional code, checks its shape and records it for the
// duplicate check. A value that is present but empty is an error: absence is null.
func (v *validator) code(path string, in *string, re *regexp.Regexp, invalid, shape string, seen map[string]int, dupCode string, i int) *string {
	if in == nil {
		return nil
	}
	norm := normalizeCode(*in)
	if !re.MatchString(norm) {
		v.err(path, invalid, "%q is not %s; use null when the code is unknown", *in, shape)
		return &norm
	}
	if j, dup := seen[norm]; dup {
		v.err(path, dupCode, "%s is already used by airlines[%d]; same code on two entries is a conflict, resolve it instead of picking one", norm, j)
	} else {
		seen[norm] = i
	}
	return &norm
}

// evidence checks a citation. required says a nil citation is an error.
func (v *validator) evidence(path string, e *Evidence, required bool, kinds ...string) {
	if e == nil {
		if required {
			v.err(path+".evidence", CodeMissingEvidence, "evidence is required: cite an official source, or use Unknown/null when there is none")
		}
		return
	}
	if !slices.Contains(kinds, e.Kind) {
		v.err(path+".evidence.kind", CodeInvalidEvidence, "kind %q is not one of %s", e.Kind, strings.Join(kinds, ", "))
	}
	e.SourceURL = strings.TrimSpace(e.SourceURL)
	if msg := checkSourceURL(e.SourceURL); msg != "" {
		v.err(path+".evidence.source_url", CodeInvalidEvidence, "%s", msg)
	}
	if e.AsOf != nil {
		if trimmed := strings.TrimSpace(*e.AsOf); trimmed == "" {
			e.AsOf = nil // unknown: canonical null
		} else {
			trimmed = v.date(path+".evidence.as_of", trimmed)
			e.AsOf = &trimmed
		}
	}
	e.ReviewedAt = v.date(path+".evidence.reviewed_at", e.ReviewedAt)
}

// date returns the trimmed value; it must be a real YYYY-MM-DD date.
func (v *validator) date(path, s string) string {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(dateLayout, s); err != nil || t.Format(dateLayout) != s {
		v.err(path, CodeInvalidDate, "%q is not a YYYY-MM-DD date", s)
	}
	return s
}

// checkSourceURL returns "" for an acceptable citation URL. Wikidata and
// Wikipedia supply names and codes only; they are not evidence for the
// classification, group or hubs.
func checkSourceURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.ContainsAny(raw, " \t\r\n") {
		return fmt.Sprintf("source_url %q must be an absolute https URL", raw)
	}
	host := strings.ToLower(u.Hostname())
	for _, banned := range []string{"wikidata.org", "wikipedia.org"} {
		if host == banned || strings.HasSuffix(host, "."+banned) {
			return fmt.Sprintf("source_url host %s is not an official source for this claim", host)
		}
	}
	return ""
}

func validText(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return false
		}
	}
	return true
}

// canonicalChoice returns the member of choices equal to s ignoring case and
// surrounding spaces, or "" when there is none.
func canonicalChoice(s string, choices []string) string {
	s = strings.TrimSpace(s)
	for _, c := range choices {
		if strings.EqualFold(s, c) {
			return c
		}
	}
	return ""
}

// sortCatalog gives the stable order: airlines by IATA code (missing last),
// then ICAO code (missing last), then Wikidata id; hubs by airport code.
func sortCatalog(c *Catalog) {
	slices.SortFunc(c.Airlines, func(a, b Airline) int {
		if x := cmpOptional(a.IATACode, b.IATACode); x != 0 {
			return x
		}
		if x := cmpOptional(a.ICAOCode, b.ICAOCode); x != 0 {
			return x
		}
		return strings.Compare(a.WikidataID, b.WikidataID)
	})
	for i := range c.Airlines {
		slices.SortFunc(c.Airlines[i].Hubs, func(a, b Claim) int { return strings.Compare(a.Value, b.Value) })
	}
}

func cmpOptional(a, b *string) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return strings.Compare(*a, *b)
}
