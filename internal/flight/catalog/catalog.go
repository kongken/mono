// Package catalog builds the pilot airport catalog of the flight business from a
// local OurAirports airports.csv snapshot. It reads bytes it is given and never
// touches the network, a database or the clock, so the same input, airport list
// and metadata always produce byte-identical JSON.
package catalog

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// SchemaVersion is the version of the JSON document written by Marshal.
const SchemaVersion = 1

// OurAirports source facts that do not depend on the snapshot.
const (
	SourceName        = "OurAirports"
	SourceURL         = "https://ourairports.com/data/"
	SourceFile        = "airports.csv"
	SourceDictionary  = "https://ourairports.com/help/data-dictionary.html"
	SourceLicense     = "Public Domain"
	SourceLicenseNote = "Declared on the OurAirports data page: all data is released to the Public Domain."
)

// Diagnostic codes. Errors fail the import; warnings are kept in the output.
const (
	CodeAirportMissing     = "airport_missing"
	CodeDuplicateIATA      = "duplicate_iata"
	CodeMissingSourceID    = "missing_source_id"
	CodeMissingICAOCode    = "missing_icao_code"
	CodeMissingName        = "missing_name"
	CodeMissingCountry     = "missing_country"
	CodeInvalidCoordinates = "invalid_coordinates"
	CodeInvalidUTF8        = "invalid_utf8"

	CodeUnknownTimezone    = "unknown_timezone"
	CodeMissingServiceCity = "missing_service_city"
)

// Severity of a Diagnostic.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Diagnostic is one finding about a requested airport.
type Diagnostic struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	IATACode string `json:"iata_code"`
	// SourceIDs lists the OurAirports ids of the rows involved (all candidates
	// for a duplicate), in ascending order. Empty when no row matched.
	SourceIDs []string `json:"source_ids"`
	Message   string   `json:"message"`
}

// DiagnosticsError is returned by Import when at least one requested airport
// cannot be imported. It carries every error found, not only the first.
type DiagnosticsError struct {
	Diagnostics []Diagnostic
}

func (e *DiagnosticsError) Error() string {
	lines := make([]string, 0, len(e.Diagnostics))
	for _, d := range e.Diagnostics {
		lines = append(lines, fmt.Sprintf("%s: %s: %s", d.IATACode, d.Code, d.Message))
	}
	return fmt.Sprintf("airport import failed with %d error(s):\n%s", len(e.Diagnostics), strings.Join(lines, "\n"))
}

// Options select the airports and describe the input snapshot. Metadata the
// operator does not provide is written as null, never invented or read from the
// clock.
type Options struct {
	// Airports are the requested IATA codes (case-insensitive, at least one).
	Airports []string
	// SourceVersion is an upstream release identifier, when there is evidence of one.
	SourceVersion string
	// SnapshotDate (YYYY-MM-DD) is the date the upstream snapshot represents.
	SnapshotDate string
	// RetrievedAt (YYYY-MM-DD) is the date the file was downloaded.
	RetrievedAt string
}

// Source is the provenance of the airport rows.
type Source struct {
	Name           string  `json:"name"`
	URL            string  `json:"url"`
	File           string  `json:"file"`
	DataDictionary string  `json:"data_dictionary"`
	License        string  `json:"license"`
	LicenseNote    string  `json:"license_note"`
	Version        *string `json:"version"`
	SnapshotDate   *string `json:"snapshot_date"`
	RetrievedAt    *string `json:"retrieved_at"`
	// InputSHA256 is the SHA-256 of the exact bytes that were imported.
	InputSHA256 string `json:"input_sha256"`
}

// TimezoneSource is the provenance of the time zone names.
type TimezoneSource struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Version string `json:"version"`
	Note    string `json:"note"`
}

// Airport is one catalog entry. Membership says nothing about whether any
// route to or from it exists.
type Airport struct {
	SourceID    string  `json:"source_id"`
	IATACode    string  `json:"iata_code"`
	ICAOCode    string  `json:"icao_code"`
	Name        string  `json:"name"`
	ServiceCity string  `json:"service_city"`
	CountryCode string  `json:"country_code"`
	Latitude    float64 `json:"latitude_deg"`
	Longitude   float64 `json:"longitude_deg"`
	Timezone    string  `json:"timezone"`
}

