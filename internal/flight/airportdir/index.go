package airportdir

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Scope selects which airports a query may return.
type Scope int

const (
	// ScopePassenger is the default traveller scope: the source marks the airport as
	// having scheduled service and its type is large_airport, medium_airport or
	// small_airport. The flag is the upstream claim about the airport; it does not
	// mean any flight operates on a given day.
	ScopePassenger Scope = iota
	// ScopeAll is every record of the snapshot (closed airports, heliports, seaplane
	// bases, balloonports, airports without codes, ...).
	ScopeAll
)

// CodeField selects which source code a Query.Code is compared with.
type CodeField int

const (
	// CodeAny compares with the three identifying codes: IATA, ICAO and OurAirports
	// ident. GPS and local codes are never compared implicitly.
	CodeAny CodeField = iota
	CodeIATA
	CodeICAO
	CodeIdent
	CodeGPS
	CodeLocal
	numCodeFields
)

// Query describes a search. Use Normalize before Search or Fingerprint.
type Query struct {
	Scope Scope
	// Text matches (case-insensitive substring, white space folded) the airport name or its municipality.
	Text string
	// Country is an exact ISO 3166-1 alpha-2 code (the source iso_country), Region an exact
	// iso_region code such as "US-CA".
	Country string
	Region  string
	// Types, when not empty, keeps only airports whose source type is one of them.
	Types []string
	// Code is an exact code, compared case-insensitively with the field CodeField selects.
	Code      string
	CodeField CodeField
}

// Normalize folds the query into its canonical form, so equal queries have equal fingerprints.
func (q Query) Normalize() Query {
	q.Text = fold(q.Text)
	q.Country = strings.ToUpper(strings.TrimSpace(q.Country))
	q.Region = strings.ToUpper(strings.TrimSpace(q.Region))
	q.Code = strings.ToUpper(strings.TrimSpace(q.Code))
	types := make([]string, 0, len(q.Types))
	for _, t := range q.Types {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			types = append(types, t)
		}
	}
	slices.Sort(types)
	q.Types = slices.Compact(types)
	return q
}

