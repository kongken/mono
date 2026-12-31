package osmgeo

// The fixtures below build a small synthetic metro network: one city with a
// master-bound line, a line bound straight to its route relations, a line whose
// route still carries a leftover construction tag, one of each unsupported
// lifecycle state, and a cross-province line whose ways and nodes are split
// between two extracts. Every rule the extractor claims is asserted against it.

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureBindings is the binding table the extraction tests build from.
const fixtureBindings = `{
  "format": "metro-osm-bindings/1",
  "generated_at": "2026-12-31",
  "source": {
    "provider": "synthetic test extract",
    "replication_timestamp": "2026-12-30T21:21:26Z",
    "provinces": 2,
    "license": "ODbL-1.0",
    "license_url": "https://opendatacommons.org/licenses/odbl/1-0/",
    "copyright_url": "https://www.openstreetmap.org/copyright"
  },
  "scope": "synthetic",
  "cities": [
    {
      "slug": "alpha",
      "lines": [
        {"code":"alpha-1","name":"1号线","stations":3,"mode":"subway","master_ids":[900],"route_ids":[],"expected_route_ids":[910,911],"wikidata":"Q100","status":"matched","note":"master-bound"},
        {"code":"alpha-2","name":"2号线","stations":3,"mode":"light_rail","master_ids":[],"route_ids":[920,921],"expected_route_ids":[920,921],"wikidata":"Q200","status":"matched","note":"no master in OpenStreetMap"},
        {"code":"alpha-3","name":"3号线","stations":2,"mode":"monorail","master_ids":[930],"route_ids":[],"expected_route_ids":[931],"wikidata":"Q300","status":"merged_in_osm_pending_catalog_merge","note":"leftover construction tag"},
        {"code":"alpha-4","name":"4号线","stations":2,"mode":"tram","master_ids":[940],"route_ids":[],"expected_route_ids":[941],"wikidata":"Q400","status":"split_segment_in_osm","note":"second province"},
        {"code":"alpha-5","name":"5号线","stations":2,"mode":"train","master_ids":[950],"route_ids":[],"expected_route_ids":[951],"wikidata":"Q500","status":"matched","note":"named platform members"},
        {"code":"alpha-6","name":"6号线","stations":2,"mode":"subway","master_ids":[960],"route_ids":[],"expected_route_ids":[961,962],"wikidata":"Q600","status":"matched","note":"a planned child route"}
      ]
    }
  ]
}`

const fixtureCatalog = `{
  "format": "metro-catalog/1",
  "cities": [{"slug": "alpha"}],
  "lines": [
    {"city":"alpha","code":"alpha-1","name":"1号线","status":"operating"},
    {"city":"alpha","code":"alpha-2","name":"2号线","status":"operating"},
    {"city":"alpha","code":"alpha-3","name":"3号线","status":"operating"},
    {"city":"alpha","code":"alpha-4","name":"4号线","status":"operating"},
    {"city":"alpha","code":"alpha-5","name":"5号线","status":"operating"},
    {"city":"alpha","code":"alpha-6","name":"6号线","status":"operating"},
    {"city":"alpha","code":"alpha-7","name":"7号线","status":"planned"}
  ]
}`

// alphaExtract builds the two province extracts of the fixture. The first holds
// most of the network; the second holds the eastern half of alpha-4, so the line
// can only be drawn if both files are read as one stream.
func alphaExtract() (west, east pbfExtract) {
	west = pbfExtract{
		Replication: 1767139200, // 2025-12-31T00:00:00Z
		Program:     "osmium/1.16.0",
		Objects: []pbfObject{
			// alpha-1: three stops on one way, bound through a master.
			node(1, 31.10, 121.10, "一号站"),
			node(2, 31.20, 121.20, "二号站"),
			node(3, 31.30, 121.30, "三号站"),
			way(11, 1, 2, 3),
			route(910, "Q100", "subway", []pbfMember{
				{Type: "node", Ref: 1, Role: "stop"},
				{Type: "way", Ref: 11, Role: ""},
				{Type: "node", Ref: 2, Role: "stop"},
				{Type: "node", Ref: 3, Role: "stop"},
			}),
			route(911, "Q100", "subway", []pbfMember{
				{Type: "node", Ref: 3, Role: "stop"},
				{Type: "way", Ref: 11, Role: ""},
				{Type: "node", Ref: 2, Role: "stop"},
				{Type: "node", Ref: 1, Role: "stop"},
			}),
			master(900, "Q100", "subway", 910, 911),

			// alpha-2: no master, bound straight to its two route relations.
			node(4, 31.40, 121.40, "四号站"),
			node(5, 31.50, 121.50, "五号站"),
			way(12, 4, 5),
			route(920, "Q200", "light_rail", []pbfMember{
				{Type: "node", Ref: 4, Role: "stop"},
				{Type: "way", Ref: 12, Role: ""},
				{Type: "node", Ref: 5, Role: "stop"},
			}),
			route(921, "Q200", "light_rail", []pbfMember{
				{Type: "node", Ref: 5, Role: "stop"},
				{Type: "way", Ref: 12, Role: ""},
				{Type: "node", Ref: 4, Role: "stop"},
			}),

			// alpha-3: running, but the route still carries construction:route.
			node(6, 31.60, 121.60, "六号站"),
			node(7, 31.70, 121.70, "七号站"),
			way(13, 6, 7),
			routeWithTags(931, map[string]string{
				"type": "route", "route": "monorail", "construction:route": "monorail", "wikidata": "Q300",
			}, []pbfMember{
				{Type: "node", Ref: 6, Role: "stop"},
				{Type: "way", Ref: 13, Role: ""},
				{Type: "node", Ref: 7, Role: "stop"},
			}),
			master(930, "Q300", "monorail", 931),

			// alpha-4: the western half of a line that continues east.
			node(8, 31.80, 121.80, "八号站"),
			node(9, 31.85, 121.85, "九号站"),
			way(14, 8, 9),
			route(941, "Q400", "tram", []pbfMember{
				{Type: "node", Ref: 8, Role: "stop"},
				{Type: "way", Ref: 14, Role: ""},
				{Type: "node", Ref: 9, Role: "stop"},
				// The rest of the line lives in the other extract.
				{Type: "way", Ref: 15, Role: ""},
				{Type: "node", Ref: 10, Role: "stop"},
			}),
			master(940, "Q400", "tram", 941),

			// alpha-5: the platform members are bare numbers and must not become
			// stations; the stop members are the real names.
			node(20, 32.00, 122.00, "十号站"),
			node(21, 32.10, 122.10, "十一号站"),
			node(22, 32.00, 122.01, "1"),
			node(23, 32.10, 122.11, "2"),
			way(16, 20, 21),
			route(951, "Q500", "train", []pbfMember{
				{Type: "node", Ref: 20, Role: "stop"},
				{Type: "node", Ref: 22, Role: "platform"},
				{Type: "way", Ref: 16, Role: ""},
				{Type: "node", Ref: 21, Role: "stop"},
				{Type: "node", Ref: 23, Role: "platform"},
			}),
			master(950, "Q500", "train", 951),

			// alpha-6: a master with one running and one planned child route.
			node(30, 32.20, 122.20, "十二号站"),
			node(31, 32.30, 122.30, "十三号站"),
			way(17, 30, 31),
			route(961, "Q600", "subway", []pbfMember{
				{Type: "node", Ref: 30, Role: "stop"},
				{Type: "way", Ref: 17, Role: ""},
				{Type: "node", Ref: 31, Role: "stop"},
			}),
			routeWithTags(962, map[string]string{
				"type": "route", "proposed:route": "subway", "wikidata": "Q600",
			}, []pbfMember{
				{Type: "node", Ref: 30, Role: "stop"},
				{Type: "way", Ref: 17, Role: ""},
			}),
			master(960, "Q600", "subway", 961, 962),
		},
	}
	east = pbfExtract{
		Replication: 1767139200,
		Program:     "osmium/1.16.0",
		Objects: []pbfObject{
			// The eastern half of alpha-4, which only exists here.
			node(10, 31.90, 121.90, "十号站东"),
			way(15, 9, 10),
		},
	}
	return west, east
}