// Catalog is the JSON document.
type Catalog struct {
	SchemaVersion  int            `json:"schema_version"`
	Source         Source         `json:"source"`
	TimezoneSource TimezoneSource `json:"timezone_source"`
	Requested      []string       `json:"requested_iata_codes"`
	Airports       []Airport      `json:"airports"`
	Warnings       []Diagnostic   `json:"warnings"`
}

var (
	iataPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// requiredColumns are read by header name; a missing column fails the import
// because no row can be interpreted without it.
var requiredColumns = []string{
	"id", "name", "latitude_deg", "longitude_deg", "iso_country",
	"municipality", "icao_code", "iata_code",
}

// NormalizeAirports validates, uppercases and de-duplicates requested IATA
// codes and returns them sorted.
func NormalizeAirports(codes []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, raw := range codes {
		code := strings.ToUpper(strings.TrimSpace(raw))
		if !iataPattern.MatchString(code) {
			return nil, fmt.Errorf("invalid IATA code %q: want three letters", raw)
		}
		if !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no airports requested")
	}
	slices.Sort(out)
	return out, nil
}

// Import builds the catalog for the requested airports from OurAirports CSV
// bytes. Rows are matched by IATA code and columns by header name; rows of
// airports that were not requested are not validated. On any error for a
// requested airport the returned error is a *DiagnosticsError and no catalog
// is returned: nothing is guessed, overwritten or silently skipped.
func Import(input []byte, opts Options) (*Catalog, error) {
	requested, err := NormalizeAirports(opts.Airports)
	if err != nil {
		return nil, err
	}
	for _, field := range []struct{ name, value string }{
		{"snapshot date", opts.SnapshotDate}, {"retrieved at", opts.RetrievedAt},
	} {
		if field.value == "" {
			continue
		}
		if _, err := time.Parse("2006-01-02", field.value); err != nil || !datePattern.MatchString(field.value) {
			return nil, fmt.Errorf("invalid %s %q: want YYYY-MM-DD", field.name, field.value)
		}
	}

	sum := sha256.Sum256(input)
	rows, err := readCandidates(input, requested)
	if err != nil {
		return nil, err
	}

	var errs, warnings []Diagnostic
	var airports []Airport
	for _, iata := range requested {
		candidates := rows[iata]
		switch {
		case len(candidates) == 0:
			errs = append(errs, Diagnostic{
				Severity: SeverityError, Code: CodeAirportMissing, IATACode: iata, SourceIDs: []string{},
				Message: "no row with this iata_code in the input",
			})
		case len(candidates) > 1:
			ids := make([]string, 0, len(candidates))
			for _, c := range candidates {
				ids = append(ids, printable(c.id))
			}
			sortIDs(ids)
			errs = append(errs, Diagnostic{
				Severity: SeverityError, Code: CodeDuplicateIATA, IATACode: iata, SourceIDs: ids,
				Message: fmt.Sprintf("%d rows share this iata_code (ids %s); not choosing one", len(ids), strings.Join(ids, ", ")),
			})
		default:
			airport, ds := buildAirport(iata, candidates[0])
			for _, d := range ds {
				if d.Severity == SeverityError {
					errs = append(errs, d)
				} else {
					warnings = append(warnings, d)
				}
			}
			if airport != nil {
				airports = append(airports, *airport)
			}
		}
	}
	// Two requested airports must not share an ICAO code or a source id either:
	// the loader refuses such a catalog, so the importer refuses to write it.
	for _, d := range duplicates(airports) {
		if d.Code == CodeDuplicateIATA {
			continue // one row per requested IATA code is already guaranteed above
		}
		var iatas, ids []string
		for _, i := range d.Indexes {
			iatas = append(iatas, airports[i].IATACode)
			ids = append(ids, airports[i].SourceID)
		}
		sortIDs(ids)
		slices.Sort(iatas)
		errs = append(errs, Diagnostic{
			Severity: SeverityError, Code: d.Code, IATACode: iatas[0], SourceIDs: ids,
			Message: fmt.Sprintf("%s %q is shared by %s (ids %s); not choosing one", d.Field, d.Key, strings.Join(iatas, ", "), strings.Join(ids, ", ")),
		})
	}
	if len(errs) > 0 {
		sortDiagnostics(errs)
		return nil, &DiagnosticsError{Diagnostics: errs}
	}
	sortDiagnostics(warnings)
	if warnings == nil {
		warnings = []Diagnostic{}
	}
	slices.SortFunc(airports, func(a, b Airport) int {
		if c := strings.Compare(a.IATACode, b.IATACode); c != 0 {
			return c
		}
		return strings.Compare(a.SourceID, b.SourceID)
	})

	return &Catalog{
		SchemaVersion: SchemaVersion,
		Source: Source{
			Name: SourceName, URL: SourceURL, File: SourceFile, DataDictionary: SourceDictionary,
			License: SourceLicense, LicenseNote: SourceLicenseNote,
			Version:      optional(opts.SourceVersion),
			SnapshotDate: optional(opts.SnapshotDate),
			RetrievedAt:  optional(opts.RetrievedAt),
			InputSHA256:  hex.EncodeToString(sum[:]),
		},
		TimezoneSource: TimezoneSource{
			Name: TimezoneSourceName, URL: TimezoneSourceURL, Version: TimezoneSourceVersion,
			Note: "Zones are assigned per airport from a reviewed table and checked against zone1970.tab; they are never derived from a UTC offset or the country alone.",
		},
		Requested: requested,
		Airports:  airports,
		Warnings:  warnings,
	}, nil
}

// Marshal renders the catalog as indented JSON with a trailing newline. The
// output depends only on the catalog value.
func (c *Catalog) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// candidate is a raw row whose iata_code was requested; fields are trimmed
// strings that still need validation.
type candidate struct {
	id, name, lat, lon, country, municipality, icao string
	// badUTF8 names the columns whose raw value is not valid UTF-8. They are
	// recorded before any case mapping or trimming, which would hide the bytes.
	badUTF8 []string
}

// readCandidates parses the CSV and returns the rows of requested airports
// keyed by IATA code. Rows that cannot be read as an airport of interest
// (other IATA codes, no IATA code, or too few fields to reach the IATA
// column) are ignored without validating any of their other fields.
func readCandidates(input []byte, requested []string) (map[string][]candidate, error) {
	input = bytes.TrimPrefix(input, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(input))
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("input is empty: missing CSV header")
		}
		return nil, fmt.Errorf("read CSV header: %w", err)
	}
	col := map[string]int{}
	for i, name := range header {
		name = strings.TrimSpace(name)
		if _, dup := col[name]; dup {
			return nil, fmt.Errorf("CSV header has duplicate column %q", name)
		}
		col[name] = i
	}
	var missing []string
	for _, name := range requiredColumns {
		if _, ok := col[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("CSV header lacks required column(s): %s", strings.Join(missing, ", "))
	}

	want := map[string]bool{}
	for _, code := range requested {
		want[code] = true
	}
	out := map[string][]candidate{}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read CSV: %w", err)
		}
		get := func(name string) string {
			if i := col[name]; i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		if col["iata_code"] >= len(rec) {
			continue
		}
		iata := strings.ToUpper(get("iata_code"))
		if !want[iata] {
			continue
		}
		c := candidate{
			id: get("id"), name: get("name"), lat: get("latitude_deg"), lon: get("longitude_deg"),
			country: strings.ToUpper(get("iso_country")), municipality: get("municipality"),
			icao: strings.ToUpper(get("icao_code")),
		}
		// Only requested rows are looked at, so an unrelated row with bad bytes stays harmless.
		for _, column := range []string{"id", "name", "iso_country", "municipality", "icao_code", "latitude_deg", "longitude_deg"} {
			if i := col[column]; i < len(rec) && !utf8.ValidString(rec[i]) {
				c.badUTF8 = append(c.badUTF8, column)
			}
		}
		out[iata] = append(out[iata], c)
	}
	return out, nil
}

