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

// TestPilotSeed checks the committed seed: it must be valid and canonical, hold
// exactly the airlines whose names and codes were checked against the Wikidata
// entities and the HKG official directory, claim nothing beyond what that
// evidence shows, and contain no synthetic data.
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
		// Nothing is inferred from the airport directory.
		if a.OperatingModel.Value != OperatingUnknown || a.OperatingModel.Evidence != nil || a.Group != nil || len(a.Hubs) != 0 {
			t.Fatalf("%s: classification, group or hubs filled without independent official evidence", a.WikidataID)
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