func node(id int64, lat, lon float64, name string) pbfObject {
	return pbfObject{Kind: "node", ID: id, Lat: lat, Lon: lon, Tags: map[string]string{"name": name}}
}

func way(id int64, nodes ...int64) pbfObject {
	return pbfObject{Kind: "way", ID: id, Nodes: nodes}
}

func route(id int64, wikidata, mode string, members []pbfMember) pbfObject {
	return routeWithTags(id, map[string]string{"type": "route", "route": mode, "wikidata": wikidata}, members)
}

func routeWithTags(id int64, tags map[string]string, members []pbfMember) pbfObject {
	return pbfObject{Kind: "relation", ID: id, Tags: tags, Members: members}
}

func master(id int64, wikidata, mode string, children ...int64) pbfObject {
	members := make([]pbfMember, 0, len(children))
	for _, child := range children {
		members = append(members, pbfMember{Type: "relation", Ref: child})
	}
	return pbfObject{Kind: "relation", ID: id, Tags: map[string]string{
		"type": "route_master", "route_master": mode, "wikidata": wikidata,
	}, Members: members}
}

// buildFixture writes the two extracts and runs one build against the fixture
// table and catalog.
func buildFixture(t *testing.T) *Result {
	t.Helper()
	dir := t.TempDir()
	west, east := alphaExtract()
	paths := []Extract{
		{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)},
		{Label: "east.osm.pbf", Path: writePBF(t, dir, "east.osm.pbf", east)},
	}
	table, err := LoadBindings([]byte(fixtureBindings))
	if err != nil {
		t.Fatalf("LoadBindings: %v", err)
	}
	catalog, err := LoadCatalog([]byte(fixtureCatalog))
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	result, err := Build(Options{
		Bindings:       table,
		Catalog:        catalog,
		Extracts:       paths,
		BuiltAt:        "2026-12-31T09:00:00Z",
		BindingsSHA256: DigestHex([]byte(fixtureBindings)),
	})
	if err != nil {
		for _, item := range result.Diagnostics {
			t.Logf("%s %s %s: %s", item.Severity, item.Code, item.Line, item.Detail)
		}
		t.Fatalf("Build: %v", err)
	}
	return result
}