// Fingerprint identifies a normalised query; page tokens are bound to it.
func (q Query) Fingerprint() string {
	q = q.Normalize()
	h := sha256.New()
	for _, part := range []string{strconv.Itoa(int(q.Scope)), q.Text, q.Country, q.Region,
		strings.Join(q.Types, ","), q.Code, strconv.Itoa(int(q.CodeField))} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// Match is one search or lookup result. The Airport pointer is into the shared
// index and must not be modified.
type Match struct {
	*Airport
	// InDefaultScope is true for scheduled-service large/medium/small airports.
	InDefaultScope bool
	// CountryName and RegionName come from the countries and regions tables when the code
	// resolves to exactly one row; they are empty otherwise.
	CountryName string
	RegionName  string
	// Rank is the stable position in the sort order (name, then id), the key of paging.
	Rank int
}

// Result is one page of a search.
type Result struct {
	Matches []Match
	// Total is the number of matches of the whole query, not only of this page.
	Total int
	// More is true when matches exist after this page; NextAfter is the rank to continue from.
	More      bool
	NextAfter int
}

const (
	flagDefault = 1 << iota
)

// Directory is the immutable in-memory index of one verified snapshot. It is
// safe for concurrent use.
type Directory struct {
	info     Info
	airports []Airport // ascending source id
	ids      []uint64  // parallel to airports
	flags    []uint8
	nameFold []string
	cityFold []string
	// order lists airport positions by (folded name, id); rank is its inverse.
	order []int32
	rank  []int32

	// codes[field] maps an uppercase code to the ranks (ascending) of airports that carry it.
	codes     [numCodeFields]map[string][]int32
	byCountry map[string][]int32
	byRegion  map[string][]int32

	countryName map[string]string
	regionName  map[string]string
	defaultN    int

	// The verified artifact, kept for tools that copy a version elsewhere (Content).
	manifestJSON, reportJSON []byte
	countries                []Country
	regions                  []Region
}

// inDefaultScope is the default traveller scope (#161 clarification): the source marks scheduled
// service and the type is a fixed-wing airport class. Closed fields, heliports, seaplane bases,
// balloonports and every other type stay in the snapshot and are reachable with ScopeAll.
func inDefaultScope(a *Airport) bool {
	if a.ScheduledService != "yes" {
		return false
	}
	switch a.Type {
	case "large_airport", "medium_airport", "small_airport":
		return true
	}
	return false
}

func (d *Directory) build(airports []Airport, countries []Country, regions []Region) {
	n := len(airports)
	d.airports = airports
	d.ids = make([]uint64, n)
	d.flags = make([]uint8, n)
	d.nameFold = make([]string, n)
	d.cityFold = make([]string, n)
	for i := range airports {
		a := &airports[i]
		d.ids[i], _ = strconv.ParseUint(a.ID, 10, 64) // validated while decoding
		if inDefaultScope(a) {
			d.flags[i] |= flagDefault
			d.defaultN++
		}
		d.nameFold[i] = fold(a.Name)
		d.cityFold[i] = fold(a.Municipality)
	}
	d.order = make([]int32, n)
	for i := range d.order {
		d.order[i] = int32(i)
	}
	slices.SortFunc(d.order, func(a, b int32) int {
		if c := strings.Compare(d.nameFold[a], d.nameFold[b]); c != 0 {
			return c
		}
		return cmp.Compare(d.ids[a], d.ids[b])
	})
	d.rank = make([]int32, n)
	for r, i := range d.order {
		d.rank[i] = int32(r)
	}
	for f := range d.codes {
		d.codes[f] = map[string][]int32{}
	}
	d.byCountry, d.byRegion = map[string][]int32{}, map[string][]int32{}
	// Walking in rank order keeps every posting list ascending.
	for r, i := range d.order {
		a := &airports[i]
		add := func(m map[string][]int32, key string) {
			if key != "" {
				m[key] = append(m[key], int32(r))
			}
		}
		add(d.codes[CodeIATA], strings.ToUpper(a.IATACode))
		add(d.codes[CodeICAO], strings.ToUpper(a.ICAOCode))
		add(d.codes[CodeIdent], strings.ToUpper(a.Ident))
		add(d.codes[CodeGPS], strings.ToUpper(a.GPSCode))
		add(d.codes[CodeLocal], strings.ToUpper(a.LocalCode))
		add(d.byCountry, strings.ToUpper(a.ISOCountry))
		add(d.byRegion, strings.ToUpper(a.ISORegion))
	}
	d.countryName = map[string]string{}
	seen := map[string]int{}
	for _, c := range countries {
		seen[c.Code]++
		d.countryName[c.Code] = c.Name
	}
	for code, k := range seen {
		if k > 1 {
			delete(d.countryName, code) // ambiguous: never pick a candidate
		}
	}
	d.regionName = map[string]string{}
	seen = map[string]int{}
	for _, r := range regions {
		seen[r.Code]++
		d.regionName[r.Code] = r.Name
	}
	for code, k := range seen {
		if k > 1 {
			delete(d.regionName, code)
		}
	}
}

// Info describes the snapshot.
func (d *Directory) Info() Info { return d.info }

// Len is the number of airport records, DefaultScopeLen those in ScopePassenger.
func (d *Directory) Len() int             { return len(d.airports) }
func (d *Directory) DefaultScopeLen() int { return d.defaultN }

func (d *Directory) match(i int32, rank int, a *Airport) Match {
	return Match{
		Airport: a, InDefaultScope: d.flags[i]&flagDefault != 0, Rank: rank,
		CountryName: d.countryName[a.ISOCountry], RegionName: d.regionName[a.ISORegion],
	}
}

// ByID finds an airport by its OurAirports id, regardless of scope. id must be the
// canonical decimal string.
func (d *Directory) ByID(id string) (Match, bool) {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || strconv.FormatUint(n, 10) != id {
		return Match{}, false
	}
	i, ok := slices.BinarySearch(d.ids, n)
	if !ok {
		return Match{}, false
	}
	return d.match(int32(i), int(d.rank[i]), &d.airports[i]), true
}

// Search returns the matches of q after rank `after` (-1 for the first page), at
// most limit of them (limit must be positive), in rank order. Total counts every
// match of q; one query scans at most the candidate list of its most selective
// filter, never more than the table, and returns at most limit records.
func (d *Directory) Search(q Query, after, limit int) Result {
	q = q.Normalize()
	cand, restricted := d.candidates(q)
	res := Result{}
	visit := func(r int32) {
		i := d.order[r]
		if !d.matches(i, &q) {
			return
		}
		res.Total++
		if int(r) <= after {
			return
		}
		if len(res.Matches) < limit {
			res.Matches = append(res.Matches, d.match(i, int(r), &d.airports[i]))
			res.NextAfter = int(r)
		} else {
			res.More = true
		}
	}
	if restricted {
		for _, r := range cand {
			visit(r)
		}
	} else {
		for r := range d.order {
			visit(int32(r))
		}
	}
	return res
}

// hasCode reports whether a carries q.Code in the selected field(s). The posting lists only narrow
// the scan; every condition is verified here, so they can be combined freely.
func (d *Directory) hasCode(a *Airport, q *Query) bool {
	is := func(v string) bool { return v != "" && strings.EqualFold(v, q.Code) }
	switch q.CodeField {
	case CodeIATA:
		return is(a.IATACode)
	case CodeICAO:
		return is(a.ICAOCode)
	case CodeIdent:
		return is(a.Ident)
	case CodeGPS:
		return is(a.GPSCode)
	case CodeLocal:
		return is(a.LocalCode)
	default: // CodeAny: the three identifying codes only
		return is(a.IATACode) || is(a.ICAOCode) || is(a.Ident)
	}
}

// candidates picks the smallest posting list implied by the exact-match filters.
func (d *Directory) candidates(q Query) (ranks []int32, restricted bool) {
	pick := func(list []int32) {
		if !restricted || len(list) < len(ranks) {
			ranks, restricted = list, true
		}
	}
	if q.Code != "" {
		fields := []CodeField{q.CodeField}
		if q.CodeField == CodeAny {
			fields = []CodeField{CodeIATA, CodeICAO, CodeIdent}
		}
		var merged []int32
		for _, f := range fields {
			merged = append(merged, d.codes[f][q.Code]...)
		}
		slices.Sort(merged)
		pick(slices.Compact(merged))
	}
	if q.Region != "" {
		pick(d.byRegion[q.Region])
	}
	if q.Country != "" {
		pick(d.byCountry[q.Country])
	}
	return ranks, restricted
}

func (d *Directory) matches(i int32, q *Query) bool {
	a := &d.airports[i]
	if q.Scope == ScopePassenger && d.flags[i]&flagDefault == 0 {
		return false
	}
	if q.Country != "" && !strings.EqualFold(a.ISOCountry, q.Country) {
		return false
	}
	if q.Region != "" && !strings.EqualFold(a.ISORegion, q.Region) {
		return false
	}
	if len(q.Types) > 0 && !slices.Contains(q.Types, a.Type) {
		return false
	}
	if q.Code != "" && !d.hasCode(a, q) {
		return false
	}
	if q.Text != "" && !strings.Contains(d.nameFold[i], q.Text) && !strings.Contains(d.cityFold[i], q.Text) {
		return false
	}
	return true
}

// Page token errors. ErrStaleToken covers a token from another snapshot or for another
// query: the caller has to start again from the first page.
var (
	ErrBadToken   = errors.New("page token is malformed")
	ErrStaleToken = errors.New("page token belongs to another snapshot or query; start again")
)

type pageToken struct {
	Snapshot string `json:"s"`
	Query    string `json:"q"`
	// After is a pointer so that a missing or null key is told apart from the legal value 0.
	After *int `json:"a"`
}

// PageToken makes the token that continues query q after the given rank. It binds
// the snapshot identity and the normalised query.
func (d *Directory) PageToken(q Query, after int) string {
	return NewPageToken(d.info.SnapshotID, q, after)
}

// ParsePageToken returns the rank a page token continues after; see ParseToken for the order of
// the checks.
func (d *Directory) ParsePageToken(q Query, token string) (int, error) {
	return ParseToken(d.info.SnapshotID, len(d.order), q, token)
}

// NewPageToken makes the token that continues query q after the given rank of the snapshot with
// the given identity (a SHA-256 hex digest). Every backend of the directory uses it, so a token
// has the same shape and the same binding wherever the snapshot is read from.
func NewPageToken(snapshotID string, q Query, after int) string {
	b, _ := json.Marshal(pageToken{Snapshot: snapshotID[:32], Query: q.Fingerprint(), After: &after})
	return base64.RawURLEncoding.EncodeToString(b)
}

// ParseToken returns the rank a page token continues after in the snapshot snapshotID of n
// records. The checks run in this order: the token must be well formed (ErrBadToken:
// undecodable, a missing or null key, a negative position); then it must belong to this snapshot
// and query (ErrStaleToken, whatever its position was in the other snapshot); only then is the
// position checked against this snapshot (ErrBadToken).
func ParseToken(snapshotID string, n int, q Query, token string) (int, error) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return 0, ErrBadToken
	}
	var t pageToken
	if err := json.Unmarshal(b, &t); err != nil || !hex32.MatchString(t.Snapshot) || !hex32.MatchString(t.Query) ||
		t.After == nil || *t.After < 0 {
		return 0, ErrBadToken
	}
	if t.Snapshot != snapshotID[:32] || t.Query != q.Fingerprint() {
		return 0, ErrStaleToken
	}
	if *t.After >= n {
		return 0, ErrBadToken
	}
	return *t.After, nil
}

var hex32 = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Fold lower-cases text and collapses runs of white space. It does not fold accents. It is the
// folding of Query.Text, of the name and municipality columns, and of the sort key of the ranks.
func Fold(s string) string { return fold(s) }

// fold lower-cases text and collapses runs of white space. It does not fold accents.
func fold(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), unicode.IsSpace), " ")
}
