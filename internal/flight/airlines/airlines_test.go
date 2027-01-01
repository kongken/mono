package airlines

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// synthetic returns the decoded synthetic fixture to mutate in a test.
func synthetic(t *testing.T) *Catalog {
	t.Helper()
	var c Catalog
	if err := json.Unmarshal(readFile(t, "testdata/synthetic.json"), &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

func mustJSON(t *testing.T, c *Catalog) []byte {
	t.Helper()
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func codes(ds []Diagnostic) []string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.Code)
	}
	return out
}

func parseErrors(t *testing.T, data []byte) []Diagnostic {
	t.Helper()
	_, _, err := Parse(data)
	var de *DiagnosticsError
	if !errors.As(err, &de) {
		t.Fatalf("Parse error = %v, want *DiagnosticsError", err)
	}
	return de.Diagnostics
}

func str(s string) *string { return &s }

func TestSyntheticFixtureIsCanonicalAndRoundTrips(t *testing.T) {
	data := readFile(t, "testdata/synthetic.json")
	c, warnings, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := codes(warnings); !slices.Equal(got, []string{CodeMissingICAOCode, CodeMissingIATACode}) {
		t.Fatalf("warnings = %v (a canonical file must not warn not_canonical)", got)
	}
	out, err := Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, data) {
		t.Fatalf("Marshal(Parse(fixture)) differs from the fixture:\n%s", out)
	}
	// Repeated runs are byte-identical.
	again, _ := Marshal(c)
	if !bytes.Equal(out, again) {
		t.Fatal("Marshal is not deterministic")
	}
}

func TestSameGroupAirlinesStaySeparate(t *testing.T) {
	c, _, err := Parse(readFile(t, "testdata/synthetic.json"))
	if err != nil {
		t.Fatal(err)
	}
	var inGroup []string
	for _, a := range c.Airlines {
		if a.Group != nil && a.Group.Value == "Synthetic Group A" {
			inGroup = append(inGroup, *a.IATACode)
		}
	}
	if !slices.Equal(inGroup, []string{"X1", "X2"}) {
		t.Fatalf("airlines of the group = %v, want two separate entries X1, X2", inGroup)
	}
}

func TestStableOrderAndNormalisation(t *testing.T) {
	c := synthetic(t)
	slices.Reverse(c.Airlines)
	slices.Reverse(c.Airlines[3].Hubs) // fixture's X1 ends up last after the reverse
	c.Airlines[3].Hubs[0].Value = " zzb "
	c.Airlines[3].Hubs[1].Value = "zza"
	c.Airlines[3].IATACode = str(" x1 ")
	c.Airlines[3].ICAOCode = str("xqa")
	c.Airlines[3].WikidataID = " q900000001 "
	c.Airlines[3].OperatingModel.Value = " fsc "
	c.Airlines[0].OperatingModel.Value = "unknown"

	parsed, warnings, err := Parse(mustJSON(t, c))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(codes(warnings), CodeNotCanonical) {
		t.Fatalf("warnings = %v, want not_canonical for a reordered, non-normalised file", codes(warnings))
	}
	out, err := Marshal(parsed)
	if err != nil {
		t.Fatal(err)
	}
	if want := readFile(t, "testdata/synthetic.json"); !bytes.Equal(out, want) {
		t.Fatalf("normalised output differs from the canonical fixture:\n%s", out)
	}
}

func TestSortPutsMissingCodesLast(t *testing.T) {
	c := synthetic(t)
	c.Airlines[0].IATACode = nil // X1 loses its IATA code: sorts after every airline that has one
	c.Airlines[3].IATACode = str("X0")
	parsed, _, err := Parse(mustJSON(t, c))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, a := range parsed.Airlines {
		ids = append(ids, a.WikidataID)
	}
	want := []string{"Q900000004", "Q900000002", "Q900000003", "Q900000001"}
	if !slices.Equal(ids, want) {
		t.Fatalf("order = %v, want %v", ids, want)
	}
}

func TestMalformedAndStrictDecoding(t *testing.T) {
	base := string(readFile(t, "testdata/synthetic.json"))
	cases := map[string]string{
		"not json":      "{",
		"unknown field": strings.Replace(base, `"schema_version": 1,`, `"schema_version": 1, "extra": true,`, 1),
		"trailing data": base + "{}",
		"invalid utf-8": strings.Replace(base, "Synthetic Airline One", "Synthetic \xff One", 1),
	}
	for name, in := range cases {
		_, _, err := Parse([]byte(in))
		if err == nil {
			t.Errorf("%s: want error", name)
			continue
		}
		var de *DiagnosticsError
		if errors.As(err, &de) {
			t.Errorf("%s: got diagnostics, want a decode error: %v", name, err)
		}
	}
}

