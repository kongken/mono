package catalog_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kongken/mono/internal/flight/catalog"
)

// loadGolden parses the importer's own golden output: the loader must accept what
// the importer writes.
func loadGolden(t *testing.T, name string) *catalog.Catalog {
	t.Helper()
	c, err := catalog.Parse(readFixture(t, name))
	if err != nil {
		t.Fatalf("Parse(%s): %v", name, err)
	}
	return c
}

func TestParseAcceptsTheImporterOutput(t *testing.T) {
	c := loadGolden(t, "pilot.golden.json")
	if len(c.Airports) != 6 || c.Source.Name != "OurAirports" || c.TimezoneSource.Version == "" {
		t.Fatalf("unexpected catalog: %+v", c)
	}
	// An importer output with warnings and "unknown" zones loads as it is.
	w := loadGolden(t, "warnings.golden.json")
	zones := map[string]string{}
	for _, a := range w.Airports {
		zones[a.IATACode] = a.Timezone
	}
	if zones["NRT"] != catalog.UnknownTimezone || zones["TPE"] != catalog.UnknownTimezone || zones["SIN"] != "Asia/Singapore" {
		t.Fatalf("zones changed on load: %v", zones)
	}
	if w.Source.Version != nil || w.Source.SnapshotDate != nil || w.Source.RetrievedAt != nil {
		t.Fatal("null metadata was invented on load")
	}
}

func TestLoadFile(t *testing.T) {
	c, err := catalog.LoadFile(filepath.Join("testdata", "pilot.golden.json"))
	if err != nil || len(c.Airports) != 6 {
		t.Fatalf("%v %v", c, err)
	}
	if _, err = catalog.LoadFile(filepath.Join(t.TempDir(), "missing.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a missing file must be reported as missing, got %v", err)
	}
}

// mutate re-encodes the golden catalog after change and parses it again.
func mutate(t *testing.T, change func(*catalog.Catalog)) error {
	t.Helper()
	c := loadGolden(t, "pilot.golden.json")
	change(c)
	data, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	_, err = catalog.Parse(data)
	return err
}

func TestParseRefusesInvalidCatalogs(t *testing.T) {
	str := func(s string) *string { return &s }
	for name, tc := range map[string]struct {
		change func(*catalog.Catalog)
		want   string
	}{
		"duplicate iata":      {func(c *catalog.Catalog) { c.Airports[1].IATACode = c.Airports[0].IATACode }, "duplicate iata_code"},
		"duplicate icao":      {func(c *catalog.Catalog) { c.Airports[1].ICAOCode = c.Airports[0].ICAOCode }, "duplicate icao_code"},
		"duplicate source id": {func(c *catalog.Catalog) { c.Airports[1].SourceID = c.Airports[0].SourceID }, "duplicate source_id"},
		"empty":               {func(c *catalog.Catalog) { c.Airports = nil }, "airports is empty"},
		"schema version":      {func(c *catalog.Catalog) { c.SchemaVersion = 2 }, "schema_version is 2"},
		"missing source":      {func(c *catalog.Catalog) { c.Source.Name = "" }, "source.name"},
		"bad digest":          {func(c *catalog.Catalog) { c.Source.InputSHA256 = "abc" }, "input_sha256"},
		"bad snapshot date":   {func(c *catalog.Catalog) { c.Source.SnapshotDate = str("yesterday") }, "snapshot_date"},
		"bad iata":            {func(c *catalog.Catalog) { c.Airports[0].IATACode = "hk" }, "iata_code"},
		"missing icao":        {func(c *catalog.Catalog) { c.Airports[0].ICAOCode = "" }, "icao_code"},
		"missing source_id":   {func(c *catalog.Catalog) { c.Airports[0].SourceID = "" }, "source_id is empty"},
		"missing name":        {func(c *catalog.Catalog) { c.Airports[0].Name = " " }, "name is empty"},
		"missing country":     {func(c *catalog.Catalog) { c.Airports[0].CountryCode = "" }, "country_code"},
		"latitude range":      {func(c *catalog.Catalog) { c.Airports[0].Latitude = 91 }, "not valid decimal degrees"},
		"longitude range":     {func(c *catalog.Catalog) { c.Airports[0].Longitude = -181 }, "not valid decimal degrees"},
		"empty timezone":      {func(c *catalog.Catalog) { c.Airports[0].Timezone = "" }, "timezone"},
		"offset timezone":     {func(c *catalog.Catalog) { c.Airports[0].Timezone = "UTC+8" }, "not an IANA zone"},
		"local timezone":      {func(c *catalog.Catalog) { c.Airports[0].Timezone = "Local" }, "timezone"},
		"made-up timezone":    {func(c *catalog.Catalog) { c.Airports[0].Timezone = "Asia/Atlantis" }, "not an IANA zone"},
	} {
		t.Run(name, func(t *testing.T) {
			err := mutate(t, tc.change)
			var le *catalog.LoadError
			if !errors.As(err, &le) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want a LoadError mentioning %q", err, tc.want)
			}
		})
	}
}

