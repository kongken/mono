package catalog_test

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/kongken/mono/internal/flight/catalog"
)

var update = flag.Bool("update", false, "rewrite the golden JSON files")

const header = `"id","ident","type","name","latitude_deg","longitude_deg","elevation_ft","continent","iso_country","iso_region","municipality","scheduled_service","icao_code","iata_code","gps_code"`

// row builds a CSV record in the header's column order.
func row(id, name, lat, lon, country, city, icao, iata, gps string) string {
	return strings.Join([]string{id, `"X"`, `"large_airport"`, `"` + name + `"`, lat, lon, "0", `"AS"`,
		`"` + country + `"`, `"R"`, `"` + city + `"`, `"yes"`, `"` + icao + `"`, `"` + iata + `"`, `"` + gps + `"`}, ",")
}

func csvOf(rows ...string) []byte {
	return []byte(header + "\n" + strings.Join(rows, "\n") + "\n")
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func marshal(t *testing.T, input []byte, opts catalog.Options) []byte {
	t.Helper()
	c, err := catalog.Import(input, opts)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	out, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("output differs from %s (run go test ./internal/flight/catalog -update to refresh)\n--- got ---\n%s", path, got)
	}
}

var pilot = []string{"HKG", "SZX", "CAN", "SIN", "BKK", "TPE"}

var fullMeta = catalog.Options{
	Airports:      pilot,
	SourceVersion: "fixture-1",
	SnapshotDate:  "2026-12-08",
	RetrievedAt:   "2026-12-08",
}

func TestGoldenPilotCatalog(t *testing.T) {
	got := marshal(t, readFixture(t, "airports_sample.csv"), fullMeta)
	checkGolden(t, "pilot.golden.json", got)
}

func TestGoldenWarnings(t *testing.T) {
	// Without version or dates the metadata is explicit null, not invented.
	got := marshal(t, readFixture(t, "airports_warnings.csv"), catalog.Options{Airports: []string{"TPE", "NRT", "SIN"}})
	checkGolden(t, "warnings.golden.json", got)
}

func TestRepeatedRunsAreByteIdentical(t *testing.T) {
	in := readFixture(t, "airports_sample.csv")
	first := marshal(t, in, fullMeta)
	for i := 0; i < 3; i++ {
		if again := marshal(t, in, fullMeta); !bytes.Equal(first, again) {
			t.Fatalf("run %d differs", i)
		}
	}
	// The order and case of the requested list do not matter either.
	shuffled := fullMeta
	shuffled.Airports = []string{"tpe", "BKK", "can", "HKG", "SIN", "szx", "HKG"}
	if again := marshal(t, in, shuffled); !bytes.Equal(first, again) {
		t.Fatal("requested order or case changed the output")
	}
}

