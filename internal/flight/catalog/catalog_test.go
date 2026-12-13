package catalog_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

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
	got := marshal(t, readFixture(t, "airports_warnings.csv"), catalog.Options{Airports: []string{"TPE", "CDG", "SIN"}})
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
		row("1", "A", "33.9", "-118.4", "US", "Los Angeles", "KLAX", "LAX", "KLAX"),
		row("2", "B", "25.0", "121.2", "CN", "Taoyuan", "RCTP", "TPE", "RCTP"),
	)
	c, err := catalog.Import(in, catalog.Options{Airports: []string{"LAX", "TPE"}})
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
	if got := strings.Join(catalog.VerifiedTimezoneCodes(), ","); got != "BKK,CAN,GMP,HAN,HKG,HND,ICN,KIX,KUL,MFM,MNL,NRT,PEK,PKX,PVG,SGN,SHA,SIN,SZX,TPE" {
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

func TestInvalidICAOCodeIsRefusedWithADiagnostic(t *testing.T) {
	for _, icao := range []string{"INVALID", "VH", "vh-h", "V H"} {
		ds := diagnosticsOf(t, csvOf(row("1", "A", "22.3", "113.9", "HK", "Hong Kong", icao, "HKG", "VHHH")), "HKG")
		if len(ds) != 1 || ds[0].Code != catalog.CodeInvalidICAOCode || ds[0].IATACode != "HKG" || strings.Join(ds[0].SourceIDs, ",") != "1" ||
			!strings.Contains(ds[0].Message, "icao_code") {
			t.Fatalf("icao %q: diagnostics = %+v", icao, ds)
		}
	}
	// Lower-case input is normalized, as the loader's capital-letter rule needs.
	c, err := catalog.Import(csvOf(row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "vhhh", "HKG", "VHHH")), catalog.Options{Airports: []string{"HKG"}})
	if err != nil || c.Airports[0].ICAOCode != "VHHH" {
		t.Fatalf("%v %v", c, err)
	}
}

func TestRequestedAirportsSharingAnICAOCodeOrSourceIDAreRefused(t *testing.T) {
	opts := []string{"HKG", "SZX"}
	in := csvOf(
		row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		row("2", "B", "22.6", "113.8", "CN", "Shenzhen", "VHHH", "SZX", "ZGSZ"),
	)
	ds := diagnosticsOf(t, in, opts...)
	if len(ds) != 1 || ds[0].Code != catalog.CodeDuplicateICAO || ds[0].IATACode != "HKG" ||
		strings.Join(ds[0].SourceIDs, ",") != "1,2" || !strings.Contains(ds[0].Message, "HKG, SZX") {
		t.Fatalf("shared ICAO: diagnostics = %+v", ds)
	}
	in = csvOf(
		row("7", "A", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		row("7", "B", "22.6", "113.8", "CN", "Shenzhen", "ZGSZ", "SZX", "ZGSZ"),
	)
	ds = diagnosticsOf(t, in, opts...)
	if len(ds) != 1 || ds[0].Code != catalog.CodeDuplicateSource || strings.Join(ds[0].SourceIDs, ",") != "7,7" {
		t.Fatalf("shared source id: diagnostics = %+v", ds)
	}
	// An airport that is not requested may share anything: it is not in the catalog.
	in = csvOf(
		row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		row("1", "B", "35.0", "139.0", "JP", "Tokyo", "VHHH", "NRT", "RJAA"),
	)
	if _, err := catalog.Import(in, catalog.Options{Airports: []string{"HKG"}}); err != nil {
		t.Fatalf("an unrequested row was judged: %v", err)
	}
}

// What Import writes, Parse (and so the service) accepts, byte for byte.
func TestImportMarshalParseRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		fixture  string
		airports []string
		opts     catalog.Options
	}{
		{"airports_sample.csv", pilot, fullMeta},
		{"airports_warnings.csv", []string{"TPE", "CDG", "SIN"}, catalog.Options{}},
	} {
		tc.opts.Airports = tc.airports
		c, err := catalog.Import(readFixture(t, tc.fixture), tc.opts)
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := catalog.Parse(out)
		if err != nil {
			t.Fatalf("%s: the loader refused the importer's own output: %v", tc.fixture, err)
		}
		again, err := parsed.Marshal()
		if err != nil || !bytes.Equal(again, out) {
			t.Fatalf("%s: Parse then Marshal changed the document (%v)", tc.fixture, err)
		}
		path := filepath.Join(t.TempDir(), "airports.json")
		if err = os.WriteFile(path, out, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err = catalog.LoadFile(path); err != nil {
			t.Fatalf("%s: LoadFile: %v", tc.fixture, err)
		}
	}
	// Coordinates of 0 survive the whole loop.
	c, err := catalog.Import(csvOf(row("1", "A", "0", "0", "HK", "Hong Kong", "VHHH", "HKG", "VHHH")), catalog.Options{Airports: []string{"HKG"}})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := c.Marshal()
	if parsed, err := catalog.Parse(out); err != nil || parsed.Airports[0].Latitude != 0 || parsed.Airports[0].Longitude != 0 {
		t.Fatalf("0,0 did not round-trip: %v", err)
	}
}

