package catalog_test

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/kongken/mono/internal/flight/catalog"
)

// asiaReviewed is the independent record of the East and Southeast Asia
// extension: each airport with the country its OurAirports row carries, the ICAO
// code, and the IANA zone read off tzdb 2026f zone1970.tab. It is a second copy on
// purpose: a typo in timezone.go has to disagree with something.
var asiaReviewed = []struct{ iata, icao, country, zone string }{
	{"PEK", "ZBAA", "CN", "Asia/Shanghai"},
	{"PKX", "ZBAD", "CN", "Asia/Shanghai"},
	{"PVG", "ZSPD", "CN", "Asia/Shanghai"},
	{"SHA", "ZSSS", "CN", "Asia/Shanghai"},
	{"KUL", "WMKK", "MY", "Asia/Singapore"}, // peninsular Malaysia; Sabah and Sarawak are Asia/Kuching
	{"ICN", "RKSI", "KR", "Asia/Seoul"},
	{"GMP", "RKSS", "KR", "Asia/Seoul"},
	{"NRT", "RJAA", "JP", "Asia/Tokyo"},
	{"HND", "RJTT", "JP", "Asia/Tokyo"},
	{"KIX", "RJBB", "JP", "Asia/Tokyo"},
	{"MNL", "RPLL", "PH", "Asia/Manila"},
	{"SGN", "VVTS", "VN", "Asia/Ho_Chi_Minh"}, // south Vietnam
	{"HAN", "VVNB", "VN", "Asia/Bangkok"},     // north Vietnam
	{"MFM", "VMMC", "MO", "Asia/Macau"},
}

// zone1970Rows reads the pinned zone1970.tab excerpt: zone name -> country codes.
func zone1970Rows(t *testing.T) map[string][]string {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "zone1970.2026f.excerpt.tab"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows := map[string][]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 3 {
			t.Fatalf("malformed zone1970.tab row %q", line)
		}
		rows[cols[2]] = strings.Split(cols[0], ",")
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return rows
}

// TestVerifiedTimezonesMatchZone1970 checks every reviewed airport against the
// pinned zone1970.tab rows: the zone exists there, lists the airport's country,
// and loads. Nothing is derived from an offset or a country.
func TestVerifiedTimezonesMatchZone1970(t *testing.T) {
	rows := zone1970Rows(t)
	for _, iata := range catalog.VerifiedTimezoneCodes() {
		country, zone, ok := catalog.VerifiedTimezone(iata)
		if !ok {
			t.Fatalf("%s listed but not found", iata)
		}
		countries, found := rows[zone]
		if !found {
			t.Errorf("%s: zone %s is not a zone1970.tab row in the pinned excerpt", iata, zone)
			continue
		}
		if !slices.Contains(countries, country) {
			t.Errorf("%s: zone1970.tab row %s lists %v, not %s", iata, zone, countries, country)
		}
		if _, err := time.LoadLocation(zone); err != nil {
			t.Errorf("%s: zone %s does not load: %v", iata, zone, err)
		}
	}
}

// TestPinnedZone1970MatchesHostWhenPresent keeps the excerpt honest: when the
// host has the same tzdb release, every excerpt row must appear in its file.
func TestPinnedZone1970MatchesHostWhenPresent(t *testing.T) {
	host, err := os.ReadFile("/usr/share/zoneinfo/zone1970.tab")
	if err != nil {
		t.Skip("no host zone1970.tab")
	}
	if ver, err := os.ReadFile("/usr/share/zoneinfo/tzdata.zi"); err != nil || !strings.HasPrefix(string(ver), "# version "+catalog.TimezoneSourceVersion+"\n") {
		t.Skipf("host tzdata is not release %s", catalog.TimezoneSourceVersion)
	}
	hostLines := map[string]bool{}
	for _, l := range strings.Split(string(host), "\n") {
		hostLines[l] = true
	}
	pinned, err := os.ReadFile(filepath.Join("testdata", "zone1970.2026f.excerpt.tab"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(pinned), "\n") {
		if l != "" && !strings.HasPrefix(l, "#") && !hostLines[l] {
			t.Errorf("pinned row %q is not in the host zone1970.tab", l)
		}
	}
}

func TestAsiaAirportsGetTheReviewedZones(t *testing.T) {
	var rows []string
	var codes []string
	for i, a := range asiaReviewed {
		rows = append(rows, row(string(rune('1'+i)), "Airport "+a.iata, "1.0", "2.0", a.country, "City "+a.iata, a.icao, a.iata, a.icao))
		codes = append(codes, a.iata)
	}
	c, err := catalog.Import(csvOf(rows...), catalog.Options{Airports: codes})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %+v", c.Warnings)
	}
	got := map[string]string{}
	for _, a := range c.Airports {
		got[a.IATACode] = a.Timezone
	}
	for _, a := range asiaReviewed {
		if got[a.iata] != a.zone {
			t.Errorf("%s timezone = %q, want %q", a.iata, got[a.iata], a.zone)
		}
	}
}

// A reviewed mapping only applies to the country it was reviewed for.
func TestAsiaAirportWithAnotherCountryStaysUnknown(t *testing.T) {
	for _, a := range asiaReviewed {
		wrong := "US"
		c, err := catalog.Import(csvOf(row("1", "X", "1.0", "2.0", wrong, "Y", a.icao, a.iata, a.icao)), catalog.Options{Airports: []string{a.iata}})
		if err != nil {
			t.Fatal(err)
		}
		if c.Airports[0].Timezone != catalog.UnknownTimezone || len(c.Warnings) != 1 || c.Warnings[0].Code != catalog.CodeUnknownTimezone {
			t.Errorf("%s with country %s: timezone %q warnings %+v", a.iata, wrong, c.Airports[0].Timezone, c.Warnings)
		}
	}
}

func TestPresets(t *testing.T) {
	pilotCodes, ok := catalog.PresetAirports(catalog.PresetPilot)
	if !ok || strings.Join(pilotCodes, ",") != "BKK,CAN,HKG,SIN,SZX,TPE" {
		t.Fatalf("pilot preset = %v, %v", pilotCodes, ok)
	}
	asia, ok := catalog.PresetAirports(catalog.PresetAsia)
	if !ok || len(asia) != 20 {
		t.Fatalf("asia preset = %v, %v", asia, ok)
	}
	if !slices.IsSorted(asia) || len(slices.Compact(slices.Clone(asia))) != len(asia) {
		t.Errorf("asia preset must be sorted and free of duplicates: %v", asia)
	}
	for _, c := range pilotCodes {
		if !slices.Contains(asia, c) {
			t.Errorf("asia preset lost pilot airport %s", c)
		}
	}
	for _, a := range asiaReviewed {
		if !slices.Contains(asia, a.iata) {
			t.Errorf("asia preset lacks %s", a.iata)
		}
	}
	for _, c := range asia {
		if _, _, ok := catalog.VerifiedTimezone(c); !ok {
			t.Errorf("preset airport %s has no reviewed time zone", c)
		}
	}
	// The result is a copy.
	asia[0] = "ZZZ"
	if again, _ := catalog.PresetAirports(catalog.PresetAsia); again[0] == "ZZZ" {
		t.Error("PresetAirports returned shared storage")
	}
	if _, ok := catalog.PresetAirports("world"); ok {
		t.Error("unknown preset accepted")
	}
}