// cityDoc decodes one city document of a result.
func cityDoc(t *testing.T, r *Result, slug string) map[string]any {
	t.Helper()
	for _, city := range r.Cities {
		if city.Slug != slug {
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal(city.GeoJSON, &doc); err != nil {
			t.Fatalf("decode %s: %v", slug, err)
		}
		return doc
	}
	t.Fatalf("city %q not in the package", slug)
	return nil
}

// featuresOf returns the features of a document with the given kind and line
// code, or every feature when line is empty.
func featuresOf(doc map[string]any, kind, line string) []map[string]any {
	var out []map[string]any
	list, _ := doc["features"].([]any)
	for _, raw := range list {
		f, _ := raw.(map[string]any)
		props, _ := f["properties"].(map[string]any)
		if props["kind"] != kind {
			continue
		}
		if line != "" {
			if props["line_code"] != line {
				continue
			}
		}
		out = append(out, f)
	}
	return out
}

func diagnosticsOf(r *Result) []string {
	out := make([]string, 0, len(r.Diagnostics))
	for _, item := range r.Diagnostics {
		out = append(out, item.Code+" "+item.Line)
	}
	return out
}

func hasDiagnostic(r *Result, code, line string) bool {
	for _, item := range r.Diagnostics {
		if item.Code == code && item.Line == line {
			return true
		}
	}
	return false
}

// TestBuildDrawsEveryBoundLine is the end-to-end assertion: six lines, one of
// each lifecycle state, all drawn from two extracts.
func TestBuildDrawsEveryBoundLine(t *testing.T) {
	result := buildFixture(t)
	doc := cityDoc(t, result, "alpha")
	lines := featuresOf(doc, KindLine, "")
	if len(lines) != 6 {
		t.Fatalf("line features = %d, want 6: %v", len(lines), diagnosticsOf(result))
	}
	codes := map[string]bool{}
	for _, f := range lines {
		props := f["properties"].(map[string]any)
		codes[props["line_code"].(string)] = true
		geometry := f["geometry"].(map[string]any)
		if geometry["type"] != "MultiLineString" {
			t.Errorf("%v geometry = %v", props["line_code"], geometry["type"])
		}
	}
	for _, want := range []string{"alpha-1", "alpha-2", "alpha-3", "alpha-4", "alpha-5", "alpha-6"} {
		if !codes[want] {
			t.Errorf("line %s missing from the document", want)
		}
	}
}

// TestCrossProvinceLineIsWhole is the reason the reader merges extracts: half of
// alpha-4 is in the other file, and the line is only complete when both are read.
func TestCrossProvinceLineIsWhole(t *testing.T) {
	result := buildFixture(t)
	doc := cityDoc(t, result, "alpha")
	lines := featuresOf(doc, KindLine, "alpha-4")
	if len(lines) != 1 {
		t.Fatalf("alpha-4 features = %d", len(lines))
	}
	coords := lines[0]["geometry"].(map[string]any)["coordinates"].([]any)
	if len(coords) != 2 {
		t.Fatalf("alpha-4 segments = %d, want 2 (one per province)", len(coords))
	}
	// The station that only exists in the second extract must be there too.
	names := map[string]bool{}
	for _, f := range featuresOf(doc, KindStation, "") {
		names[f["properties"].(map[string]any)["name"].(string)] = true
	}
	if !names["十号站东"] {
		t.Errorf("the station from the second extract is missing: %v", names)
	}
}

// TestSingleExtractWouldDropTheOtherProvince proves the merge is load-bearing: the
// same build with only the western extract cannot draw the whole line.
func TestSingleExtractWouldDropTheOtherProvince(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	path := writePBF(t, dir, "west.osm.pbf", west)
	table, err := LoadBindings([]byte(fixtureBindings))
	if err != nil {
		t.Fatalf("LoadBindings: %v", err)
	}
	catalog, err := LoadCatalog([]byte(fixtureCatalog))
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{{Label: "west.osm.pbf", Path: path}},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	doc := cityDoc(t, result, "alpha")
	lines := featuresOf(doc, KindLine, "alpha-4")
	if len(lines) != 1 {
		t.Fatalf("alpha-4 features = %d", len(lines))
	}
	coords := lines[0]["geometry"].(map[string]any)["coordinates"].([]any)
	if len(coords) != 1 {
		t.Fatalf("alpha-4 segments = %d, want 1 when the other province is missing", len(coords))
	}
	// The missing way is reported rather than silently dropped.
	if !hasDiagnostic(result, CodeWayWithoutGeometry, "alpha-4") {
		t.Errorf("a way absent from the extracts must be reported: %v", diagnosticsOf(result))
	}
}

// TestLeftoverConstructionTagIsKept covers the running route that still carries
// construction:route: it is drawn, with a warning naming the tag.
func TestLeftoverConstructionTagIsKept(t *testing.T) {
	result := buildFixture(t)
	if len(featuresOf(cityDoc(t, result, "alpha"), KindLine, "alpha-3")) != 1 {
		t.Fatal("a running route with a leftover construction tag must still be drawn")
	}
	if !hasDiagnostic(result, CodeConstructionKept, "alpha-3") {
		t.Fatalf("the leftover tag must be reported: %v", diagnosticsOf(result))
	}
	for _, item := range result.Diagnostics {
		if item.Code == CodeConstructionKept && !strings.Contains(item.Detail, "construction:route=monorail") {
			t.Errorf("the warning must name the tag: %s", item.Detail)
		}
	}
}

// TestProposedRouteIsSkipped: a child route with no route tag is not drawn, and
// the line still publishes because its running sibling covers it.
func TestProposedRouteIsSkipped(t *testing.T) {
	result := buildFixture(t)
	if !hasDiagnostic(result, CodeProposedSkipped, "alpha-6") {
		t.Fatalf("the proposed child route must be reported: %v", diagnosticsOf(result))
	}
	lines := featuresOf(cityDoc(t, result, "alpha"), KindLine, "alpha-6")
	if len(lines) != 1 {
		t.Fatalf("alpha-6 features = %d", len(lines))
	}
	report := lineReport(t, result, "alpha-6")
	if len(report.Skipped) != 1 || !strings.Contains(report.Skipped[0], "962") {
		t.Errorf("report skipped = %v, want route 962", report.Skipped)
	}
}

func lineReport(t *testing.T, r *Result, code string) LineReport {
	t.Helper()
	for _, city := range r.Report.Cities {
		for _, line := range city.Lines {
			if line.Code == code {
				return line
			}
		}
	}
	t.Fatalf("line %s not in the report", code)
	return LineReport{}
}

// TestFiveModesAreAccepted: subway, light rail, monorail, tram and train are all
// drawn; a route of any other mode is not.
func TestFiveModesAreAccepted(t *testing.T) {
	result := buildFixture(t)
	modes := map[string]bool{}
	for _, city := range result.Report.Cities {
		for _, line := range city.Lines {
			modes[line.Mode] = true
		}
	}
	for _, mode := range []string{"subway", "light_rail", "monorail", "tram", "train"} {
		if !modes[mode] {
			t.Errorf("mode %s is not represented in the fixture report", mode)
		}
	}
}

// TestUnsupportedModeIsNotDrawn: a bound route whose mode is outside the five is
// skipped with a warning, not drawn as if it were a metro line.
func TestUnsupportedModeIsNotDrawn(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	// Turn alpha-2's routes into bus routes.
	for i := range west.Objects {
		o := &west.Objects[i]
		if o.Kind == "relation" && (o.ID == 920 || o.ID == 921) {
			o.Tags["route"] = "bus"
		}
	}
	path := writePBF(t, dir, "west.osm.pbf", west)
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{{Label: "west.osm.pbf", Path: path}},
	})
	if err == nil {
		t.Fatal("a line with no drawable route must fail the build")
	}
	if !errors.Is(err, ErrIncomplete) {
		t.Fatalf("err = %v, want ErrIncomplete", err)
	}
	if !hasDiagnostic(result, CodeModeUnsupported, "alpha-2") {
		t.Errorf("the unsupported mode must be reported: %v", diagnosticsOf(result))
	}
	if !hasDiagnostic(result, CodeNoOperatingRoute, "alpha-2") {
		t.Errorf("the line must be reported as having no usable route: %v", diagnosticsOf(result))
	}
	if result.Manifest != nil || len(result.Files) != 0 {
		t.Error("an incomplete build must not carry a package")
	}
}

