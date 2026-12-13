package airlines

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func seedIndex(t *testing.T) *Index {
	t.Helper()
	l, err := LoadFile("seed/airlines.pilot.json")
	if err != nil {
		t.Fatal(err)
	}
	return NewIndex(l.Catalog, l.SHA256)
}

func iatas(as []Airline) string {
	var out []string
	for _, a := range as {
		if a.IATACode == nil {
			out = append(out, "-")
		} else {
			out = append(out, *a.IATACode)
		}
	}
	return strings.Join(out, ",")
}

func TestLoadFileDigestAndWarnings(t *testing.T) {
	l, err := LoadFile("seed/airlines.pilot.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.SHA256) != 64 || len(l.Catalog.Airlines) != 23 || len(l.Warnings) != 0 {
		t.Fatalf("loaded = %d airlines, digest %q, warnings %+v", len(l.Catalog.Airlines), l.SHA256, l.Warnings)
	}
	// A seed that only differs by format loads with the warning and a different digest.
	data := readFile(t, "seed/airlines.pilot.json")
	path := filepath.Join(t.TempDir(), "plain.json")
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(data), "  \"", "\t\"")), 0o600); err != nil {
		t.Fatal(err)
	}
	l2, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if l2.SHA256 == l.SHA256 || len(l2.Warnings) != 1 || l2.Warnings[0].Code != CodeNotCanonical {
		t.Fatalf("reformatted seed: digest equal %v, warnings %+v", l2.SHA256 == l.SHA256, l2.Warnings)
	}
}

func TestLoadFileRefusesBadSeeds(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadFile(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("missing file accepted")
	}
	// An invalid seed is refused as a whole: here a duplicated IATA code.
	c := synthetic(t)
	c.Airlines[1].IATACode = c.Airlines[0].IATACode
	path := filepath.Join(dir, "dup.json")
	if err := os.WriteFile(path, mustJSON(t, c), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadFile(path)
	if err == nil || !strings.Contains(err.Error(), CodeDuplicateIATACode) {
		t.Fatalf("duplicate seed: %v", err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(bad); err == nil {
		t.Fatal("truncated JSON accepted")
	}
}

func TestIndexLookupByCode(t *testing.T) {
	ix := seedIndex(t)
	if ix.Len() != 23 || len(ix.SHA256()) != 64 || ix.Info().Scope.Status != ScopeExplicit || len(ix.Info().Airlines) != 0 {
		t.Fatalf("index: len %d info %+v", ix.Len(), ix.Info())
	}
	byIATA, ok := ix.ByIATA(" cx ")
	if !ok || byIATA.Name != "Cathay Pacific" {
		t.Fatalf("ByIATA = %+v %v", byIATA, ok)
	}
	byICAO, ok := ix.ByICAO("cpa")
	if !ok || byICAO.WikidataID != byIATA.WikidataID {
		t.Fatalf("ByICAO = %+v %v", byICAO, ok)
	}
	// Designators with a digit work, and neither lookup guesses.
	if a, ok := ix.ByIATA("5j"); !ok || a.Name != "Cebu Pacific" {
		t.Fatalf("5J = %+v %v", a, ok)
	}
	for _, miss := range []string{"ZZ", "", "CPA"} {
		if _, ok := ix.ByIATA(miss); ok {
			t.Errorf("ByIATA(%q) found something", miss)
		}
	}
	if _, ok := ix.ByICAO("ZZZ"); ok {
		t.Error("ByICAO(ZZZ) found something")
	}
}

func TestIndexSearch(t *testing.T) {
	ix := seedIndex(t)
	all, total := ix.Search("", 100)
	if total != 23 || len(all) != 23 || !slices.IsSortedFunc(all, func(a, b Airline) int { return strings.Compare(*a.IATACode, *b.IATACode) }) {
		t.Fatalf("empty query: total %d, order %s", total, iatas(all))
	}
	capped, total := ix.Search("", 5)
	if total != 23 || len(capped) != 5 || iatas(capped) != iatas(all[:5]) {
		t.Fatalf("limit: total %d got %s", total, iatas(capped))
	}
	// Name: case-insensitive substring with collapsed white space.
	if got, total := ix.Search("  china   EASTERN ", 10); total != 1 || iatas(got) != "MU" {
		t.Fatalf("name search = %s (%d)", iatas(got), total)
	}
	if got, total := ix.Search("airlines", 100); total < 5 || len(got) != total {
		t.Fatalf("substring search total %d", total)
	}
	// Codes: equality with the IATA or ICAO designator, any case.
	for q, want := range map[string]string{"sq": "SQ", "5j": "5J", "ceb": "5J"} {
		if got, total := ix.Search(q, 10); total != 1 || iatas(got) != want {
			t.Errorf("Search(%q) = %s (%d), want %s", q, iatas(got), total, want)
		}
	}
	// A partial code is not a code match, and no match is an empty result, not an error.
	if got, total := ix.Search("zzz", 10); total != 0 || len(got) != 0 {
		t.Fatalf("no match: %v %d", got, total)
	}
	// A designator can also be a name fragment: SIA is Singapore Airlines' ICAO code and sits inside
	// "Malaysia", "Asiana" and "AirAsia". Both kinds of match are listed once, in catalog order.
	if got, total := ix.Search("SIA", 100); total != 4 || iatas(got) != "AK,MH,OZ,SQ" {
		t.Fatalf("SIA = %s (%d)", iatas(got), total)
	}
}

func TestIndexWithoutCodesAndEmptyCatalog(t *testing.T) {
	c := synthetic(t)
	c.Airlines[0].IATACode = nil
	data := mustJSON(t, c)
	parsed, _, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	ix := NewIndex(parsed, "x")
	all, _ := ix.Search("", 100)
	if got := iatas(all); !strings.HasSuffix(got, ",-") {
		t.Fatalf("airlines without IATA must sort last: %s", got)
	}
	empty := NewIndex(&Catalog{Scope: Scope{Status: ScopeUndetermined}}, "x")
	if got, total := empty.Search("", 10); total != 0 || len(got) != 0 || empty.Len() != 0 {
		t.Fatalf("empty: %v %d", got, total)
	}
}