func TestRuleViolations(t *testing.T) {
	evidence := func() *Evidence {
		return &Evidence{Kind: KindAirlineOfficial, SourceURL: "https://airline-one.example/x", AsOf: str("2026-12-01"), ReviewedAt: "2026-12-10"}
	}
	tests := []struct {
		name string
		edit func(c *Catalog)
		want string
	}{
		{"schema version", func(c *Catalog) { c.SchemaVersion = 2 }, CodeUnsupportedSchema},
		{"source license", func(c *Catalog) { c.Source.License = "CC-BY" }, CodeInvalidSource},
		{"scope status", func(c *Catalog) { c.Scope.Status = "maybe" }, CodeInvalidScope},
		{"scope basis", func(c *Catalog) { c.Scope.Basis = " " }, CodeInvalidScope},
		{"scope undetermined with airlines", func(c *Catalog) { c.Scope.Status = ScopeUndetermined }, CodeScopeUndetermined},
		{"scope explicit without airlines", func(c *Catalog) { c.Airlines = nil }, CodeScopeWithoutAirline},
		{"bad wikidata id", func(c *Catalog) { c.Airlines[0].WikidataID = "P229" }, CodeInvalidWikidataID},
		{"duplicate wikidata id", func(c *Catalog) { c.Airlines[1].WikidataID = "q900000001" }, CodeDuplicateWikidataID},
		{"empty name", func(c *Catalog) { c.Airlines[0].Name = "  " }, CodeInvalidName},
		{"name with newline", func(c *Catalog) { c.Airlines[0].Name = "A\nB" }, CodeInvalidName},
		{"no codes", func(c *Catalog) { c.Airlines[2].IATACode, c.Airlines[2].ICAOCode = nil, nil }, CodeMissingCodes},
		{"empty iata is not null", func(c *Catalog) { c.Airlines[0].IATACode = str("") }, CodeInvalidIATACode},
		{"iata too long", func(c *Catalog) { c.Airlines[0].IATACode = str("XYZ") }, CodeInvalidIATACode},
		{"iata digits only", func(c *Catalog) { c.Airlines[0].IATACode = str("12") }, CodeInvalidIATACode},
		{"icao digit", func(c *Catalog) { c.Airlines[0].ICAOCode = str("XQ1") }, CodeInvalidICAOCode},
		{"duplicate iata after normalising", func(c *Catalog) { c.Airlines[1].IATACode = str(" x1") }, CodeDuplicateIATACode},
		{"duplicate icao", func(c *Catalog) { c.Airlines[1].ICAOCode = str("XQA") }, CodeDuplicateICAOCode},
		{"calendar date", func(c *Catalog) { c.Airlines[0].WikidataReviewedAt = "2026-02-30" }, CodeInvalidDate},
		{"date format", func(c *Catalog) { c.Airlines[0].WikidataReviewedAt = "2026-1-5" }, CodeInvalidDate},
		{"missing pilot basis", func(c *Catalog) { c.Airlines[0].PilotBasis.Value = "" }, CodeMissingPilotBasis},
		{"pilot basis without evidence", func(c *Catalog) { c.Airlines[0].PilotBasis.Evidence = nil }, CodeMissingEvidence},
		{"operating model not a class", func(c *Catalog) { c.Airlines[0].OperatingModel.Value = "Premium" }, CodeInvalidOperating},
		{"operating model without evidence", func(c *Catalog) { c.Airlines[0].OperatingModel.Evidence = nil }, CodeMissingEvidence},
		{"unknown model with evidence", func(c *Catalog) { c.Airlines[2].OperatingModel.Evidence = evidence() }, CodeUnexpectedEvidence},
		{"group without evidence", func(c *Catalog) { c.Airlines[0].Group.Evidence = nil }, CodeMissingEvidence},
		{"empty group name", func(c *Catalog) { c.Airlines[0].Group.Value = "" }, CodeInvalidGroup},
		{"hub without evidence", func(c *Catalog) { c.Airlines[0].Hubs[0].Evidence = nil }, CodeMissingEvidence},
		{"hub not an airport code", func(c *Catalog) { c.Airlines[0].Hubs[0].Value = "Hong Kong" }, CodeInvalidHub},
		{"duplicate hub", func(c *Catalog) { c.Airlines[0].Hubs[1].Value = "zza" }, CodeDuplicateHub},
		{"unknown evidence kind", func(c *Catalog) { c.Airlines[0].OperatingModel.Evidence.Kind = "blog" }, CodeInvalidEvidence},
		{"airport source cannot prove the model", func(c *Catalog) { c.Airlines[0].OperatingModel.Evidence.Kind = KindAirportOfficial }, CodeInvalidEvidence},
		{"http evidence", func(c *Catalog) { c.Airlines[0].OperatingModel.Evidence.SourceURL = "http://airline-one.example/x" }, CodeInvalidEvidence},
		{"relative evidence", func(c *Catalog) { c.Airlines[0].OperatingModel.Evidence.SourceURL = "/about" }, CodeInvalidEvidence},
		{"wikidata is not evidence", func(c *Catalog) {
			c.Airlines[0].OperatingModel.Evidence.SourceURL = "https://www.wikidata.org/wiki/Q900000001"
		}, CodeInvalidEvidence},
		{"wikipedia is not evidence", func(c *Catalog) {
			c.Airlines[0].Group.Evidence.SourceURL = "https://en.wikipedia.org/wiki/Synthetic"
		}, CodeInvalidEvidence},
		{"as_of not a calendar date", func(c *Catalog) { c.Airlines[0].OperatingModel.Evidence.AsOf = str("2026-02-30") }, CodeInvalidDate},
		{"as_of wrong format", func(c *Catalog) { c.Airlines[0].OperatingModel.Evidence.AsOf = str("2026-1-5") }, CodeInvalidDate},
		{"as_of garbage", func(c *Catalog) { c.Airlines[0].Group.Evidence.AsOf = str("last year") }, CodeInvalidDate},
		{"reviewed_at missing", func(c *Catalog) { c.Airlines[0].OperatingModel.Evidence.ReviewedAt = "" }, CodeInvalidDate},
		{"reviewed_at invalid", func(c *Catalog) { c.Airlines[0].Hubs[0].Evidence.ReviewedAt = "2026-13-01" }, CodeInvalidDate},
		{"reviewed_at missing with unknown as_of", func(c *Catalog) {
			e := c.Airlines[1].PilotBasis.Evidence // fixture: as_of is null
			e.ReviewedAt = ""
		}, CodeInvalidDate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := synthetic(t)
			tt.edit(c)
			got := codes(parseErrors(t, mustJSON(t, c)))
			if !slices.Contains(got, tt.want) {
				t.Fatalf("diagnostics = %v, want %s", got, tt.want)
			}
		})
	}
}