// TestPlatformDesignatorsAreNotStations: the Hong Kong MTR tags its platform
// members with bare numbers; those must not appear as stations, and the stops
// must still be found. Because a route's stop members are preferred, the platform
// members of this line are not even read.
func TestPlatformDesignatorsAreNotStations(t *testing.T) {
	result := buildFixture(t)
	names := map[string]bool{}
	for _, f := range featuresOf(cityDoc(t, result, "alpha"), KindStation, "") {
		names[f["properties"].(map[string]any)["name"].(string)] = true
	}
	for _, designator := range []string{"1", "2"} {
		if names[designator] {
			t.Errorf("platform designator %q became a station", designator)
		}
	}
	for _, want := range []string{"十号站", "十一号站"} {
		if !names[want] {
			t.Errorf("stop %q is missing", want)
		}
	}
	// The line's stations are its two stops, not its four station members.
	if got := lineReport(t, result, "alpha-5"); got.Stations != 2 {
		t.Errorf("alpha-5 stations = %d, want 2", got.Stations)
	}
}

// TestPlatformFallbackFiltersDesignators: a route with no stop members falls back
// to its platform members, and the ones named after a platform number are dropped
// with a warning while the real names are kept.
func TestPlatformFallbackFiltersDesignators(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	// alpha-2 is bound straight to its routes; give them platform members only.
	for i := range west.Objects {
		o := &west.Objects[i]
		if o.Kind == "node" && (o.ID == 4 || o.ID == 5) {
			// keep the names
		}
		if o.Kind == "relation" && (o.ID == 920 || o.ID == 921) {
			for j := range o.Members {
				if o.Members[j].Role == "stop" {
					o.Members[j].Role = "platform"
				}
			}
		}
	}
	// A third platform named after its number must be dropped.
	west.Objects = append(west.Objects, pbfObject{
		Kind: "node", ID: 40, Lat: 31.45, Lon: 121.45, Tags: map[string]string{"name": "2"},
	})
	for i := range west.Objects {
		o := &west.Objects[i]
		if o.Kind == "relation" && o.ID == 920 {
			o.Members = append(o.Members, pbfMember{Type: "node", Ref: 40, Role: "platform"})
		}
	}
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)}},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	names := map[string]bool{}
	for _, f := range featuresOf(cityDoc(t, result, "alpha"), KindStation, "") {
		names[f["properties"].(map[string]any)["name"].(string)] = true
	}
	if names["2"] {
		t.Error("a platform named after its number became a station")
	}
	for _, want := range []string{"四号站", "五号站"} {
		if !names[want] {
			t.Errorf("platform name %q is missing", want)
		}
	}
	if !hasDiagnostic(result, CodePlatformDesignator, "alpha-2") {
		t.Errorf("a dropped designator must be reported: %v", diagnosticsOf(result))
	}
}

// TestStopMembersWinOverPlatforms: a route that carries both uses its stops, and
// a platform name that differs from the stop name is not added.
func TestStopMembersWinOverPlatforms(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	west.Objects = append(west.Objects, pbfObject{
		Kind: "node", ID: 41, Lat: 31.25, Lon: 121.25, Tags: map[string]string{"name": "站台甲"},
	})
	for i := range west.Objects {
		o := &west.Objects[i]
		if o.Kind == "relation" && o.ID == 910 {
			o.Members = append(o.Members, pbfMember{Type: "node", Ref: 41, Role: "platform"})
		}
	}
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)}},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	names := map[string]bool{}
	for _, f := range featuresOf(cityDoc(t, result, "alpha"), KindStation, "") {
		names[f["properties"].(map[string]any)["name"].(string)] = true
	}
	if names["站台甲"] {
		t.Error("a platform name must not become a station when the route names its stops")
	}
}

func TestIsPlatformDesignator(t *testing.T) {
	cases := map[string]bool{
		"1": true, "2": true, "12": true, "A": true, "B2": true,
		"1号线": false, "站台": false, "123": false, "Hong Kong": false, "": false,
	}
	for name, want := range cases {
		if got := isPlatformDesignator(name); got != want {
			t.Errorf("isPlatformDesignator(%q) = %v, want %v", name, got, want)
		}
	}
}

// TestWikidataDriftFailsTheBuild: when a bound relation now points at another
// Wikidata item, the relation may describe a different line, so the package is
// not published.
func TestWikidataDriftFailsTheBuild(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	for i := range west.Objects {
		o := &west.Objects[i]
		if o.Kind == "relation" && o.ID == 920 {
			o.Tags["wikidata"] = "Q999999" // no longer Q200
		}
	}
	path := writePBF(t, dir, "west.osm.pbf", west)
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{{Label: "west.osm.pbf", Path: path}},
	})
	if !errors.Is(err, ErrIncomplete) {
		t.Fatalf("err = %v, want ErrIncomplete", err)
	}
	if !hasDiagnostic(result, CodeWikidataDrift, "alpha-2") {
		t.Fatalf("drift must be reported: %v", diagnosticsOf(result))
	}
	if result.Manifest != nil {
		t.Error("a drifted build must not carry a package")
	}
}

