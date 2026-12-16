// Package airportdirtest builds synthetic offline OurAirports versions for tests,
// with the real importer, so the directory is tested against exactly the bytes the
// importer publishes. It holds no real data and is never linked by a service.
package airportdirtest

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kongken/mono/internal/flight/ourairports"
)

// Airport is one synthetic row; empty fields stay empty.
type Airport struct {
	ID, Ident, Type, Name, Municipality, Scheduled string
	ICAO, IATA, GPS, Local                         string
	Country, Region                                string
	Lat, Lon                                       string
}

var airportHeader = strings.Fields("id ident type name latitude_deg longitude_deg elevation_ft continent iso_country iso_region municipality scheduled_service icao_code iata_code gps_code local_code home_link wikipedia_link keywords")

func (a Airport) record() []string {
	lat, lon := a.Lat, a.Lon
	if lat == "" {
		lat, lon = "1.5", "2.5"
	}
	return []string{a.ID, a.Ident, a.Type, a.Name, lat, lon, "", "AS", a.Country, a.Region, a.Municipality,
		a.Scheduled, a.ICAO, a.IATA, a.GPS, a.Local, "", "", ""}
}

func csvBytes(header []string, rows [][]string) []byte {
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write(header)
	_ = w.WriteAll(rows)
	w.Flush()
	return []byte(b.String())
}

// Countries and regions are the same small reference tables in every fixture.
var (
	countries = csvBytes(strings.Fields("id code name continent wikipedia_link keywords"), [][]string{
		{"1", "ZZ", "Zedland", "AS", "", ""}, {"2", "YY", "Yonland", "EU", "", ""},
		// Two rows share a code: the name must stay unresolved instead of picking one.
		{"3", "XX", "Xland One", "AS", "", ""}, {"4", "XX", "Xland Two", "AS", "", ""},
	})
	regions = csvBytes(strings.Fields("id code local_code name continent iso_country wikipedia_link keywords"), [][]string{
		{"1", "ZZ-1", "1", "Zed North", "AS", "ZZ", "", ""}, {"2", "ZZ-2", "2", "Zed South", "AS", "ZZ", "", ""},
		{"3", "YY-1", "1", "Yon Only", "EU", "YY", "", ""},
	})
)

// Inputs returns the three CSV inputs for the airports, with an explicit download date.
func Inputs(airports []Airport, retrievedAt string) map[string]ourairports.Input {
	rows := make([][]string, 0, len(airports))
	for _, a := range airports {
		rows = append(rows, a.record())
	}
	return map[string]ourairports.Input{
		"airports":  {CSV: csvBytes(airportHeader, rows), RetrievedAt: retrievedAt},
		"countries": {CSV: countries, RetrievedAt: retrievedAt},
		"regions":   {CSV: regions, RetrievedAt: retrievedAt},
	}
}

// Files runs the real importer and returns the five published files.
func Files(t testing.TB, airports []Airport) map[string][]byte {
	t.Helper()
	res, err := ourairports.Build(Inputs(airports, "2026-12-14"))
	if err != nil {
		t.Fatalf("build synthetic version: %v", err)
	}
	return res.Files
}

// WriteFiles writes files into a new version directory and returns it.
func WriteFiles(t testing.TB, files map[string][]byte) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "version")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Write builds and writes a version of the given airports.
func Write(t testing.TB, airports []Airport) string {
	t.Helper()
	return WriteFiles(t, Files(t, airports))
}