func TestAllErrorsAreReportedAtOnce(t *testing.T) {
	c := synthetic(t)
	c.Airlines[0].IATACode = str("??")
	c.Airlines[1].ICAOCode = str("XQA")
	c.Airlines[2].OperatingModel.Value = "bogus"
	ds := parseErrors(t, mustJSON(t, c))
	if len(ds) < 3 {
		t.Fatalf("diagnostics = %+v, want at least three", ds)
	}
	for _, d := range ds {
		if d.Severity != SeverityError || d.Path == "" {
			t.Fatalf("diagnostic %+v: want error severity and a path", d)
		}
	}
	var de *DiagnosticsError
	_, _, err := Parse(mustJSON(t, c))
	if !errors.As(err, &de) || !strings.Contains(de.Error(), "airlines[1].icao_code") {
		t.Fatalf("Error() = %v, want paths in the message", err)
	}
}

func TestUnknownAsOfIsAcceptedAndCanonicalIsNull(t *testing.T) {
	// The fixture already has evidence with as_of null: valid, no warning, and it stays null.
	c, warnings, err := Parse(readFile(t, "testdata/synthetic.json"))
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(codes(warnings), CodeNotCanonical) {
		t.Fatal("as_of null must be canonical")
	}
	e := c.Airlines[1].PilotBasis.Evidence
	if e.AsOf != nil || e.ReviewedAt != "2026-12-10" {
		t.Fatalf("evidence = %+v, want unknown as_of and the review date kept apart", e)
	}

	// Empty, blank and absent as_of all mean unknown; they are rewritten to null.
	canon := string(readFile(t, "testdata/synthetic.json"))
	const nullAsOf = `"as_of": null,`
	for name, repl := range map[string]string{
		"empty":  `"as_of": "",`,
		"blank":  `"as_of": "  ",`,
		"absent": ``,
	} {
		in := strings.Replace(canon, nullAsOf, repl, 1)
		parsed, warnings, err := Parse([]byte(in))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if parsed.Airlines[1].PilotBasis.Evidence.AsOf != nil {
			t.Errorf("%s: as_of = %q, want null", name, *parsed.Airlines[1].PilotBasis.Evidence.AsOf)
		}
		if !slices.Contains(codes(warnings), CodeNotCanonical) {
			t.Errorf("%s: want not_canonical warning (the file was not in canonical form)", name)
		}
		out, _ := Marshal(parsed)
		if string(out) != canon {
			t.Errorf("%s: canonical output differs from the fixture", name)
		}
	}

	// A review date is never promoted to an applicable date.
	out, _ := Marshal(c)
	if !strings.Contains(string(out), nullAsOf) {
		t.Fatal("canonical output lost the null as_of")
	}
}