// TestMissingMasterFailsTheBuild: a bound relation that no extract provides is an
// error, never a silently empty line.
func TestMissingMasterFailsTheBuild(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	// Drop master 900, so alpha-1 has nothing to draw from.
	var kept []pbfObject
	for _, o := range west.Objects {
		if o.Kind == "relation" && o.ID == 900 {
			continue
		}
		kept = append(kept, o)
	}
	west.Objects = kept
	path := writePBF(t, dir, "west.osm.pbf", west)
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{{Label: "west.osm.pbf", Path: path}},
	})
	if !errors.Is(err, ErrIncomplete) {
		t.Fatalf("err = %v, want ErrIncomplete", err)
	}
	if !hasDiagnostic(result, CodeMasterMissing, "alpha-1") {
		t.Fatalf("the missing master must be reported: %v", diagnosticsOf(result))
	}
}

// TestSnapshotMismatchFailsTheBuild: two extracts from different replications are
// two snapshots, and a package may only be one.
func TestSnapshotMismatchFailsTheBuild(t *testing.T) {
	dir := t.TempDir()
	west, east := alphaExtract()
	west.Replication = 1767139200
	east.Replication = 1767225600 // a day later
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{
			{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)},
			{Label: "east.osm.pbf", Path: writePBF(t, dir, "east.osm.pbf", east)},
		},
	})
	if !errors.Is(err, ErrIncomplete) {
		t.Fatalf("err = %v, want ErrIncomplete", err)
	}
	if !hasDiagnostic(result, CodeSnapshotMismatch, "") {
		t.Fatalf("the snapshot mismatch must be reported: %v", diagnosticsOf(result))
	}
}

// TestStationMergeJoinsBothDirections: a station appears once even though the
// route relations of opposite directions both list it.
func TestStationMergeJoinsBothDirections(t *testing.T) {
	result := buildFixture(t)
	counts := map[string]int{}
	for _, f := range featuresOf(cityDoc(t, result, "alpha"), KindStation, "") {
		counts[f["properties"].(map[string]any)["name"].(string)]++
	}
	for name, n := range counts {
		if n != 1 {
			t.Errorf("station %q appears %d times", name, n)
		}
	}
	if counts["一号站"] != 1 {
		t.Errorf("一号站 is listed by both directions of alpha-1 and must be one station")
	}
}

// TestWayGeometryUsesIntermediateNodes: a way's shape is every node it passes
// through, not only the stops on it. A bend node that no route names as a stop
// must still be read, or the track would be drawn as a straight line between
// stations.
func TestWayGeometryUsesIntermediateNodes(t *testing.T) {
	dir := t.TempDir()
	west, east := alphaExtract()
	// Add a bend node between alpha-1's first two stops and route way 11 through
	// it, without giving it a stop role.
	west.Objects = append(west.Objects,
		pbfObject{Kind: "node", ID: 99, Lat: 31.14, Lon: 121.16},
	)
	for i := range west.Objects {
		o := &west.Objects[i]
		if o.Kind == "way" && o.ID == 11 {
			o.Nodes = []int64{1, 99, 2, 3}
		}
	}
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{
			{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)},
			{Label: "east.osm.pbf", Path: writePBF(t, dir, "east.osm.pbf", east)},
		},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	lines := featuresOf(cityDoc(t, result, "alpha"), KindLine, "alpha-1")
	if len(lines) != 1 {
		t.Fatalf("alpha-1 features = %d", len(lines))
	}
	segments := lines[0]["geometry"].(map[string]any)["coordinates"].([]any)
	if len(segments) != 1 {
		t.Fatalf("alpha-1 segments = %d, want 1", len(segments))
	}
	points := segments[0].([]any)
	if len(points) < 3 {
		t.Fatalf("alpha-1 has %d points; the bend node was not read", len(points))
	}
	// The bend is a real deviation, so simplification keeps it.
	found := false
	for _, p := range points {
		pair := p.([]any)
		if math.Abs(pair[0].(float64)-121.16) < 1e-4 && math.Abs(pair[1].(float64)-31.14) < 1e-4 {
			found = true
		}
	}
	if !found {
		t.Errorf("the bend at 121.16,31.14 is missing from %v", points)
	}
}

// TestPlatformWayFallback: a route that names no stop or platform node still gets
// its stations from the platform ways it carries, named by the way's own name tag
// and placed at the platform's middle.
func TestPlatformWayFallback(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	// alpha-2 keeps its ways but loses its node stations; two platform ways carry
	// the names instead.
	west.Objects = append(west.Objects,
		pbfObject{Kind: "way", ID: 60, Nodes: []int64{4}, Tags: map[string]string{"name": "四号站台"}},
	)
	for i := range west.Objects {
		o := &west.Objects[i]
		if o.Kind != "relation" || (o.ID != 920 && o.ID != 921) {
			continue
		}
		var kept []pbfMember
		for _, m := range o.Members {
			if m.Type == "node" {
				continue
			}
			kept = append(kept, m)
		}
		kept = append(kept, pbfMember{Type: "way", Ref: 60, Role: "platform"})
		o.Members = kept
	}
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)}},
	})
	if err != nil {
		for _, item := range result.Diagnostics {
			t.Logf("%s %s %s: %s", item.Severity, item.Code, item.Line, item.Detail)
		}
		t.Fatalf("Build: %v", err)
	}
	names := map[string]bool{}
	for _, f := range featuresOf(cityDoc(t, result, "alpha"), KindStation, "") {
		names[f["properties"].(map[string]any)["name"].(string)] = true
	}
	if !names["四号站台"] {
		t.Fatalf("the platform way's name did not become a station: %v", names)
	}
	// A platform way must never be drawn as track.
	for _, f := range featuresOf(cityDoc(t, result, "alpha"), KindLine, "alpha-2") {
		segs := f["geometry"].(map[string]any)["coordinates"].([]any)
		for _, seg := range segs {
			if len(seg.([]any)) < 2 {
				t.Errorf("a platform way became a track segment: %v", seg)
			}
		}
	}
}