// Standard is the shared synthetic fixture: default-scope airports, a closed airport
// with codes, heliports (one with scheduled service), a seaplane base and a field without any code, two airports sharing one IATA
// code, a GPS code equal to another airport's ICAO code, name ties and a bulk of
// default-scope rows for paging.
func Standard() []Airport {
	as := []Airport{
		{ID: "1", Ident: "ZAAA", Type: "large_airport", Name: "Alpha International", Municipality: "Alphaville", Scheduled: "yes", ICAO: "ZAAA", IATA: "AAA", GPS: "ZAAA", Country: "ZZ", Region: "ZZ-1"},
		{ID: "2", Ident: "ZBBB", Type: "medium_airport", Name: "Beta  Regional", Municipality: "Betaburg", Scheduled: "yes", ICAO: "ZBBB", IATA: "BBB", Country: "ZZ", Region: "ZZ-2"},
		{ID: "3", Ident: "ZCCC", Type: "closed", Name: "Gamma Closed", Municipality: "Gammaton", Scheduled: "yes", ICAO: "ZCCC", IATA: "CCC", Country: "ZZ", Region: "ZZ-1"},
		{ID: "4", Ident: "ZZ-0004", Type: "heliport", Name: "Delta Heliport", Municipality: "Alphaville", Scheduled: "no", GPS: "ZH04", Local: "H4", Country: "ZZ", Region: "ZZ-1"},
		{ID: "5", Ident: "ZZ-0005", Type: "small_airport", Name: "Epsilon Field", Scheduled: "no", GPS: "EPS1", Local: "EP1", Country: "ZZ", Region: "ZZ-2"},
		// One IATA code on two airports (and the code appearing as the other's ident): candidates, never a pick.
		{ID: "7", Ident: "YDUB", Type: "medium_airport", Name: "Dup Two", Municipality: "Duptwo", Scheduled: "yes", ICAO: "YDUB", IATA: "DUP", Country: "YY", Region: "YY-1"},
		{ID: "6", Ident: "ZDUA", Type: "medium_airport", Name: "Dup One", Municipality: "Dupone", Scheduled: "yes", ICAO: "ZDUA", IATA: "DUP", Country: "ZZ", Region: "ZZ-1"},
		// A GPS code equal to Alpha's ICAO code, on an airport that has no ICAO code.
		{ID: "8", Ident: "ZZ-0008", Type: "small_airport", Name: "Gps Impostor", Scheduled: "no", GPS: "ZAAA", Country: "ZZ", Region: "ZZ-2"},
		{ID: "9", Ident: "ZSEA", Type: "seaplane_base", Name: "Zürich Waters", Municipality: "Zürich", Scheduled: "yes", Country: "YY", Region: "YY-1"},
		// Scheduled-service heliport: in the snapshot, but not in the default scope.
		{ID: "11", Ident: "ZHEL", Type: "heliport", Name: "Hotel Heliport", Municipality: "Hoteltown", Scheduled: "yes", IATA: "HHH", Country: "ZZ", Region: "ZZ-2"},
		{ID: "10", Ident: "XONE", Type: "small_airport", Name: "Xland Strip", Scheduled: "yes", IATA: "XLS", Country: "XX", Region: "XX-1"},
	}
	for i := 0; i < 5; i++ { // identical names: the id breaks the tie
		as = append(as, Airport{ID: fmt.Sprint(20 + 4 - i), Ident: fmt.Sprintf("TIE%d", i), Type: "small_airport", Name: "Tie Airport", Municipality: "Tieville", Scheduled: "yes", Country: "YY", Region: "YY-1"})
	}
	for i := 0; i < 130; i++ {
		as = append(as, Airport{ID: fmt.Sprint(100 + i), Ident: fmt.Sprintf("B%03d", i), Type: "small_airport", Name: fmt.Sprintf("Bulk %03d", i), Municipality: "Bulkton", Scheduled: "yes", Country: "YY", Region: "YY-1"})
	}
	return as
}

// StandardCounts: all records, and those in the default passenger scope.
func StandardCounts() (all, passenger int) {
	all = len(Standard())
	for _, a := range Standard() {
		if a.Scheduled == "yes" && (a.Type == "large_airport" || a.Type == "medium_airport" || a.Type == "small_airport") {
			passenger++
		}
	}
	return all, passenger
}