func TestParseRefusesMalformedDocuments(t *testing.T) {
	good := readFixture(t, "pilot.golden.json")
	for name, data := range map[string][]byte{
		"empty file":      nil,
		"not json":        []byte("airports"),
		"truncated":       good[:len(good)/2],
		"unknown field":   bytes.Replace(good, []byte(`"schema_version": 1,`), []byte(`"schema_version": 1, "surprise": true,`), 1),
		"trailing data":   append(append([]byte{}, good...), []byte(`{}`)...),
		"wrong type":      bytes.Replace(good, []byte(`"latitude_deg": 13.6811`), []byte(`"latitude_deg": "13.6811"`), 1),
		"missing airport": []byte(`{"schema_version":1}`),
	} {
		if c, err := catalog.Parse(data); err == nil {
			t.Errorf("%s: Parse succeeded: %+v", name, c)
		}
	}
}

func TestParseListsEveryProblemWithABound(t *testing.T) {
	err := mutate(t, func(c *catalog.Catalog) {
		for i := range c.Airports {
			c.Airports[i].Name = ""
			c.Airports[i].CountryCode = ""
			c.Airports[i].Timezone = ""
			c.Airports[i].Longitude = 999
		}
	})
	var le *catalog.LoadError
	if !errors.As(err, &le) {
		t.Fatalf("error = %v", err)
	}
	if len(le.Problems) != 20 || le.More != 4 {
		t.Fatalf("problems = %d (+%d more), want 20 listed and 4 more (6 airports x 4 problems)", len(le.Problems), le.More)
	}
	if !strings.Contains(err.Error(), fmt.Sprintf("and %d more", le.More)) {
		t.Fatalf("error text does not say how many were left out: %v", err)
	}
}

func testIndex(t *testing.T) *catalog.Index {
	t.Helper()
	return catalog.NewIndex(loadGolden(t, "pilot.golden.json"))
}

func TestIndexLooksUpTheSameRecordByIATAAndICAO(t *testing.T) {
	ix := testIndex(t)
	byIATA, ok1 := ix.ByIATA("HKG")
	byICAO, ok2 := ix.ByICAO("VHHH")
	if !ok1 || !ok2 || byIATA != byICAO || byIATA.Timezone != "Asia/Hong_Kong" || byIATA.CountryCode != "HK" {
		t.Fatalf("HKG %+v (%v) vs VHHH %+v (%v)", byIATA, ok1, byICAO, ok2)
	}
	if a, ok := ix.ByIATA(" hkg "); !ok || a != byIATA {
		t.Fatal("lookup is not case-insensitive")
	}
	if _, ok := ix.ByIATA("VHHH"); ok {
		t.Fatal("an ICAO code matched the IATA index")
	}
	if _, ok := ix.ByICAO("HKG"); ok {
		t.Fatal("an IATA code matched the ICAO index")
	}
	if _, ok := ix.ByIATA("NRT"); ok {
		t.Fatal("an airport that was not loaded was found")
	}
}

func TestIndexSearch(t *testing.T) {
	ix := testIndex(t)
	codes := func(as []catalog.Airport) string {
		var out []string
		for _, a := range as {
			out = append(out, a.IATACode)
		}
		return strings.Join(out, ",")
	}
	all, total := ix.Search("", 100)
	if codes(all) != "BKK,CAN,HKG,SIN,SZX,TPE" || total != 6 {
		t.Fatalf("empty query = %s (%d), want the whole catalog in IATA order", codes(all), total)
	}
	for query, want := range map[string]string{
		"shenzhen":      "SZX", // service city
		"SHENZHEN":      "SZX", // case-insensitive
		"  hong   kong": "HKG", // white space collapsed
		"international": "CAN,HKG,SZX,TPE",
		"airport":       "BKK,CAN,HKG,SIN,SZX,TPE", // name
		"guangzhou":     "CAN",
		"taoyuan":       "TPE",
		"no such place": "",
	} {
		got, n := ix.Search(query, 100)
		if codes(got) != want || n != len(got) {
			t.Errorf("Search(%q) = %s (%d), want %s", query, codes(got), n, want)
		}
	}
	// The limit truncates but the total is still counted.
	got, n := ix.Search("international", 2)
	if codes(got) != "CAN,HKG" || n != 4 {
		t.Fatalf("limited search = %s (%d)", codes(got), n)
	}
	// Repeated calls give the same answer.
	again, _ := ix.Search("international", 2)
	if codes(again) != codes(got) {
		t.Fatal("search is not stable")
	}
}