// TestStationNamesEveryLine: a station shared by two lines names both, which is
// what the map needs to colour it.
func TestStationNamesEveryLine(t *testing.T) {
	dir := t.TempDir()
	west, east := alphaExtract()
	// Put alpha-2's first stop on top of alpha-1's second stop.
	for i := range west.Objects {
		o := &west.Objects[i]
		if o.Kind == "node" && o.ID == 4 {
			o.Lat, o.Lon = 31.20, 121.20
			o.Tags["name"] = "二号站"
		}
	}
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{
			{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)},
			{Label: "east.osm.pbf", Path: writePBF(t, dir, "east.osm.pbf", east)},
		},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	for _, f := range featuresOf(cityDoc(t, result, "alpha"), KindStation, "") {
		props := f["properties"].(map[string]any)
		if props["name"] != "二号站" {
			continue
		}
		codes := props["line_codes"].([]any)
		if len(codes) != 2 {
			t.Fatalf("二号站 line codes = %v, want alpha-1 and alpha-2", codes)
		}
		return
	}
	t.Fatal("二号站 not found")
}

// TestRouteSetChangeIsOnlyAWarning: a master that gained a branch is normal, so
// the table being out of date is a warning, not a failure.
func TestRouteSetChangeIsOnlyAWarning(t *testing.T) {
	result := buildFixture(t)
	// alpha-2's table records 920 and 921, and the extract has both, so it is
	// silent; alpha-6's table records a child route the extract marks proposed.
	if hasDiagnostic(result, CodeRouteSetChanged, "alpha-2") {
		t.Errorf("a matching route set must not warn: %v", diagnosticsOf(result))
	}
	if !hasDiagnostic(result, CodeRouteSetChanged, "alpha-6") {
		t.Errorf("the proposed child route changes the set and must warn: %v", diagnosticsOf(result))
	}
}

// TestMissingWikidataAnchorWarns: the one line without an anchor is a known gap
// and must be visible without failing the build.
func TestMissingWikidataAnchorWarns(t *testing.T) {
	dir := t.TempDir()
	west, east := alphaExtract()
	table, _ := LoadBindings([]byte(strings.Replace(fixtureBindings,
		`"wikidata":"Q500"`, `"wikidata":null`, 1)))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{
			{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)},
			{Label: "east.osm.pbf", Path: writePBF(t, dir, "east.osm.pbf", east)},
		},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if !hasDiagnostic(result, CodeWikidataMissing, "alpha-5") {
		t.Fatalf("a line without an anchor must warn: %v", diagnosticsOf(result))
	}
}

// TestSimplificationKeepsTheShape: the tolerance is ten metres, so a point that
// deviates less is dropped and one that deviates more is kept.
func TestSimplificationKeepsTheShape(t *testing.T) {
	// A straight line of points: only the endpoints survive.
	straight := []coordinate{{Lon: 121.0, Lat: 31.0}, {Lon: 121.001, Lat: 31.0}, {Lon: 121.002, Lat: 31.0}}
	if got := simplify(straight, SimplifyToleranceM); len(got) != 2 {
		t.Errorf("a straight line simplified to %d points, want 2", len(got))
	}
	// A point 100 m off the line is kept.
	off := []coordinate{{Lon: 121.0, Lat: 31.0}, {Lon: 121.001, Lat: 31.0009}, {Lon: 121.002, Lat: 31.0}}
	if got := simplify(off, SimplifyToleranceM); len(got) != 3 {
		t.Errorf("a 100 m deviation simplified to %d points, want 3", len(got))
	}
	// A point 5 m off the line is dropped.
	near := []coordinate{{Lon: 121.0, Lat: 31.0}, {Lon: 121.001, Lat: 31.000045}, {Lon: 121.002, Lat: 31.0}}
	if got := simplify(near, SimplifyToleranceM); len(got) != 2 {
		t.Errorf("a 5 m deviation simplified to %d points, want 2", len(got))
	}
	// Endpoints are never dropped, even when they coincide.
	same := []coordinate{{Lon: 121.0, Lat: 31.0}, {Lon: 121.0, Lat: 31.0}}
	if got := simplify(same, SimplifyToleranceM); len(got) != 2 {
		t.Errorf("a degenerate line simplified to %d points, want 2", len(got))
	}
}

// TestCoordinatesKeepFiveDecimals: the package writes five decimal places, which
// is about 1.1 m and finer than the simplification tolerance.
func TestCoordinatesKeepFiveDecimals(t *testing.T) {
	cases := map[float64]float64{
		121.123456789: 121.12346,
		-0.0000001:    0,
		-73.987654321: -73.98765,
		31.2:          31.2,
	}
	for in, want := range cases {
		if got := roundCoordinate(in); got != want {
			t.Errorf("roundCoordinate(%v) = %v, want %v", in, got, want)
		}
	}
	if mathSignbit(roundCoordinate(-0.0000001)) {
		t.Error("a rounded negative zero must be written as 0, not -0")
	}
}

func mathSignbit(v float64) bool { return v == 0 && 1/v < 0 }

// TestNoExtractIsAnError: the build needs input.
func TestNoExtractIsAnError(t *testing.T) {
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	if _, err := Build(Options{Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z"}); err == nil {
		t.Fatal("a build with no extract must fail")
	}
}

// TestBuiltAtIsRequired: the package records when it was built, and the code has
// no clock, so a caller that forgets the timestamp is told.
func TestBuiltAtIsRequired(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	_, err := Build(Options{
		Bindings: table, Catalog: catalog,
		Extracts: []Extract{{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)}},
	})
	if err == nil || !strings.Contains(err.Error(), "built_at") {
		t.Fatalf("err = %v, want a built_at error", err)
	}
}