// buildAirport validates one candidate with the shared airport rules (the ones
// Parse applies when a service loads the catalog). The airport is nil when any
// error diagnostic was produced.
func buildAirport(iata string, c candidate) (*Airport, []Diagnostic) {
	var ds []Diagnostic
	ids := []string{}
	if c.id != "" {
		ids = []string{printable(c.id)}
	}
	add := func(severity, code, format string, args ...any) {
		ds = append(ds, Diagnostic{
			Severity: severity, Code: code, IATACode: iata, SourceIDs: ids,
			Message: fmt.Sprintf(format, args...),
		})
	}
	// JSON would silently turn invalid bytes into U+FFFD, merging distinct values
	// (two ids 0xFF and 0xFE would both become U+FFFD), so such a row is refused.
	if len(c.badUTF8) > 0 {
		add(SeverityError, CodeInvalidUTF8, "column(s) %s contain bytes that are not valid UTF-8; the value cannot be written to JSON without changing it", strings.Join(c.badUTF8, ", "))
	}
	lat, latErr := parseCoordinate(c.lat, 90)
	lon, lonErr := parseCoordinate(c.lon, 180)
	if latErr != nil || lonErr != nil {
		// An unreadable coordinate becomes NaN so the shared range rule rejects it.
		lat, lon = math.NaN(), math.NaN()
	}
	airport := Airport{
		SourceID: c.id, IATACode: iata, ICAOCode: c.icao, Name: c.name,
		ServiceCity: c.municipality, CountryCode: c.country,
		Latitude: lat, Longitude: lon, Timezone: UnknownTimezone,
	}
	zone, reason := lookupTimezone(iata, c.country)
	airport.Timezone = zone
	for _, p := range airportProblems(airport) {
		message := p.Message
		switch p.Code {
		case CodeMissingICAOCode:
			message = "row has no icao_code (gps_code is not used instead)"
		case CodeInvalidCoordinates:
			message = fmt.Sprintf("latitude_deg=%q longitude_deg=%q are not valid decimal degrees (latitude -90..90, longitude -180..180)", c.lat, c.lon)
		}
		add(SeverityError, p.Code, "%s", message)
	}
	if len(ds) > 0 {
		return nil, ds
	}

	if c.municipality == "" {
		add(SeverityWarning, CodeMissingServiceCity, "row has no municipality; service_city is empty")
	}
	if reason != "" {
		add(SeverityWarning, CodeUnknownTimezone, "timezone is %s: %s", UnknownTimezone, timezoneReason(reason, iata, c.country))
	}
	return &airport, ds
}

