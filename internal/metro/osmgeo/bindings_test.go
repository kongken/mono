package osmgeo

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/paulmach/osm"
)

// TestSyntheticExtractIsReadable proves the test writer produces a file the real
// reader parses, so every other test's fixture is trustworthy.
func TestSyntheticExtractIsReadable(t *testing.T) {
	dir := t.TempDir()
	path := writePBF(t, dir, "tiny.osm.pbf", pbfExtract{
		Replication: 1767139200,
		Program:     "test/1.0",
		Objects: []pbfObject{
			{Kind: "node", ID: 1, Lat: 31.2, Lon: 121.4, Tags: map[string]string{"name": "甲站"}},
			{Kind: "node", ID: 2, Lat: 31.3, Lon: 121.5, Tags: map[string]string{"name": "乙站"}},
			{Kind: "way", ID: 10, Nodes: []int64{1, 2}},
			{Kind: "relation", ID: 100, Tags: map[string]string{"type": "route", "route": "subway"}, Members: []pbfMember{
				{Type: "node", Ref: 1, Role: "stop"},
				{Type: "way", Ref: 10, Role: ""},
			}},
		},
	})

	diag := &Diagnostics{}
	reader, err := newExtractReader([]Extract{{Label: "tiny", Path: path}}, diag)
	if err != nil {
		t.Fatalf("newExtractReader: %v", err)
	}
	headers, err := reader.headers()
	if err != nil {
		t.Fatalf("headers: %v", err)
	}
	if headers[0].ReplicationTimestamp != "2025-12-31T00:00:00Z" {
		t.Errorf("replication = %q", headers[0].ReplicationTimestamp)
	}
	if headers[0].WritingProgram != "test/1.0" {
		t.Errorf("writing program = %q", headers[0].WritingProgram)
	}
	relations, err := reader.relations(func(r *osm.Relation) bool { return true })
	if err != nil {
		t.Fatalf("relations: %v", err)
	}
	rel := relations[100]
	if rel == nil {
		t.Fatalf("relation 100 missing from %d relations", len(relations))
	}
	if got := rel.Tags.Find("route"); got != "subway" {
		t.Errorf("route tag = %q", got)
	}
	if len(rel.Members) != 2 || rel.Members[0].Role != "stop" || rel.Members[1].Ref != 10 {
		t.Errorf("members = %+v", rel.Members)
	}
	ways, err := reader.ways(map[osm.WayID]bool{10: true})
	if err != nil {
		t.Fatalf("ways: %v", err)
	}
	if len(ways[10].Nodes) != 2 || ways[10].Nodes[1].ID != 2 {
		t.Errorf("way nodes = %+v", ways[10].Nodes)
	}
	nodes, err := reader.nodes(map[osm.NodeID]bool{1: true, 2: true})
	if err != nil {
		t.Fatalf("nodes: %v", err)
	}
	if got := nodes[1]; got.Name != "甲站" || math.Abs(got.Lat-31.2) > 1e-6 || math.Abs(got.Lon-121.4) > 1e-6 {
		t.Errorf("node 1 = %+v", got)
	}
}

// TestBindingTableIsCurrent checks the versioned table against the Metro catalog
// the repository ships: 48 cities and every operating line of each, with the one
// documented line that has no wikidata anchor. It is the guard that keeps the
// table from drifting away from the product.
func TestBindingTableIsCurrent(t *testing.T) {
	table, err := LoadBindings(readFile(t, "bindings.json"))
	if err != nil {
		t.Fatalf("LoadBindings: %v", err)
	}
	lines := table.Lines()
	if len(table.Cities) != 48 {
		t.Errorf("cities = %d, want 48", len(table.Cities))
	}
	if len(lines) != 358 {
		t.Errorf("lines = %d, want 358", len(lines))
	}
	noAnchor := map[string]bool{}
	modes := map[string]int{}
	for _, l := range lines {
		modes[l.Mode]++
		if l.Wikidata == nil {
			noAnchor[l.Code] = true
		}
	}
	// changchun-8 is the one line whose relation has no wikidata tag upstream;
	// the table records the gap instead of inventing an anchor.
	if len(noAnchor) != 1 || !noAnchor["changchun-8"] {
		t.Errorf("lines without a wikidata anchor = %v, want only changchun-8", noAnchor)
	}
	want := map[string]int{"subway": 339, "light_rail": 10, "monorail": 6, "train": 2, "tram": 1}
	for mode, n := range want {
		if modes[mode] != n {
			t.Errorf("mode %s: %d lines, want %d", mode, modes[mode], n)
		}
	}
	// Every relation ID is positive and the table names each line once, which
	// LoadBindings enforces; this asserts the specific split the research found.
	explicit := 0
	for _, l := range lines {
		if len(l.RouteIDs) > 0 {
			explicit++
		}
	}
	if explicit != 19 {
		t.Errorf("lines bound to explicit route relations = %d, want 19", explicit)
	}
}

func readFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return data
}

func TestBindingsRejectUnknownField(t *testing.T) {
	doc := `{"format":"metro-osm-bindings/1","generated_at":"2026-12-31","source":{"provider":"p","replication_timestamp":"2026-12-30T21:21:26Z","provinces":29,"license":"ODbL-1.0","license_url":"https://example.test/odbl","copyright_url":"https://example.test/copyright"},"scope":"s","surprise":true,"cities":[]}`
	if _, err := LoadBindings([]byte(doc)); err == nil {
		t.Fatal("an unknown field must be rejected: a typo would silently unbind a line")
	}
}