// TestBuildIsReproducible: the same input produces byte-identical files, which is
// what lets a package be content-addressed and its publication compared.
func TestBuildIsReproducible(t *testing.T) {
	first := buildFixture(t)
	second := buildFixture(t)
	if first.Manifest.Snapshot.ID != second.Manifest.Snapshot.ID {
		t.Fatalf("snapshot %s != %s", first.Manifest.Snapshot.ID, second.Manifest.Snapshot.ID)
	}
	for name, data := range first.Files {
		other, ok := second.Files[name]
		if !ok {
			t.Fatalf("%s is missing from the second build", name)
		}
		if string(other) != string(data) {
			t.Fatalf("%s differs between two builds of the same input", name)
		}
	}
}

// TestPackageLayout: the manifest indexes every file it promises, the city files
// live under the snapshot directory, and the notice and report are at the root.
func TestPackageLayout(t *testing.T) {
	result := buildFixture(t)
	m := result.Manifest
	if m.Format != Format || m.SchemaVersion != SchemaVersion {
		t.Errorf("format = %s/%d", m.Format, m.SchemaVersion)
	}
	if m.BuiltAt != "2026-12-31T09:00:00Z" {
		t.Errorf("built_at = %q", m.BuiltAt)
	}
	if m.Snapshot.Replication != "2025-12-31T00:00:00Z" {
		t.Errorf("replication = %q", m.Snapshot.Replication)
	}
	if len(m.Snapshot.Extracts) != 2 || m.Snapshot.Extracts[0] != "east.osm.pbf" {
		t.Errorf("extracts = %v", m.Snapshot.Extracts)
	}
	if _, ok := result.Files[ManifestFile]; !ok {
		t.Error("manifest.json is not in the package")
	}
	if _, ok := result.Files[NoticeFile]; !ok {
		t.Error("NOTICE is not in the package")
	}
	if _, ok := result.Files[ReportFile]; !ok {
		t.Error("report.json is not in the package")
	}
	for _, city := range m.Cities {
		if city.Path != m.Snapshot.Directory+"/"+city.Slug+".geojson" {
			t.Errorf("%s path = %q, want it under %q", city.Slug, city.Path, m.Snapshot.Directory)
		}
		data, ok := result.Files[city.Path]
		if !ok {
			t.Fatalf("%s is indexed but not written", city.Path)
		}
		if DigestHex(data) != city.SHA256 {
			t.Errorf("%s sha256 does not match the bytes", city.Path)
		}
		if len(data) != city.Bytes {
			t.Errorf("%s bytes = %d, manifest says %d", city.Path, len(data), city.Bytes)
		}
		if city.ContentType != MediaTypeGeoJSON {
			t.Errorf("%s content type = %q", city.Path, city.ContentType)
		}
		if city.BBox[0] >= city.BBox[2] || city.BBox[1] >= city.BBox[3] {
			t.Errorf("%s bbox = %v", city.Slug, city.BBox)
		}
	}
	if m.Totals.Cities != 1 || m.Totals.Lines != 6 || m.Totals.Stations == 0 {
		t.Errorf("totals = %+v", m.Totals)
	}
	if m.License.ID != "ODbL-1.0" || m.License.Notice != NoticeFile {
		t.Errorf("license = %+v", m.License)
	}
	if m.Files.Encoding.Recommended != "gzip" || m.Files.Encoding.VaryHeader != "Accept-Encoding" {
		t.Errorf("encoding = %+v", m.Files.Encoding)
	}
}

// TestNoticeNamesTheSnapshot: the notice is generated from the build's own facts,
// so it cannot describe a different snapshot than the manifest.
func TestNoticeNamesTheSnapshot(t *testing.T) {
	result := buildFixture(t)
	notice := string(result.Files[NoticeFile])
	for _, want := range []string{
		AttributionText,
		"OpenStreetMap",
		"ODbL 1.0",
		"https://www.openstreetmap.org/copyright",
		"2025-12-31T00:00:00Z",
		"2026-12-31T09:00:00Z",
	} {
		if !strings.Contains(notice, want) {
			t.Errorf("NOTICE is missing %q:\n%s", want, notice)
		}
	}
	if strings.Contains(notice, "{{") {
		t.Error("NOTICE has an unrendered placeholder")
	}
}

// TestManifestHashesAreIndependentlyCheckable: every hash in the manifest is the
// SHA-256 of the bytes the package carries, so a publisher can verify a bucket.
func TestManifestHashesAreIndependentlyCheckable(t *testing.T) {
	result := buildFixture(t)
	for _, entry := range []FileEntry{result.Manifest.Files.Notice, result.Manifest.Files.Report} {
		data, ok := result.Files[entry.Path]
		if !ok {
			t.Fatalf("%s is indexed but not written", entry.Path)
		}
		if DigestHex(data) != entry.SHA256 || len(data) != entry.Bytes {
			t.Errorf("%s does not match its manifest entry", entry.Path)
		}
	}
}

// TestSnapshotChangesWithContent: a different geometry gets a different snapshot
// directory, so publishing cannot overwrite a file a CDN still serves.
func TestSnapshotChangesWithContent(t *testing.T) {
	first := buildFixture(t)
	dir := t.TempDir()
	west, east := alphaExtract()
	for i := range west.Objects {
		o := &west.Objects[i]
		if o.Kind == "node" && o.ID == 1 {
			o.Lat = 31.11 // a different position
		}
	}
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	second, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{
			{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)},
			{Label: "east.osm.pbf", Path: writePBF(t, dir, "east.osm.pbf", east)},
		},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if first.Manifest.Snapshot.ID == second.Manifest.Snapshot.ID {
		t.Error("different geometry must produce a different snapshot")
	}
}