func TestRowAndColumnOrderDoNotChangeTheAirports(t *testing.T) {
	rows := []string{
		row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		row("2", "B", "22.6", "113.8", "CN", "Shenzhen", "ZGSZ", "SZX", "ZGSZ"),
		row("3", "C", "23.4", "113.3", "CN", "Guangzhou", "ZGGG", "CAN", "ZGGG"),
	}
	opts := catalog.Options{Airports: []string{"HKG", "SZX", "CAN"}}
	a, err := catalog.Import(csvOf(rows...), opts)
	if err != nil {
		t.Fatal(err)
	}
	b, err := catalog.Import(csvOf(rows[2], rows[0], rows[1]), opts)
	if err != nil {
		t.Fatal(err)
	}
	ja, _ := a.Marshal()
	jb, _ := b.Marshal()
	// Only the input digest may differ.
	if strings.Replace(string(ja), a.Source.InputSHA256, "", 1) != strings.Replace(string(jb), b.Source.InputSHA256, "", 1) {
		t.Fatalf("row order changed the output:\n%s\n%s", ja, jb)
	}
	if got := []string{a.Airports[0].IATACode, a.Airports[1].IATACode, a.Airports[2].IATACode}; strings.Join(got, ",") != "CAN,HKG,SZX" {
		t.Fatalf("airports not sorted by IATA: %v", got)
	}

	// Columns are read by header name: swap iata_code and icao_code columns.
	swapped := "iata_code,icao_code,name,id,latitude_deg,longitude_deg,iso_country,municipality\n" +
		"HKG,VHHH,A,1,22.3,113.9,HK,Hong Kong\n"
	c, err := catalog.Import([]byte(swapped), catalog.Options{Airports: []string{"HKG"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Airports[0]; got.ICAOCode != "VHHH" || got.IATACode != "HKG" || got.SourceID != "1" || got.Name != "A" {
		t.Fatalf("columns not read by header: %+v", got)
	}
}

func TestInputDigestCoversTheExactBytes(t *testing.T) {
	in := readFixture(t, "airports_sample.csv")
	a, _ := catalog.Import(in, fullMeta)
	b, _ := catalog.Import(append(append([]byte{}, in...), '\n'), fullMeta)
	if a.Source.InputSHA256 == b.Source.InputSHA256 {
		t.Fatal("digest did not change with the input bytes")
	}
	if len(a.Source.InputSHA256) != 64 {
		t.Fatalf("digest %q is not a hex SHA-256", a.Source.InputSHA256)
	}
}

func TestUnrelatedRowsNeverFailTheImport(t *testing.T) {
	// airports_sample.csv carries rows with missing ICAO, bad coordinates,
	// short rows and closed airports: none is requested, so none matters.
	if _, err := catalog.Import(readFixture(t, "airports_sample.csv"), fullMeta); err != nil {
		t.Fatalf("unrelated rows failed the import: %v", err)
	}
}

// diagnosticsOf runs an import that must fail and returns its diagnostics.
func diagnosticsOf(t *testing.T, input []byte, airports ...string) []catalog.Diagnostic {
	t.Helper()
	c, err := catalog.Import(input, catalog.Options{Airports: airports})
	if err == nil {
		t.Fatalf("import succeeded: %+v", c)
	}
	if c != nil {
		t.Fatal("a catalog was returned together with an error")
	}
	var de *catalog.DiagnosticsError
	if !errors.As(err, &de) {
		t.Fatalf("error %v is not a *DiagnosticsError", err)
	}
	return de.Diagnostics
}

func TestRequestedAirportMissing(t *testing.T) {
	ds := diagnosticsOf(t, csvOf(row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH")), "HKG", "SZX")
	if len(ds) != 1 || ds[0].Code != catalog.CodeAirportMissing || ds[0].IATACode != "SZX" || ds[0].Severity != catalog.SeverityError {
		t.Fatalf("diagnostics = %+v", ds)
	}
}

func TestDuplicateIATAIsReportedNotResolved(t *testing.T) {
	in := csvOf(
		row("30", "Old", "22.3", "113.9", "HK", "Hong Kong", "VHHX", "HKG", "VHHX"),
		row("5", "New", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
	)
	ds := diagnosticsOf(t, in, "HKG")
	if len(ds) != 1 || ds[0].Code != catalog.CodeDuplicateIATA {
		t.Fatalf("diagnostics = %+v", ds)
	}
	if got := strings.Join(ds[0].SourceIDs, ","); got != "5,30" {
		t.Fatalf("source ids = %s, want 5,30 (numeric order, every candidate)", got)
	}
	// A duplicate row that would be invalid on its own still only reports the conflict.
	in = csvOf(
		row("5", "New", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		row("6", "Bad", "x", "113.9", "HK", "Hong Kong", "", "HKG", ""),
	)
	if ds := diagnosticsOf(t, in, "HKG"); len(ds) != 1 || ds[0].Code != catalog.CodeDuplicateIATA {
		t.Fatalf("diagnostics = %+v", ds)
	}
}

func TestMissingICAOCodeIsNotFilledFromGPSCode(t *testing.T) {
	ds := diagnosticsOf(t, csvOf(row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "", "HKG", "VHHH")), "HKG")
	if len(ds) != 1 || ds[0].Code != catalog.CodeMissingICAOCode || strings.Join(ds[0].SourceIDs, ",") != "1" {
		t.Fatalf("diagnostics = %+v", ds)
	}
}

func TestInvalidCoordinates(t *testing.T) {
	for name, c := range map[string][2]string{
		"empty latitude":  {"", "113.9"},
		"empty longitude": {"22.3", ""},
		"not a number":    {"north", "113.9"},
		"latitude range":  {"90.5", "113.9"},
		"longitude range": {"22.3", "-180.1"},
		"not finite":      {"NaN", "113.9"},
		"infinite":        {"22.3", "Inf"},
		"degrees-minutes": {"22°18'", "113.9"},
	} {
		t.Run(name, func(t *testing.T) {
			ds := diagnosticsOf(t, csvOf(row("1", "A", c[0], c[1], "HK", "Hong Kong", "VHHH", "HKG", "VHHH")), "HKG")
			if len(ds) != 1 || ds[0].Code != catalog.CodeInvalidCoordinates {
				t.Fatalf("diagnostics = %+v", ds)
			}
		})
	}
}

func TestOtherRequiredFields(t *testing.T) {
	for code, r := range map[string]string{
		catalog.CodeMissingSourceID: row("", "A", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		catalog.CodeMissingName:     row("1", "", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		catalog.CodeMissingCountry:  row("1", "A", "22.3", "113.9", "", "Hong Kong", "VHHH", "HKG", "VHHH"),
	} {
		ds := diagnosticsOf(t, csvOf(r), "HKG")
		if len(ds) != 1 || ds[0].Code != code {
			t.Errorf("want %s, got %+v", code, ds)
		}
	}
}

func TestEveryErrorIsReportedTogether(t *testing.T) {
	in := csvOf(
		row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "", "HKG", ""),
		row("2", "B", "x", "113.9", "CN", "Shenzhen", "ZGSZ", "SZX", "ZGSZ"),
	)
	ds := diagnosticsOf(t, in, "SZX", "HKG", "CAN")
	var got []string
	for _, d := range ds {
		got = append(got, d.IATACode+":"+d.Code)
	}
	want := "CAN:airport_missing HKG:missing_icao_code SZX:invalid_coordinates"
	if strings.Join(got, " ") != want {
		t.Fatalf("diagnostics = %v, want %s", got, want)
	}
	if !strings.Contains((&catalog.DiagnosticsError{Diagnostics: ds}).Error(), "3 error(s)") {
		t.Fatal("error text does not summarize the failures")
	}
}

func TestUnknownTimezoneIsKeptAndMarked(t *testing.T) {
	// A mapped airport whose row disagrees with the reviewed country, and an
	// airport without any reviewed mapping: both are kept with "unknown".
	in := csvOf(
		row("1", "A", "35.7", "140.4", "JP", "Tokyo", "RJAA", "NRT", "RJAA"),
		row("2", "B", "25.0", "121.2", "CN", "Taoyuan", "RCTP", "TPE", "RCTP"),
	)
	c, err := catalog.Import(in, catalog.Options{Airports: []string{"NRT", "TPE"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range c.Airports {
		if a.Timezone != catalog.UnknownTimezone {
			t.Errorf("%s timezone = %q, want unknown", a.IATACode, a.Timezone)
		}
	}
	if len(c.Warnings) != 2 || c.Warnings[0].Code != catalog.CodeUnknownTimezone || c.Warnings[0].Severity != catalog.SeverityWarning {
		t.Fatalf("warnings = %+v", c.Warnings)
	}
}

func TestVerifiedTimezones(t *testing.T) {
	want := map[string]string{
		"HKG": "Asia/Hong_Kong", "SZX": "Asia/Shanghai", "CAN": "Asia/Shanghai",
		"SIN": "Asia/Singapore", "BKK": "Asia/Bangkok", "TPE": "Asia/Taipei",
	}
	c, err := catalog.Import(readFixture(t, "airports_sample.csv"), fullMeta)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range c.Airports {
		if a.Timezone != want[a.IATACode] {
			t.Errorf("%s timezone = %q, want %q", a.IATACode, a.Timezone, want[a.IATACode])
		}
		if _, err := time.LoadLocation(a.Timezone); err != nil {
			t.Errorf("%s: %q is not a loadable IANA zone: %v", a.IATACode, a.Timezone, err)
		}
	}
	if len(c.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %+v", c.Warnings)
	}
	if got := strings.Join(catalog.VerifiedTimezoneCodes(), ","); got != "BKK,CAN,HKG,SIN,SZX,TPE" {
		t.Fatalf("verified codes = %s", got)
	}
}

func TestHeaderProblems(t *testing.T) {
	if _, err := catalog.Import(nil, catalog.Options{Airports: []string{"HKG"}}); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("empty input: %v", err)
	}
	_, err := catalog.Import([]byte("id,name,iata_code\n1,A,HKG\n"), catalog.Options{Airports: []string{"HKG"}})
	if err == nil || !strings.Contains(err.Error(), "icao_code") || !strings.Contains(err.Error(), "latitude_deg") {
		t.Errorf("missing columns: %v", err)
	}
	_, err = catalog.Import([]byte("id,id,iata_code\n"), catalog.Options{Airports: []string{"HKG"}})
	if err == nil || !strings.Contains(err.Error(), "duplicate column") {
		t.Errorf("duplicate column: %v", err)
	}
	// A UTF-8 byte order mark before the header is tolerated.
	bom := append([]byte("\xef\xbb\xbf"), csvOf(row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"))...)
	if _, err := catalog.Import(bom, catalog.Options{Airports: []string{"HKG"}}); err != nil {
		t.Errorf("BOM: %v", err)
	}
}

func TestInvalidOptions(t *testing.T) {
	in := csvOf(row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"))
	for name, opts := range map[string]catalog.Options{
		"none requested": {},
		"bad code":       {Airports: []string{"HK"}},
		"bad code chars": {Airports: []string{"H1G"}},
		"bad snapshot":   {Airports: []string{"HKG"}, SnapshotDate: "08/12/2026"},
		"bad retrieved":  {Airports: []string{"HKG"}, RetrievedAt: "2026-13-01"},
		"loose date":     {Airports: []string{"HKG"}, RetrievedAt: "2026-1-1"},
	} {
		if _, err := catalog.Import(in, opts); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestMetadataIsNullUnlessProvided(t *testing.T) {
	in := csvOf(row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"))
	out := string(marshal(t, in, catalog.Options{Airports: []string{"HKG"}}))
	for _, field := range []string{`"version": null`, `"snapshot_date": null`, `"retrieved_at": null`} {
		if !strings.Contains(out, field) {
			t.Errorf("output lacks %s:\n%s", field, out)
		}
	}
}