// FuzzImportedCatalogsAreLoadable states the invariant itself: whenever Import
// succeeds, Parse accepts what Marshal wrote. The seeds run as ordinary tests.
func FuzzImportedCatalogsAreLoadable(f *testing.F) {
	for _, s := range [][]string{
		{"1", "Hong Kong International", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "2", "Shenzhen", "22.6", "113.8", "CN", "ZGSZ"},
		{"1", "A", "0", "0", "HK", "", "INVALID", "2", "B", "1", "1", "CN", "ZGSZ"},
		{"1", "A", "22", "113", "HK", "X", "VHHH", "2", "B", "22", "113", "CN", "VHHH"},
		{"5", "A", "22", "113", "HK", "X", "VHHH", "5", "B", "22", "113", "CN", "ZGSZ"},
		{"1", "A", "nan", "113", "HK", "X", "VHHH", "2", "B", "22", "-181", "CN", "ZGSZ"},
		{"", " ", "1e1", "0x1", "hk", "X", "vhhh", "2", "B", "22", "113", "", "ZGSZ"},
		{"\xff", "A", "22", "113", "HK", "X", "VHHH", "\xfe", "B", "22", "113", "CN", "ZGSZ"},
		{"1", "A\xc3", "22", "113", "HK", "X\xff", "VHHH", "2", "B", "22", "113", "C\xfeN", "ZGSZ"},
	} {
		f.Add(s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7], s[8], s[9], s[10], s[11], s[12])
	}
	f.Fuzz(func(t *testing.T, id1, name1, lat1, lon1, country1, city1, icao1, id2, name2, lat2, lon2, country2, icao2 string) {
		clean := func(s string) string { return strings.NewReplacer("\"", "", "\n", "", "\r", "", ",", "").Replace(s) }
		in := csvOf(
			row(clean(id1), clean(name1), clean(lat1), clean(lon1), clean(country1), clean(city1), clean(icao1), "HKG", ""),
			row(clean(id2), clean(name2), clean(lat2), clean(lon2), clean(country2), "", clean(icao2), "SZX", ""),
		)
		c, err := catalog.Import(in, catalog.Options{Airports: []string{"HKG", "SZX"}})
		if err != nil {
			return
		}
		out, err := c.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = catalog.Parse(out); err != nil {
			t.Fatalf("Import succeeded but Parse refused its output: %v\ninput:\n%s\noutput:\n%s", err, in, out)
		}
	})
}

// Invalid UTF-8 would be turned into U+FFFD by the JSON encoder, so two different
// bad ids would become the same id and only the loader would notice. The importer
// refuses them itself.
func TestInvalidUTF8InARequestedRowIsRefused(t *testing.T) {
	two := csvOf(
		row("\xff", "Hong Kong International", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		row("\xfe", "Shenzhen Bao'an", "22.6", "113.8", "CN", "Shenzhen", "ZGSZ", "SZX", "ZGSZ"),
	)
	ds := diagnosticsOf(t, two, "HKG", "SZX")
	if len(ds) != 2 {
		t.Fatalf("diagnostics = %+v", ds)
	}
	for i, iata := range []string{"HKG", "SZX"} {
		d := ds[i]
		if d.IATACode != iata || d.Code != catalog.CodeInvalidUTF8 || d.Severity != catalog.SeverityError || !strings.Contains(d.Message, "id") {
			t.Fatalf("diagnostic %d = %+v", i, d)
		}
		for _, id := range d.SourceIDs {
			if !utf8.ValidString(id) {
				t.Fatalf("a diagnostic carries invalid UTF-8: %q", id)
			}
		}
	}
	// It is the parse step that would have collided: both ids encode to the same JSON string.
	a, _ := json.Marshal("\xff")
	b, _ := json.Marshal("\xfe")
	if string(a) != string(b) {
		t.Fatal("the premise of the test changed: distinct invalid bytes no longer encode alike")
	}

	// Every column that reaches the output, and the coordinates, are covered.
	for name, r := range map[string]string{
		"name":         row("1", "Hong\xffKong", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		"municipality": row("1", "A", "22.3", "113.9", "HK", "Hong\xffKong", "VHHH", "HKG", "VHHH"),
		"iso_country":  row("1", "A", "22.3", "113.9", "H\xffK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		"icao_code":    row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "VH\xffH", "HKG", "VHHH"),
		"id":           row("1\xff", "A", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
	} {
		ds := diagnosticsOf(t, csvOf(r), "HKG")
		found := false
		for _, d := range ds {
			found = found || d.Code == catalog.CodeInvalidUTF8 && strings.Contains(d.Message, name)
		}
		if !found {
			t.Errorf("%s: diagnostics = %+v", name, ds)
		}
	}

	// Case mapping must not hide the bytes: ToUpper would turn 0xFF into U+FFFD.
	ds = diagnosticsOf(t, csvOf(row("1", "A", "22.3", "113.9", "HK", "Hong Kong", "\xff\xff\xff\xff", "HKG", "VHHH")), "HKG")
	hasUTF8 := false
	for _, d := range ds {
		hasUTF8 = hasUTF8 || d.Code == catalog.CodeInvalidUTF8
	}
	if !hasUTF8 {
		t.Fatalf("diagnostics = %+v", ds)
	}
}

func TestInvalidUTF8InUnrelatedRowsIsIgnored(t *testing.T) {
	in := csvOf(
		row("1", "Hong Kong International", "22.3", "113.9", "HK", "Hong Kong", "VHHH", "HKG", "VHHH"),
		row("\xff", "Bad\xfe", "x\xff", "\xfe", "\xff", "\xff", "\xff", "ZZZ", ""),
		row("\xff", "Bad\xfe", "x\xff", "\xfe", "\xff", "\xff", "\xff", "", ""),
	)
	c, err := catalog.Import(in, catalog.Options{Airports: []string{"HKG"}})
	if err != nil {
		t.Fatalf("unrelated rows with invalid bytes failed the import: %v", err)
	}
	out, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.Valid(out) || bytes.Contains(out, []byte("\uFFFD")) {
		t.Fatalf("output contains replacement characters:\n%s", out)
	}
	if _, err = catalog.Parse(out); err != nil {
		t.Fatalf("Import -> Marshal -> Parse: %v", err)
	}
}
