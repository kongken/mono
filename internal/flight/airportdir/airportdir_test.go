package airportdir_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/kongken/mono/internal/flight/airportdir"
	"github.com/kongken/mono/internal/flight/airportdir/airportdirtest"
)

func load(t *testing.T, airports []airportdirtest.Airport) *airportdir.Directory {
	t.Helper()
	d, err := airportdir.Load(airportdirtest.Write(t, airports), 0)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func ids(r airportdir.Result) string {
	var out []string
	for _, m := range r.Matches {
		out = append(out, m.ID)
	}
	return strings.Join(out, ",")
}

const first, big = -1, 1000

func TestLoadsTheImportersOutput(t *testing.T) {
	files := airportdirtest.Files(t, airportdirtest.Standard())
	d, err := airportdir.Load(airportdirtest.WriteFiles(t, files), 0)
	if err != nil {
		t.Fatal(err)
	}
	all, passenger := airportdirtest.StandardCounts()
	if d.Len() != all || d.DefaultScopeLen() != passenger {
		t.Fatalf("len %d default %d, want %d %d", d.Len(), d.DefaultScopeLen(), all, passenger)
	}
	sum := sha256.Sum256(files["manifest.json"])
	info := d.Info()
	if info.SnapshotID != hex.EncodeToString(sum[:]) || info.Format != "ourairports_offline" || info.SchemaVersion != 1 {
		t.Fatalf("info = %+v", info)
	}
	if len(info.Sources) != 3 || info.Sources[0].Table != "airports" || info.Sources[0].RetrievedAt != "2026-12-14" ||
		info.Sources[0].Rows != all || info.Sources[0].License != "Public Domain" || len(info.Sources[0].InputSHA256) != 64 {
		t.Fatalf("sources = %+v", info.Sources)
	}
}

func TestDefaultScopeAndExplicitFullScope(t *testing.T) {
	d := load(t, airportdirtest.Standard())
	all, passenger := airportdirtest.StandardCounts()
	def := d.Search(airportdir.Query{}, first, big)
	if def.Total != passenger {
		t.Fatalf("default scope total = %d, want %d", def.Total, passenger)
	}
	for _, m := range def.Matches {
		if !m.InDefaultScope || m.ScheduledService != "yes" || m.Type == "closed" {
			t.Fatalf("%s (%s, %s) is outside the default scope", m.ID, m.Type, m.ScheduledService)
		}
	}
	full := d.Search(airportdir.Query{Scope: airportdir.ScopeAll}, first, big)
	if full.Total != all {
		t.Fatalf("full scope total = %d, want %d", full.Total, all)
	}
	// Closed, heliport and no-code records are in the snapshot and found when asked for.
	for _, id := range []string{"3", "4", "5", "8", "9", "11"} {
		if strings.Contains(","+ids(def)+",", ","+id+",") {
			t.Errorf("%s leaked into the default scope", id)
		}
		m, ok := d.ByID(id)
		if !ok || m.InDefaultScope {
			t.Errorf("ByID(%s) = %v, %v", id, m, ok)
		}
		if got := d.Search(airportdir.Query{Scope: airportdir.ScopeAll, Code: m.Ident, CodeField: airportdir.CodeIdent}, first, 10); ids(got) != id {
			t.Errorf("full scope ident %s = %s", m.Ident, ids(got))
		}
	}
	// A closed airport with an IATA code is absent from the default scope but reachable in the full one.
	if r := d.Search(airportdir.Query{Code: "CCC"}, first, 10); r.Total != 0 {
		t.Fatalf("closed airport in the default scope: %s", ids(r))
	}
	if r := d.Search(airportdir.Query{Code: "CCC", Scope: airportdir.ScopeAll}, first, 10); ids(r) != "3" {
		t.Fatalf("full scope CCC = %s", ids(r))
	}
	// A record without IATA/ICAO is a first-class record with empty code fields.
	m, _ := d.ByID("5")
	if m.IATACode != "" || m.ICAOCode != "" || m.GPSCode != "EPS1" || m.LocalCode != "EP1" || m.Municipality != "" {
		t.Fatalf("no-code record = %+v", m.Airport)
	}
}

func TestSourceValuesAreKeptAsText(t *testing.T) {
	d := load(t, []airportdirtest.Airport{{ID: "1", Ident: "X", Type: "small_airport", Name: "Zero Island", Scheduled: "no", Country: "ZZ", Region: "ZZ-1", Lat: "0", Lon: "-0.000"}})
	m, ok := d.ByID("1")
	if !ok || m.LatitudeDeg != "0" || m.LongitudeDeg != "-0.000" || m.ElevationFt != "" || m.HomeLink != "" {
		t.Fatalf("record = %+v", m)
	}
}

func TestCodeAmbiguityReturnsEveryCandidate(t *testing.T) {
	d := load(t, airportdirtest.Standard())
	r := d.Search(airportdir.Query{Code: "dup"}, first, 10) // case-insensitive
	if r.Total != 2 || ids(r) != "6,7" {                    // "Dup One" < "Dup Two"
		t.Fatalf("DUP = %s (total %d), want both candidates", ids(r), r.Total)
	}
	// A GPS code is not an ICAO code: Alpha is the only ICAO match, the impostor only matches GPS.
	for _, cf := range []airportdir.CodeField{airportdir.CodeICAO, airportdir.CodeAny} {
		if got := d.Search(airportdir.Query{Scope: airportdir.ScopeAll, Code: "ZAAA", CodeField: cf}, first, 10); ids(got) != "1" {
			t.Errorf("ZAAA via field %d = %s, want only 1", cf, ids(got))
		}
	}
	if got := d.Search(airportdir.Query{Scope: airportdir.ScopeAll, Code: "ZAAA", CodeField: airportdir.CodeGPS}, first, 10); ids(got) != "1,8" {
		t.Errorf("ZAAA as GPS = %s, want 1,8", ids(got))
	}
	if got := d.Search(airportdir.Query{Scope: airportdir.ScopeAll, Code: "ep1", CodeField: airportdir.CodeLocal}, first, 10); ids(got) != "5" {
		t.Errorf("local code = %s", ids(got))
	}
	// An IATA code is not matched as ICAO and vice versa.
	if got := d.Search(airportdir.Query{Code: "AAA", CodeField: airportdir.CodeICAO}, first, 10); got.Total != 0 {
		t.Errorf("IATA as ICAO = %s", ids(got))
	}
	if got := d.Search(airportdir.Query{Code: "NOPE"}, first, 10); got.Total != 0 || len(got.Matches) != 0 || got.More {
		t.Errorf("unknown code = %+v", got)
	}
	// Combined with another filter the candidates are narrowed, not replaced.
	if got := d.Search(airportdir.Query{Code: "DUP", Country: "yy"}, first, 10); ids(got) != "7" {
		t.Errorf("DUP in YY = %s", ids(got))
	}
}

func TestFilters(t *testing.T) {
	d := load(t, airportdirtest.Standard())
	for _, tc := range []struct {
		name string
		q    airportdir.Query
		want string
	}{
		{"name, white space and case folded", airportdir.Query{Text: " BETA regional"}, "2"},
		{"municipality", airportdir.Query{Text: "alphaville"}, "1"},
		{"municipality in full scope reaches the heliport", airportdir.Query{Text: "alphaville", Scope: airportdir.ScopeAll}, "1,4"},
		{"accents are not folded", airportdir.Query{Text: "zurich"}, ""},
		{"accented text matches as written (seaplane base: full scope only)", airportdir.Query{Text: "zürich", Scope: airportdir.ScopeAll}, "9"},
		{"seaplane bases are outside the default scope", airportdir.Query{Text: "zürich"}, ""},
		{"scheduled heliports are outside the default scope", airportdir.Query{Text: "hotel"}, ""},
		{"scheduled heliports are reachable in full scope", airportdir.Query{Text: "hotel", Scope: airportdir.ScopeAll}, "11"},
		{"country", airportdir.Query{Country: "xx"}, "10"},
		{"region", airportdir.Query{Region: "zz-2"}, "2"},
		{"region in full scope", airportdir.Query{Region: "ZZ-2", Scope: airportdir.ScopeAll}, "2,5,8,11"},
		{"type", airportdir.Query{Types: []string{"seaplane_base"}, Scope: airportdir.ScopeAll}, "9"},
		{"a type outside the default scope intersects to nothing", airportdir.Query{Types: []string{"seaplane_base"}}, ""},
		{"types are a set", airportdir.Query{Types: []string{"seaplane_base", "LARGE_airport"}, Scope: airportdir.ScopeAll}, "1,9"},
		{"types are a set, default scope", airportdir.Query{Types: []string{"seaplane_base", "LARGE_airport"}}, "1"},
		{"country and region", airportdir.Query{Country: "ZZ", Region: "ZZ-1", Scope: airportdir.ScopeAll}, "1,4,6,3"},
		{"nothing matches", airportdir.Query{Text: "no such airport"}, ""},
	} {
		if got := ids(d.Search(tc.q, first, big)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	// Reference names resolve only when the code names exactly one row.
	m, _ := d.ByID("1")
	if m.CountryName != "Zedland" || m.RegionName != "Zed North" {
		t.Errorf("names = %q %q", m.CountryName, m.RegionName)
	}
	m, _ = d.ByID("10")
	if m.CountryName != "" || m.RegionName != "" {
		t.Errorf("ambiguous or unknown reference resolved to %q %q", m.CountryName, m.RegionName)
	}
}

func TestOrderIsNameThenID(t *testing.T) {
	d := load(t, airportdirtest.Standard())
	r := d.Search(airportdir.Query{Text: "tie airport"}, first, 10)
	if ids(r) != "20,21,22,23,24" {
		t.Fatalf("ties = %s, want ascending ids", ids(r))
	}
	full := d.Search(airportdir.Query{Scope: airportdir.ScopeAll}, first, big)
	ranks := make([]int, len(full.Matches))
	for i, m := range full.Matches {
		ranks[i] = m.Rank
	}
	if !slices.IsSorted(ranks) {
		t.Fatal("ranks are not ascending")
	}
}

// walk pages through a query with the given page size, going through page tokens.
func walk(t *testing.T, d *airportdir.Directory, q airportdir.Query, size int) (all []string, pages int) {
	t.Helper()
	after := first
	for {
		r := d.Search(q, after, size)
		if len(r.Matches) > size {
			t.Fatalf("page of %d exceeds the limit %d", len(r.Matches), size)
		}
		pages++
		for _, m := range r.Matches {
			all = append(all, m.ID)
		}
		if !r.More {
			return all, pages
		}
		var err error
		if after, err = d.ParsePageToken(q, d.PageToken(q, r.NextAfter)); err != nil || after != r.NextAfter {
			t.Fatalf("token round trip = %d, %v", after, err)
		}
		if pages > 1000 {
			t.Fatal("paging does not terminate")
		}
	}
}

func TestPagingIsCompleteStableAndBounded(t *testing.T) {
	d := load(t, airportdirtest.Standard())
	for _, q := range []airportdir.Query{
		{},
		{Scope: airportdir.ScopeAll},
		{Text: "bulk"},
		{Country: "YY", Scope: airportdir.ScopeAll},
		{Code: "DUP"},
		{Text: "nothing at all"},
	} {
		want := d.Search(q, first, big)
		wantIDs := strings.Split(ids(want), ",")
		if ids(want) == "" {
			wantIDs = nil
		}
		for _, size := range []int{1, 7, 50, 100, big} {
			got, pages := walk(t, d, q, size)
			if !slices.Equal(got, wantIDs) {
				t.Errorf("%+v size %d: paged ids differ from the one-shot result (%d vs %d)", q, size, len(got), len(wantIDs))
			}
			if wantPages := max(1, (len(wantIDs)+size-1)/size); pages != wantPages {
				t.Errorf("%+v size %d: %d pages, want %d", q, size, pages, wantPages)
			}
		}
		if want.Total != len(wantIDs) {
			t.Errorf("%+v: total %d, but %d matches", q, want.Total, len(wantIDs))
		}
	}
	// The last page carries no continuation, and an exact multiple does not end in an empty page.
	r := d.Search(airportdir.Query{Code: "DUP"}, first, 2)
	if r.More || len(r.Matches) != 2 || r.Total != 2 {
		t.Fatalf("exact fit = %+v", r)
	}
	// One request never returns the whole table.
	if r := d.Search(airportdir.Query{Scope: airportdir.ScopeAll}, first, 100); len(r.Matches) != 100 || r.Total != d.Len() || !r.More {
		t.Fatalf("bounded page = %d matches, total %d", len(r.Matches), r.Total)
	}
}

func TestPageTokensAreBoundToSnapshotAndQuery(t *testing.T) {
	d := load(t, airportdirtest.Standard())
	q := airportdir.Query{Text: "bulk"}
	r := d.Search(q, first, 5)
	token := d.PageToken(q, r.NextAfter)
	if _, err := d.ParsePageToken(q, token); err != nil {
		t.Fatal(err)
	}
	// Equivalent spellings of the query are the same query.
	if _, err := d.ParsePageToken(airportdir.Query{Text: "  BULK "}, token); err != nil {
		t.Fatalf("normalised query rejected: %v", err)
	}
	// Another condition, scope or code field needs a restart.
	for _, other := range []airportdir.Query{{Text: "bulk", Country: "YY"}, {Text: "bulk", Scope: airportdir.ScopeAll}, {Text: "bulks"}, {}} {
		if _, err := d.ParsePageToken(other, token); !errors.Is(err, airportdir.ErrStaleToken) {
			t.Errorf("token reused for %+v: %v", other, err)
		}
	}
	// Another snapshot (different data and so a different manifest) rejects it too.
	changed := append(airportdirtest.Standard(), airportdirtest.Airport{ID: "999", Ident: "NEW", Type: "small_airport", Name: "Bulk New", Scheduled: "yes", Country: "YY", Region: "YY-1"})
	d2 := load(t, changed)
	if d2.Info().SnapshotID == d.Info().SnapshotID {
		t.Fatal("fixtures should differ")
	}
	if _, err := d2.ParsePageToken(q, token); !errors.Is(err, airportdir.ErrStaleToken) {
		t.Errorf("token from another snapshot: %v", err)
	}
	// Garbage is malformed, not stale.
	for _, bad := range []string{"%%%", "e30", "not a token", "eyJzIjoiIiwicSI6IiIsImEiOi01fQ", d.PageToken(q, 1<<20)} {
		if _, err := d.ParsePageToken(q, bad); !errors.Is(err, airportdir.ErrBadToken) {
			t.Errorf("token %q: %v", bad, err)
		}
	}
}

func TestByIDNeedsTheCanonicalSourceID(t *testing.T) {
	d := load(t, airportdirtest.Standard())
	for _, id := range []string{"", "0", "01", "+6", "6 ", "abc", "99999", "18446744073709551616"} {
		if m, ok := d.ByID(id); ok {
			t.Errorf("ByID(%q) found %s", id, m.ID)
		}
	}
	if m, ok := d.ByID("6"); !ok || m.Name != "Dup One" || m.IATACode != "DUP" {
		t.Fatalf("ByID(6) = %v %v", m, ok)
	}
}

func TestSearchRanksAreConsistentWithLookups(t *testing.T) {
	d := load(t, airportdirtest.Standard())
	r := d.Search(airportdir.Query{Scope: airportdir.ScopeAll}, first, big)
	for _, m := range r.Matches {
		if again, ok := d.ByID(m.ID); !ok || again.Rank != m.Rank {
			t.Fatalf("rank of %s differs between search and lookup", m.ID)
		}
	}
}

// Every condition has to hold: a short country/region posting list narrows the scan but never
// stands in for the code check, and the other way round.
func TestCombinedFiltersAreIntersections(t *testing.T) {
	d := load(t, airportdirtest.Standard())
	all := airportdir.ScopeAll
	for _, tc := range []struct {
		name string
		q    airportdir.Query
		want string
	}{
		// DUP is on two airports (ZZ and YY); XX holds one airport with another IATA code (XLS),
		// so the country list (1) is shorter than the code list (2).
		{"code not in the shorter country list", airportdir.Query{Code: "DUP", Country: "XX"}, ""},
		{"code not in the shorter country list, IATA", airportdir.Query{Code: "DUP", Country: "XX", CodeField: airportdir.CodeIATA}, ""},
		{"code not in the shorter country list, full scope", airportdir.Query{Code: "DUP", Country: "XX", Scope: all}, ""},
		{"other code field of the same airport", airportdir.Query{Code: "XLS", Country: "XX", CodeField: airportdir.CodeICAO}, ""},
		{"positive: code and country agree", airportdir.Query{Code: "XLS", Country: "XX"}, "10"},
		{"positive: explicit field", airportdir.Query{Code: "XLS", Country: "XX", CodeField: airportdir.CodeIATA}, "10"},
		{"code list shorter than the country list", airportdir.Query{Code: "DUP", Country: "ZZ"}, "6"},
		{"code and region", airportdir.Query{Code: "DUP", Region: "YY-1"}, "7"},
		{"code and region that has none", airportdir.Query{Code: "DUP", Region: "ZZ-2"}, ""},
		{"code, country and region disagree", airportdir.Query{Code: "DUP", Country: "ZZ", Region: "YY-1"}, ""},
		{"code, country and region agree", airportdir.Query{Code: "DUP", Country: "YY", Region: "YY-1"}, "7"},
		{"GPS code with a short country list", airportdir.Query{Code: "EPS1", Country: "XX", CodeField: airportdir.CodeGPS, Scope: all}, ""},
		{"local code with its country", airportdir.Query{Code: "EP1", Country: "ZZ", CodeField: airportdir.CodeLocal, Scope: all}, "5"},
		{"ident with a wrong region", airportdir.Query{Code: "XONE", Region: "ZZ-1", CodeField: airportdir.CodeIdent}, ""},
		{"code and text", airportdir.Query{Code: "DUP", Text: "two"}, "7"},
		{"code and a text that excludes", airportdir.Query{Code: "DUP", Text: "bulk"}, ""},
		{"code and type", airportdir.Query{Code: "DUP", Types: []string{"large_airport"}}, ""},
		{"country and region", airportdir.Query{Country: "XX", Region: "ZZ-1"}, ""},
	} {
		if got := ids(d.Search(tc.q, first, big)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	// The reported reproduction: totals agree, and paging combined filters stays complete.
	if r := d.Search(airportdir.Query{Code: "DUP", Country: "XX"}, first, 10); r.Total != 0 || len(r.Matches) != 0 || r.More {
		t.Fatalf("DUP in XX = %+v", r)
	}
	for _, q := range []airportdir.Query{
		{Code: "DUP", Country: "YY"},
		{Code: "DUP", Country: "ZZ", Scope: all},
		{Code: "DUP", Country: "XX", Scope: all},
		{Code: "DUP", Region: "ZZ-1", CodeField: airportdir.CodeIATA},
		{Code: "BULK", Country: "YY", CodeField: airportdir.CodeIdent},
		{Code: "B010", Country: "YY", CodeField: airportdir.CodeIdent},
	} {
		want := d.Search(q, first, big)
		wantIDs := strings.Split(ids(want), ",")
		if ids(want) == "" {
			wantIDs = nil
		}
		for _, size := range []int{1, 2, 5} {
			if got, _ := walk(t, d, q, size); !slices.Equal(got, wantIDs) {
				t.Errorf("%+v size %d: paged %v, want %v", q, size, got, wantIDs)
			}
		}
		if want.Total != len(wantIDs) {
			t.Errorf("%+v: total %d for %d matches", q, want.Total, len(wantIDs))
		}
	}
	// Paging across a combined filter whose pages straddle non-matching candidates.
	multi := load(t, append(airportdirtest.Standard(),
		airportdirtest.Airport{ID: "300", Ident: "M1", Type: "small_airport", Name: "Multi A", Scheduled: "yes", IATA: "MUL", Country: "ZZ", Region: "ZZ-1"},
		airportdirtest.Airport{ID: "301", Ident: "M2", Type: "small_airport", Name: "Multi B", Scheduled: "yes", IATA: "MUL", Country: "YY", Region: "YY-1"},
		airportdirtest.Airport{ID: "302", Ident: "M3", Type: "small_airport", Name: "Multi C", Scheduled: "yes", IATA: "MUL", Country: "ZZ", Region: "ZZ-1"},
		airportdirtest.Airport{ID: "303", Ident: "M4", Type: "small_airport", Name: "Multi D", Scheduled: "yes", IATA: "MUL", Country: "ZZ", Region: "ZZ-2"},
		airportdirtest.Airport{ID: "304", Ident: "M5", Type: "small_airport", Name: "Multi E", Scheduled: "yes", IATA: "MUL", Country: "ZZ", Region: "ZZ-1"}))
	q := airportdir.Query{Code: "MUL", Country: "ZZ", Region: "ZZ-1", CodeField: airportdir.CodeIATA}
	got, pages := walk(t, multi, q, 1)
	if strings.Join(got, ",") != "300,302,304" || pages != 3 {
		t.Fatalf("paged intersection = %v in %d pages", got, pages)
	}
}

func tokenParts(t *testing.T, token string) map[string]any {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func makeToken(t *testing.T, m map[string]any) string {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func TestPageTokenStructureIsCheckedBeforeVersion(t *testing.T) {
	d := load(t, airportdirtest.Standard())
	q := airportdir.Query{Scope: airportdir.ScopeAll}
	good := tokenParts(t, d.PageToken(q, 12))
	with := func(mutate func(m map[string]any)) string {
		m := map[string]any{}
		for k, v := range good {
			m[k] = v
		}
		mutate(m)
		return makeToken(t, m)
	}
	// Missing or null position is malformed, not rank 0; an explicit 0 is legal.
	for name, tok := range map[string]string{
		"missing a":     with(func(m map[string]any) { delete(m, "a") }),
		"null a":        with(func(m map[string]any) { m["a"] = nil }),
		"string a":      with(func(m map[string]any) { m["a"] = "12" }),
		"fractional a":  with(func(m map[string]any) { m["a"] = 1.5 }),
		"negative a":    with(func(m map[string]any) { m["a"] = -1 }),
		"missing s":     with(func(m map[string]any) { delete(m, "s") }),
		"missing q":     with(func(m map[string]any) { delete(m, "q") }),
		"s not a hash":  with(func(m map[string]any) { m["s"] = "x" }),
		"q not a hash":  with(func(m map[string]any) { m["q"] = nil }),
		"a beyond here": with(func(m map[string]any) { m["a"] = d.Len() }),
	} {
		if _, err := d.ParsePageToken(q, tok); !errors.Is(err, airportdir.ErrBadToken) {
			t.Errorf("%s: %v, want ErrBadToken", name, err)
		}
	}
	if after, err := d.ParsePageToken(q, with(func(m map[string]any) { m["a"] = 0 })); err != nil || after != 0 {
		t.Errorf("explicit 0 = %d, %v", after, err)
	}
	// A structurally valid token of another snapshot is stale whatever its position: rank 12 does not
	// exist in a two-row snapshot, yet the answer is "start again", not "malformed".
	tiny := load(t, small())
	for _, after := range []int{0, 1, 12, 5000} {
		if _, err := tiny.ParsePageToken(q, d.PageToken(q, after)); !errors.Is(err, airportdir.ErrStaleToken) {
			t.Errorf("rank %d from another snapshot: %v, want ErrStaleToken", after, err)
		}
	}
	// A broken token of another snapshot is still malformed, and a stale query is stale before position.
	if _, err := tiny.ParsePageToken(q, with(func(m map[string]any) { delete(m, "a") })); !errors.Is(err, airportdir.ErrBadToken) {
		t.Errorf("broken foreign token: %v", err)
	}
	if _, err := d.ParsePageToken(airportdir.Query{Text: "other"}, d.PageToken(q, d.Len()+50)); !errors.Is(err, airportdir.ErrStaleToken) {
		t.Errorf("other query with an out-of-range position: %v", err)
	}
	// Same snapshot and query, position beyond the table: malformed.
	if _, err := d.ParsePageToken(q, with(func(m map[string]any) { m["a"] = 100000 })); !errors.Is(err, airportdir.ErrBadToken) {
		t.Errorf("same-version out of range: %v", err)
	}
}