// TestPublishWritesTheTree: publishing is one rename of a complete directory, and
// a target that exists is refused rather than merged.
func TestPublishWritesTheTree(t *testing.T) {
	result := buildFixture(t)
	dir := filepath.Join(t.TempDir(), "package")
	if err := result.Publish(dir); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	for name := range result.Files {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Errorf("%s was not written: %v", name, err)
		}
	}
	// A second publish to the same target must not overwrite it.
	if err := result.Publish(dir); err == nil {
		t.Error("publishing onto an existing directory must fail")
	}
}

// TestPublishRefusesAnIncompleteBuild: an incomplete result carries no manifest,
// and nothing may be written from it.
func TestPublishRefusesAnIncompleteBuild(t *testing.T) {
	var r Result
	if err := r.Publish(t.TempDir()); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("err = %v, want ErrIncomplete", err)
	}
}

// TestDuplicateExtractIsReadOnce: giving the same file twice must not double the
// work or the warnings.
func TestDuplicateExtractIsReadOnce(t *testing.T) {
	dir := t.TempDir()
	west, east := alphaExtract()
	westPath := writePBF(t, dir, "west.osm.pbf", west)
	eastPath := writePBF(t, dir, "east.osm.pbf", east)
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{
			{Label: "west.osm.pbf", Path: westPath},
			{Label: "west.osm.pbf", Path: westPath},
			{Label: "east.osm.pbf", Path: eastPath},
		},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(result.Manifest.Snapshot.Extracts) != 2 {
		t.Errorf("extracts = %v, want the duplicate dropped", result.Manifest.Snapshot.Extracts)
	}
	if hasDiagnostic(result, CodeRelationMerged, "") || hasDiagnostic(result, CodeWayConflict, "") {
		t.Errorf("reading one file twice must not report a conflict: %v", diagnosticsOf(result))
	}
}

// TestConflictingExtractsAreReported: the same way with different node lists in
// two extracts is a real conflict; the longer one is used and the difference is
// reported instead of hidden.
func TestConflictingExtractsAreReported(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	east := pbfExtract{
		Replication: 1767139200,
		Program:     "osmium/1.16.0",
		Objects: []pbfObject{
			// The same way 11, cut short.
			way(11, 1, 2),
			node(10, 31.90, 121.90, "十号站东"),
			way(15, 9, 10),
		},
	}
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{
			{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)},
			{Label: "east.osm.pbf", Path: writePBF(t, dir, "east.osm.pbf", east)},
		},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if !hasDiagnostic(result, CodeWayConflict, "") {
		t.Fatalf("the conflicting way must be reported: %v", diagnosticsOf(result))
	}
}

// TestReportAccountsForEveryLine: the report says, per line, how many routes,
// segments and stations the extraction found next to the catalog's count.
func TestReportAccountsForEveryLine(t *testing.T) {
	result := buildFixture(t)
	if len(result.Report.Cities) != 1 {
		t.Fatalf("report cities = %d", len(result.Report.Cities))
	}
	city := result.Report.Cities[0]
	if city.City != "alpha" || len(city.Lines) != 6 {
		t.Fatalf("report city = %+v", city)
	}
	for _, line := range city.Lines {
		if line.Routes == 0 || line.Segments == 0 {
			t.Errorf("%s: routes=%d segments=%d", line.Code, line.Routes, line.Segments)
		}
		if line.Catalog == 0 {
			t.Errorf("%s: the catalog station count is missing", line.Code)
		}
	}
	// alpha-1 is bound to two directions of one way, so it is one segment.
	if got := lineReport(t, result, "alpha-1"); got.Segments != 1 {
		t.Errorf("alpha-1 segments = %d, want 1", got.Segments)
	}
}

// TestStationCountDifferenceWarns: a line with fewer extracted stations than the
// catalog counts is a known limitation and must be visible.
func TestStationCountDifferenceWarns(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	// Rename a stop to a bare number, so alpha-1 loses one station.
	for i := range west.Objects {
		o := &west.Objects[i]
		if o.Kind == "node" && o.ID == 2 {
			o.Tags["name"] = "1"
		}
	}
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)}},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if !hasDiagnostic(result, CodeStationCountDiffers, "alpha-1") {
		t.Fatalf("the station count difference must be reported: %v", diagnosticsOf(result))
	}
}

// TestLineWithoutGeometryFailsTheBuild: a route whose ways carry no coordinates
// cannot be drawn, so the line is an error rather than an empty feature.
func TestLineWithoutGeometryFailsTheBuild(t *testing.T) {
	dir := t.TempDir()
	west, _ := alphaExtract()
	// Remove every node, so the ways reference nothing.
	var kept []pbfObject
	for _, o := range west.Objects {
		if o.Kind != "node" {
			kept = append(kept, o)
		}
	}
	west.Objects = kept
	table, _ := LoadBindings([]byte(fixtureBindings))
	catalog, _ := LoadCatalog([]byte(fixtureCatalog))
	result, err := Build(Options{
		Bindings: table, Catalog: catalog, BuiltAt: "2026-12-31T09:00:00Z",
		Extracts: []Extract{{Label: "west.osm.pbf", Path: writePBF(t, dir, "west.osm.pbf", west)}},
	})
	if !errors.Is(err, ErrIncomplete) {
		t.Fatalf("err = %v, want ErrIncomplete", err)
	}
	if !hasDiagnostic(result, CodeLineWithoutGeometry, "alpha-1") {
		t.Fatalf("the line without geometry must be reported: %v", diagnosticsOf(result))
	}
}

// TestDiagnosticsAreSorted: the same input always produces the same report, which
// is what makes a published package comparable.
func TestDiagnosticsAreSorted(t *testing.T) {
	result := buildFixture(t)
	items := result.Diagnostics
	for i := 1; i < len(items); i++ {
		if items[i-1].Severity == SeverityWarning && items[i].Severity == SeverityError {
			t.Fatalf("errors must come first: %v", items)
		}
	}
}