func TestIndexIsIndependentOfTheCatalogItWasBuiltFrom(t *testing.T) {
	c := loadGolden(t, "pilot.golden.json")
	ix := catalog.NewIndex(c)
	c.Airports[0].Name = "changed"
	c.Airports[0], c.Airports[1] = c.Airports[1], c.Airports[0]
	if a, _ := ix.ByIATA("BKK"); a.Name == "changed" {
		t.Fatal("the index shares storage with its input")
	}
	if info := ix.Info(); info.Source.Name != "OurAirports" || len(info.Airports) != 0 || ix.Len() != 6 {
		t.Fatalf("info = %+v", info)
	}
}

// editFirstAirport decodes the golden document generically, lets change edit the
// first airport's JSON object and returns the re-encoded document, so a test can
// delete a key or write null, which the Go types cannot express.
func editFirstAirport(t *testing.T, change func(map[string]any)) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(readFixture(t, "pilot.golden.json"), &doc); err != nil {
		t.Fatal(err)
	}
	change(doc["airports"].([]any)[0].(map[string]any))
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestParseTellsMissingAndNullCoordinatesFromZero(t *testing.T) {
	for _, key := range []string{"latitude_deg", "longitude_deg"} {
		t.Run(key+" missing", func(t *testing.T) {
			_, err := catalog.Parse(editFirstAirport(t, func(a map[string]any) { delete(a, key) }))
			var le *catalog.LoadError
			if !errors.As(err, &le) || !strings.Contains(err.Error(), key+" is missing or null") {
				t.Fatalf("a deleted %s was accepted or misreported: %v", key, err)
			}
			if strings.Contains(err.Error(), "not valid decimal degrees") {
				t.Fatalf("a missing coordinate was also judged as the placeholder 0: %v", err)
			}
		})
		t.Run(key+" null", func(t *testing.T) {
			_, err := catalog.Parse(editFirstAirport(t, func(a map[string]any) { a[key] = nil }))
			if err == nil || !strings.Contains(err.Error(), key+" is missing or null") {
				t.Fatalf("a null %s was accepted or misreported: %v", key, err)
			}
		})
		t.Run(key+" zero", func(t *testing.T) {
			c, err := catalog.Parse(editFirstAirport(t, func(a map[string]any) { a[key] = 0 }))
			if err != nil {
				t.Fatalf("a real 0 was refused: %v", err)
			}
			a := c.Airports[0]
			if (key == "latitude_deg" && a.Latitude != 0) || (key == "longitude_deg" && a.Longitude != 0) {
				t.Fatalf("0 was not kept: %+v", a)
			}
			// The other coordinate keeps its own value.
			if key == "latitude_deg" && a.Longitude == 0 || key == "longitude_deg" && a.Latitude == 0 {
				t.Fatalf("the other coordinate was clobbered: %+v", a)
			}
		})
	}
	// Both missing, both null and both 0 at once.
	if _, err := catalog.Parse(editFirstAirport(t, func(a map[string]any) { delete(a, "latitude_deg"); delete(a, "longitude_deg") })); err == nil ||
		!strings.Contains(err.Error(), "latitude_deg is missing") || !strings.Contains(err.Error(), "longitude_deg is missing") {
		t.Fatalf("both missing: %v", err)
	}
	if _, err := catalog.Parse(editFirstAirport(t, func(a map[string]any) { a["latitude_deg"], a["longitude_deg"] = nil, nil })); err == nil {
		t.Fatal("both null was accepted")
	}
	c, err := catalog.Parse(editFirstAirport(t, func(a map[string]any) { a["latitude_deg"], a["longitude_deg"] = 0, 0 }))
	if err != nil || c.Airports[0].Latitude != 0 || c.Airports[0].Longitude != 0 {
		t.Fatalf("both 0: %v", err)
	}
	// The same holds for a file on disk, through LoadFile.
	path := filepath.Join(t.TempDir(), "airports.json")
	if err := os.WriteFile(path, editFirstAirport(t, func(a map[string]any) { delete(a, "longitude_deg") }), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.LoadFile(path); err == nil {
		t.Fatal("LoadFile accepted an airport without longitude_deg")
	}
}