func TestUnknownValuesAreAccepted(t *testing.T) {
	// Unknown classification, null group and no hubs are valid and stay as written.
	c, _, err := Parse(readFile(t, "testdata/synthetic.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := c.Airlines[2]
	if a.OperatingModel.Value != OperatingUnknown || a.OperatingModel.Evidence != nil || a.Group != nil || len(a.Hubs) != 0 {
		t.Fatalf("airline %+v: unknown values were altered", a)
	}
}

// pilotClaim is a reviewed value of the committed seed with its citation; asOf is
// "" when the source gives no applicable date. The zero value means unknown.
type pilotClaim struct{ value, kind, url, asOf string }

// pilotFacts pins what was read on the cited official pages on 2027-01-01, by IATA
// code. An empty field records that no explicit official statement was found (see
// docs/flight/airline-catalog.md); changing a row means reading the page again.
// Airlines of one group must spell it the same way, or a route counts it twice.
var pilotFacts = map[string]struct{ model, group pilotClaim }{
	"5J": {model: pilotClaim{"LCC", "airline_official", "https://help.cebupacificair.com/article/starlink-internet-services-on-cebu-pacific-flights-256053", ""}, group: pilotClaim{"JG Summit Holdings", "group_disclosure", "https://www.jgsummit.com.ph/our-company/business-units/cebu-pacific-air", ""}},
	"AK": {model: pilotClaim{"LCC", "airline_official", "https://newsroom.airasia.com/news/airasia-named-worlds-best-low-cost-airline-for-17th-consecutive-year-by-travellers-worldwide", ""}, group: pilotClaim{"AirAsia Group", "group_disclosure", "https://newsroom.airasia.com/news/2026/1/19/airasia-x-completes-acquisition-of-airasia-berhad-and-airasia-aviation-group-limited-from-capital-a", ""}},
	"BR": {group: pilotClaim{"Evergreen Group", "group_disclosure", "https://www.evergreen-group.com/", ""}},
	"CA": {group: pilotClaim{"China National Aviation Holding", "group_disclosure", "https://www.airchinagroup.com/cnah/htm/zygsjg.html", ""}},
	"CI": {group: pilotClaim{"China Airlines Group", "airline_official", "https://calec.china-airlines.com/csr/en/partners_group.html", ""}},
	"CX": {model: pilotClaim{"FSC", "airline_official", "https://news.cathaypacific.com/the-cathay-group-announces-2024-annual-results-8vdbbb", ""}, group: pilotClaim{"Cathay Group", "group_disclosure", "https://www.cathaypacific.com/cx/en_HK/about-us.html", ""}},
	"CZ": {group: pilotClaim{"China Southern Air Holding", "airline_official", "https://www.csair.com/mcms/mcmsNewSite/fr/eu/build/index.html?page=gongsijianjie&title=Company+Profile", ""}},
	"HX": {model: pilotClaim{"FSC", "airline_official", "https://www.hongkongairlines.com/en_HK/footer/about-hk-airlines/overview", ""}},
	"JL": {model: pilotClaim{"FSC", "airline_official", "https://www.jal.com/en-jp/about/fsc/", ""}, group: pilotClaim{"JAL Group", "airline_official", "https://www.jal.com/en-jp/investor/jal_knowledge/", ""}},
	"KE": {model: pilotClaim{"FSC", "airline_official", "https://www.koreanair.com/contents/footer/about-us/investor-relations/faq?hl=en", ""}, group: pilotClaim{"Hanjin Group", "regulator", "https://www.ftc.go.kr/www/selectBbsNttView.do?key=12&bordCd=3&nttSn=46053", "2025-05-01"}},
	"MH": {model: pilotClaim{"FSC", "group_disclosure", "https://malaysiaaviationgroup.com.my/en/home.html", ""}, group: pilotClaim{"Malaysia Aviation Group", "group_disclosure", "https://malaysiaaviationgroup.com.my/en/about-us/our-story.html", ""}},
	"MM": {model: pilotClaim{"LCC", "group_disclosure", "https://www.ana.co.jp/group/en/investors/irdata/annual/pdf/26/26_E_02.pdf", ""}, group: pilotClaim{"ANA Group", "group_disclosure", "https://www.ana.co.jp/group/en/companies/", ""}},
	"MU": {group: pilotClaim{"China Eastern Air Holding", "group_disclosure", "https://job.ceair.com/mobile/about/companyProfile.html", ""}},
	"NH": {model: pilotClaim{"FSC", "group_disclosure", "https://www.ana.co.jp/group/en/investors/irdata/annual/pdf/26/26_E_02.pdf", ""}, group: pilotClaim{"ANA Group", "group_disclosure", "https://www.ana.co.jp/group/en/companies/", ""}},
	"OZ": {group: pilotClaim{"Hanjin Group", "regulator", "https://www.ftc.go.kr/www/selectBbsNttView.do?key=12&bordCd=3&nttSn=46053", "2025-05-01"}},
	"PG": {model: pilotClaim{"FSC", "airline_official", "https://investor.bangkokair.com/en/document/viewer/187673/form-56-1-one-report-2025", ""}},
	"PR": {model: pilotClaim{"FSC", "airline_official", "https://www.philippineairlines.com/us/en/pals-story/the-airline-in-a-nutshell.html", ""}},
	"SQ": {model: pilotClaim{"FSC", "airline_official", "https://www.singaporeair.com/content/dam/sia/web-assets/pdfs/about-us/information-for-investors/financial-results/fr-q4fy2526.pdf", ""}, group: pilotClaim{"Singapore Airlines Group", "airline_official", "https://www.singaporeair.com/content/dam/sia/web-assets/pdfs/about-us/information-for-investors/financial-results/nr-q4fy2526.pdf", ""}},
	"TG": {model: pilotClaim{"FSC", "airline_official", "https://www.thaiairways.com/en-th/content/company-profile/visionandmission/", ""}},
	"UO": {model: pilotClaim{"LCC", "group_disclosure", "https://www.cathaypacific.com/cx/en_HK/about-us.html", ""}, group: pilotClaim{"Cathay Group", "group_disclosure", "https://www.cathaypacific.com/cx/en_HK/about-us.html", ""}},
	"VJ": {model: pilotClaim{"Hybrid", "airline_official", "https://www.vietjetair.com/en/destinations/experience/vietjet-wins-capa-asia-low-costhybrid-airline-of-the-year", ""}, group: pilotClaim{"Vietjet Group", "airline_official", "https://www.vietjetair.com/en/destinations/experience/vietjet-wins-capa-asia-low-costhybrid-airline-of-the-year", ""}},
	"VN": {model: pilotClaim{"FSC", "airline_official", "https://www.vietnamairlines.com/vn/en/vietnam-airlines/about-us/history", ""}, group: pilotClaim{"Vietnam Airlines Group", "airline_official", "https://www.vietnamairlines.com/vn/en/travel-information/check-in/online-check-in", ""}},
	"ZH": {group: pilotClaim{"China National Aviation Holding", "group_disclosure", "https://zhaopin.airchina.com.cn/campus/jobs/2026/10/185717.shtml", ""}},
}

// toPilotClaim flattens a claim of the seed and checks its review date.
func toPilotClaim(t *testing.T, c *Claim) pilotClaim {
	t.Helper()
	if c == nil || c.Evidence == nil {
		return pilotClaim{}
	}
	if c.Evidence.ReviewedAt != "2027-01-01" {
		t.Errorf("%s: reviewed_at = %s, want the day the page was read", c.Value, c.Evidence.ReviewedAt)
	}
	out := pilotClaim{value: c.Value, kind: c.Evidence.Kind, url: c.Evidence.SourceURL}
	if c.Evidence.AsOf != nil {
		out.asOf = *c.Evidence.AsOf
	}
	return out
}

// TestPilotSeed checks the committed seed: it must be valid and canonical, hold
// exactly the airlines whose names and codes were checked against the Wikidata
// entities and the HKG official directory, carry only the classification and
// group claims read on official pages, and contain no synthetic data.
func TestPilotSeed(t *testing.T) {
	data := readFile(t, "seed/airlines.pilot.json")
	c, warnings, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) > 0 {
		t.Fatalf("seed warnings: %+v", warnings)
	}
	if c.Scope.Status != ScopeExplicit || !strings.Contains(c.Scope.Basis, "Pilot airline lookup sample") ||
		!strings.Contains(c.Scope.Basis, "not current flights, route coverage, a complete airline list or a list of actual operating carriers") ||
		!strings.Contains(c.Scope.Basis, "the selection itself is not evidence that an airline serves any pilot airport") {
		t.Fatalf("scope = %+v, must state the lookup sample and what it does not claim", c.Scope)
	}
	type row struct{ id, name, iata, icao string }
	var got []row
	for _, a := range c.Airlines {
		got = append(got, row{a.WikidataID, a.Name, *a.IATACode, *a.ICAOCode})
		if strings.Contains(strings.ToLower(a.Name), "synthetic") || strings.HasPrefix(a.WikidataID, "Q9000000") {
			t.Fatalf("synthetic airline %s in the pilot seed", a.WikidataID)
		}
		// Only the airport directory is cited, and it states no applicable date. The three
		// airlines of the first slice were reviewed on 2026-12-10, the rest on 2026-12-13.
		reviewed := "2026-12-13"
		if slices.Contains([]string{"Q32141", "Q1035195", "Q1365358"}, a.WikidataID) {
			reviewed = "2026-12-10"
		}
		ev := a.PilotBasis.Evidence
		if ev == nil || ev.Kind != KindAirportOfficial || ev.AsOf != nil || ev.ReviewedAt != reviewed || a.WikidataReviewedAt != reviewed ||
			ev.SourceURL != "https://www.hongkongairport.com/en/flights/airlines-information/airlines.page" {
			t.Fatalf("%s: pilot_basis evidence = %+v", a.WikidataID, ev)
		}
		// The entry's own codes must be the ones the directory line states.
		if want := ", " + *a.ICAOCode + ", " + *a.IATACode + "; a lookup sample entry only"; !strings.Contains(a.PilotBasis.Value, want) {
			t.Fatalf("%s: pilot_basis %q does not state the codes %s", a.WikidataID, a.PilotBasis.Value, want)
		}
		// Classification and group are exactly the reviewed claims; what has no explicit
		// official statement stays Unknown/null. Hubs have not been reviewed.
		facts, ok := pilotFacts[*a.IATACode]
		if !ok {
			t.Fatalf("%s: no reviewed facts recorded for %s", a.WikidataID, *a.IATACode)
		}
		model := a.OperatingModel
		if facts.model == (pilotClaim{}) {
			if model.Value != OperatingUnknown || model.Evidence != nil {
				t.Errorf("%s: operating_model = %+v, want Unknown: no official statement was found", *a.IATACode, model)
			}
		} else if got := toPilotClaim(t, &model); got != facts.model {
			t.Errorf("%s: operating_model = %+v, want %+v", *a.IATACode, got, facts.model)
		}
		if facts.group == (pilotClaim{}) {
			if a.Group != nil {
				t.Errorf("%s: group = %+v, want null: no official statement was found", *a.IATACode, a.Group)
			}
		} else if got := toPilotClaim(t, a.Group); got != facts.group {
			t.Errorf("%s: group = %+v, want %+v", *a.IATACode, got, facts.group)
		}
		if len(a.Hubs) != 0 {
			t.Errorf("%s: hubs filled without reviewed evidence: %+v", *a.IATACode, a.Hubs)
		}
	}
	// Each row was compared with the entity's single P229/P230 value and with the HKG directory line.
	want := []row{
		{"Q995151", "Cebu Pacific", "5J", "CEB"},
		{"Q32141", "Cathay Pacific", "CX", "CPA"},
		{"Q204284", "All Nippon Airways", "NH", "ANA"},
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("seed lacks %v", w)
		}
	}
	if len(got) != 23 {
		t.Fatalf("seed has %d airlines, want the 23 reviewed ones: %v", len(got), got)
	}
	// Scoot is deliberately absent: its Wikidata entity carries two P229 and two P230 values.
	for _, a := range c.Airlines {
		if a.WikidataID == "Q1319404" {
			t.Fatal("Scoot has ambiguous Wikidata designators and must not be in the seed")
		}
	}
}