func TestBindingsRejectDuplicateLine(t *testing.T) {
	doc := `{"format":"metro-osm-bindings/1","generated_at":"2026-12-31","source":{"provider":"p","replication_timestamp":"2026-12-30T21:21:26Z","provinces":29,"license":"ODbL-1.0","license_url":"https://example.test/odbl","copyright_url":"https://example.test/copyright"},"scope":"s","cities":[
	{"slug":"a","lines":[{"code":"a-1","name":"1","stations":2,"mode":"subway","master_ids":[1],"route_ids":[],"expected_route_ids":[],"wikidata":"Q1","status":"matched","note":"n"}]},
	{"slug":"b","lines":[{"code":"a-1","name":"1","stations":2,"mode":"subway","master_ids":[2],"route_ids":[],"expected_route_ids":[],"wikidata":"Q1","status":"matched","note":"n"}]}]}`
	_, err := LoadBindings([]byte(doc))
	if err == nil || !strings.Contains(err.Error(), "bound twice") {
		t.Fatalf("err = %v, want a duplicate line error", err)
	}
}

func TestCatalogCrossCheck(t *testing.T) {
	table, err := LoadBindings([]byte(`{"format":"metro-osm-bindings/1","generated_at":"2026-12-31","source":{"provider":"p","replication_timestamp":"2026-12-30T21:21:26Z","provinces":29,"license":"ODbL-1.0","license_url":"https://example.test/odbl","copyright_url":"https://example.test/copyright"},"scope":"s","cities":[
		{"slug":"a","lines":[{"code":"a-1","name":"1号线","stations":2,"mode":"subway","master_ids":[1],"route_ids":[],"expected_route_ids":[],"wikidata":"Q1","status":"matched","note":"n"}]}]}`))
	if err != nil {
		t.Fatalf("LoadBindings: %v", err)
	}
	base := `{"format":"metro-catalog/1","cities":[{"slug":"a"}],"lines":[%s]}`
	line := `{"city":"a","code":"a-1","name":"1号线","status":"operating"}`

	cases := []struct {
		name   string
		cities string
		lines  string
		want   string
	}{
		{name: "matching", cities: `[{"slug":"a"}]`, lines: line, want: ""},
		{name: "unbound", cities: `[{"slug":"a"}]`, lines: line + `,{"city":"a","code":"a-2","name":"2号线","status":"operating"}`, want: CodeCatalogLineUnbound},
		{name: "unknown", cities: `[{"slug":"a"}]`, lines: `{"city":"a","code":"a-9","name":"9号线","status":"operating"}`, want: CodeCatalogLineUnknown},
		{name: "name", cities: `[{"slug":"a"}]`, lines: `{"city":"a","code":"a-1","name":"1号线支线","status":"operating"}`, want: CodeCatalogNameMismatch},
		{name: "city", cities: `[{"slug":"b"}]`, lines: `{"city":"b","code":"a-1","name":"1号线","status":"operating"}`, want: CodeCatalogCityMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := strings.Replace(base, `[{"slug":"a"}]`, tc.cities, 1)
			doc = strings.Replace(doc, "%s", tc.lines, 1)
			catalog, err := LoadCatalog([]byte(doc))
			if err != nil {
				t.Fatalf("LoadCatalog: %v", err)
			}
			diag := &Diagnostics{}
			table.crossCheck(catalog, diag)
			got := codes(diag.Items())
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("diagnostics = %v, want none", got)
				}
				return
			}
			if !slicesContains(got, tc.want) {
				t.Fatalf("diagnostics = %v, want %s", got, tc.want)
			}
		})
	}
}

// TestCatalogIgnoresNonOperatingLines: a planned line has no geometry to draw,
// so the table is not required to bind it.
func TestCatalogIgnoresNonOperatingLines(t *testing.T) {
	catalog, err := LoadCatalog([]byte(`{"format":"metro-catalog/1","cities":[{"slug":"a"}],"lines":[
		{"city":"a","code":"a-1","name":"1号线","status":"operating"},
		{"city":"a","code":"a-2","name":"2号线","status":"planned"}]}`))
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	got := catalog.Operating()
	if len(got) != 1 || got[0].Code != "a-1" {
		t.Fatalf("operating = %+v", got)
	}
}

func TestCatalogRejectsOtherFormat(t *testing.T) {
	if _, err := LoadCatalog([]byte(`{"format":"metro-catalog/2"}`)); err == nil {
		t.Fatal("a different catalog format must be rejected")
	}
}

func TestManifestJSONIsStable(t *testing.T) {
	// The manifest is the contract a consumer reads; this pins its key names so a
	// rename cannot silently break a reader.
	var m Manifest
	body, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, key := range []string{`"format"`, `"schema_version"`, `"built_at"`, `"snapshot"`, `"license"`, `"bindings"`, `"files"`, `"cities"`, `"totals"`} {
		if !strings.Contains(string(body), key) {
			t.Errorf("manifest is missing %s: %s", key, body)
		}
	}
}

func codes(items []Diagnostic) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Code)
	}
	return out
}

func slicesContains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