func timezoneReason(reason, iata, country string) string {
	if reason == "country_mismatch" {
		return fmt.Sprintf("the reviewed mapping for %s is for another country than iso_country %q", iata, country)
	}
	return fmt.Sprintf("no reviewed IANA mapping for %s", iata)
}

func parseCoordinate(s string, limit float64) (float64, error) {
	if s == "" {
		return 0, errors.New("empty")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(v) || math.IsInf(v, 0) || v < -limit || v > limit {
		return 0, errors.New("out of range")
	}
	return v, nil
}

// sortIDs orders OurAirports ids numerically when they are numbers (they are),
// falling back to string order.
func sortIDs(ids []string) {
	slices.SortFunc(ids, func(a, b string) int {
		na, ea := strconv.ParseUint(a, 10, 64)
		nb, eb := strconv.ParseUint(b, 10, 64)
		if ea == nil && eb == nil && na != nb {
			if na < nb {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
}

func sortDiagnostics(ds []Diagnostic) {
	slices.SortFunc(ds, func(a, b Diagnostic) int {
		if c := strings.Compare(a.IATACode, b.IATACode); c != 0 {
			return c
		}
		return strings.Compare(a.Code, b.Code)
	})
}

// printable makes a raw source value safe to show in a diagnostic: invalid
// UTF-8 is shown as U+FFFD. It is for messages only, never for output data.
func printable(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }
