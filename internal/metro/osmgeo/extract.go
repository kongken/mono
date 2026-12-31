package osmgeo

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/paulmach/osm"
)

// maxRelationDepth bounds how far a route_master may nest. OpenStreetMap uses
// one level (master → route); the loop exists so a malformed extract cannot make
// the reader walk for ever.
const maxRelationDepth = 4

// The relation tags the extractor reads. Everything shown to a reader — the
// line's name, number and colour — comes from the Metro catalog, never from
// OpenStreetMap.
const (
	tagType              = "type"
	tagRoute             = "route"
	tagRouteMaster       = "route_master"
	tagConstructionRoute = "construction:route"
	tagProposedRoute     = "proposed:route"
	tagWikidata          = "wikidata"
	typeRouteMaster      = "route_master"
)

// resolvedLine is one line of the table with the route relations the extract
// actually provides.
type resolvedLine struct {
	bound BoundLine
	// routes are the usable route relations, sorted by ID.
	routes []*osm.Relation
	// skipped lists the route relations that were found but not drawn, with the
	// reason, so the report explains a missing line instead of just failing.
	skipped []string
}

// Build reads the extracts and returns the package. The catalog is cross-checked
// against the table first: a package built from a table that no longer matches
// the catalog would draw a line the catalog does not have.
func Build(opts Options) (*Result, error) {
	if opts.Bindings == nil || opts.Catalog == nil {
		return nil, fmt.Errorf("bindings and catalog are required")
	}
	if strings.TrimSpace(opts.BuiltAt) == "" {
		return nil, fmt.Errorf("built_at is required: the package records when it was built, and this code has no clock")
	}
	diag := &Diagnostics{}
	opts.Bindings.crossCheck(opts.Catalog, diag)
	if diag.HasErrors() {
		// A table that no longer matches the catalog would draw a line the catalog
		// does not have, or leave one out. Reading gigabytes of extracts to reach
		// the same conclusion is wasted work, so this stops here.
		return &Result{Diagnostics: diag.Items(), Report: Report{
			Format: Format + "/report", BuiltAt: opts.BuiltAt, Diagnostics: diag.Items(),
		}}, fmt.Errorf("%w: %d error(s); see the diagnostics", ErrIncomplete, diag.Count(SeverityError))
	}

	reader, err := newExtractReader(opts.Extracts, diag)
	if err != nil {
		return nil, err
	}
	headers, err := reader.headers()
	if err != nil {
		return nil, err
	}
	checkSnapshotAgreement(headers, diag)

	rel, err := readRelations(reader, opts.Bindings, diag)
	if err != nil {
		return nil, err
	}
	lines := resolveLines(opts.Bindings, rel, diag)

	wayIDs, nodeIDs, err := collectMembers(lines, diag)
	if err != nil {
		return nil, err
	}
	ways, err := reader.ways(wayIDs)
	if err != nil {
		return nil, err
	}
	// A way's geometry is its nodes' positions, so the track's nodes are added to
	// the stop nodes the routes name before the node pass.
	for _, w := range ways {
		for _, n := range w.Nodes {
			nodeIDs[n.ID] = true
		}
	}
	nodes, err := reader.nodes(nodeIDs)
	if err != nil {
		return nil, err
	}

	cities, cityReports, err := buildCities(lines, ways, nodes, diag)
	if err != nil {
		return nil, err
	}
	report := Report{
		Format:      Format + "/report",
		BuiltAt:     opts.BuiltAt,
		Cities:      cityReports,
		Diagnostics: diag.Items(),
	}
	result := &Result{
		Diagnostics: report.Diagnostics,
		Cities:      cities,
		Report:      report,
	}
	if diag.HasErrors() {
		return result, fmt.Errorf("%w: %d error(s); see the diagnostics", ErrIncomplete, diag.Count(SeverityError))
	}
	result.Manifest, result.Files, err = assemblePackage(opts, reader.extracts, headers, cities, report)
	if err != nil {
		return result, err
	}
	return result, nil
}

// checkSnapshotAgreement requires every extract to come from one replication, so
// the package cannot mix two snapshots and call it one date.
func checkSnapshotAgreement(headers []extractHeader, d *Diagnostics) {
	distinct := map[string][]string{}
	for i, h := range headers {
		distinct[h.ReplicationTimestamp] = append(distinct[h.ReplicationTimestamp], strconv.Itoa(i))
	}
	if len(distinct) <= 1 {
		return
	}
	var stamps []string
	for stamp := range distinct {
		if stamp == "" {
			stamp = "unknown"
		}
		stamps = append(stamps, stamp)
	}
	slices.Sort(stamps)
	d.Errorf(CodeSnapshotMismatch,
		"the extracts come from %d different replications (%s); one package must be one snapshot",
		len(stamps), strings.Join(stamps, ", "))
}

// readRelations reads the bound relations and everything a route_master points
// at, following nesting until nothing new appears.
func readRelations(r *extractReader, b *Bindings, d *Diagnostics) (map[osm.RelationID]*osm.Relation, error) {
	want := map[osm.RelationID]bool{}
	for _, l := range b.Lines() {
		for _, id := range l.MasterIDs {
			want[osm.RelationID(id)] = true
		}
		for _, id := range l.RouteIDs {
			want[osm.RelationID(id)] = true
		}
	}
	all := map[osm.RelationID]*osm.Relation{}
	pending := want
	for depth := 0; depth < maxRelationDepth && len(pending) > 0; depth++ {
		batch, err := r.relations(func(rel *osm.Relation) bool { return pending[rel.ID] })
		if err != nil {
			return nil, err
		}
		next := map[osm.RelationID]bool{}
		for id := range pending {
			rel, ok := batch[id]
			if !ok {
				continue // reported by resolveLines, which knows which line wanted it
			}
			all[id] = rel
			for _, m := range rel.Members {
				if m.Type == osm.TypeRelation && !want[osm.RelationID(m.Ref)] && all[osm.RelationID(m.Ref)] == nil {
					next[osm.RelationID(m.Ref)] = true
				}
			}
		}
		pending = next
	}
	if len(pending) > 0 {
		var ids []string
		for id := range pending {
			ids = append(ids, strconv.FormatInt(int64(id), 10))
		}
		slices.Sort(ids)
		d.Errorf(CodeNestedMemberSkipped, "relation nesting deeper than %d levels at %s", maxRelationDepth, strings.Join(ids, ", "))
	}
	return all, nil
}

// resolveLines maps each bound line to the route relations the extract provides.
func resolveLines(b *Bindings, relations map[osm.RelationID]*osm.Relation, d *Diagnostics) []*resolvedLine {
	var out []*resolvedLine
	for _, bound := range b.Lines() {
		line := &resolvedLine{bound: bound}
		seen := map[osm.RelationID]bool{}
		var candidates []osm.RelationID
		for _, id := range bound.MasterIDs {
			master, ok := relations[osm.RelationID(id)]
			if !ok {
				d.ErrorFor(bound.City, bound.Code, CodeMasterMissing,
					"route_master %d is not in any extract", id)
				continue
			}
			if got := master.Tags.Find(tagType); got != typeRouteMaster {
				d.ErrorFor(bound.City, bound.Code, CodeMasterIsRoute,
					"relation %d is bound as a route_master but its type is %q", id, got)
				continue
			}
			for _, m := range master.Members {
				if m.Type != osm.TypeRelation {
					continue
				}
				if seen[osm.RelationID(m.Ref)] {
					continue
				}
				seen[osm.RelationID(m.Ref)] = true
				candidates = append(candidates, osm.RelationID(m.Ref))
			}
		}
		for _, id := range bound.RouteIDs {
			if seen[osm.RelationID(id)] {
				continue
			}
			seen[osm.RelationID(id)] = true
			candidates = append(candidates, osm.RelationID(id))
		}
		slices.Sort(candidates)
		for _, id := range candidates {
			rel, ok := relations[id]
			if !ok {
				d.ErrorFor(bound.City, bound.Code, CodeRouteMissing,
					"route %d is not in any extract", id)
				continue
			}
			kind, detail := routeUsable(rel)
			switch kind {
			case routeUsableNow:
				line.routes = append(line.routes, rel)
				if detail != "" {
					d.WarnFor(bound.City, bound.Code, CodeConstructionKept, "route %d: %s", id, detail)
				}
				if mode := rel.Tags.Find(tagRoute); mode != bound.Mode {
					d.WarnFor(bound.City, bound.Code, CodeModeMismatch,
						"route %d is %q in OpenStreetMap but the table says %q", id, mode, bound.Mode)
				}
			case routeSkippedConstruction:
				line.skipped = append(line.skipped, fmt.Sprintf("%d: %s", id, detail))
				d.WarnFor(bound.City, bound.Code, CodeConstructionSkipped, "route %d: %s", id, detail)
			case routeSkippedProposed:
				line.skipped = append(line.skipped, fmt.Sprintf("%d: %s", id, detail))
				d.WarnFor(bound.City, bound.Code, CodeProposedSkipped, "route %d: %s", id, detail)
			case routeSkippedMode:
				line.skipped = append(line.skipped, fmt.Sprintf("%d: %s", id, detail))
				d.WarnFor(bound.City, bound.Code, CodeModeUnsupported, "route %d: %s", id, detail)
			}
		}
		if len(line.routes) == 0 {
			d.ErrorFor(bound.City, bound.Code, CodeNoOperatingRoute,
				"no operating route relation is left after filtering")
		}
		checkAnchors(line, relations, d)
		checkRouteSet(line, d)
		out = append(out, line)
	}
	return out
}

type routeVerdict int

const (
	routeUsableNow routeVerdict = iota
	routeSkippedConstruction
	routeSkippedProposed
	routeSkippedMode
)

// routeUsable decides whether a route relation may be drawn.
//
// A route that is running but still carries a leftover construction:route or
// proposed:route tag is drawn, with a warning: the tag is residue that upstream
// has not cleaned up, and dropping the relation would leave a running line with
// no geometry. A relation with no route tag at all is not drawn — it describes
// something that is not operating yet.
func routeUsable(rel *osm.Relation) (routeVerdict, string) {
	mode := rel.Tags.Find(tagRoute)
	construction := rel.Tags.Find(tagConstructionRoute)
	proposed := rel.Tags.Find(tagProposedRoute)
	var leftovers []string
	if construction != "" {
		leftovers = append(leftovers, tagConstructionRoute+"="+construction)
	}
	if proposed != "" {
		leftovers = append(leftovers, tagProposedRoute+"="+proposed)
	}
	switch {
	case mode == "" && construction != "":
		return routeSkippedConstruction, "has " + tagConstructionRoute + "=" + construction + " and no " + tagRoute + " tag"
	case mode == "" && proposed != "":
		return routeSkippedProposed, "has " + tagProposedRoute + "=" + proposed + " and no " + tagRoute + " tag"
	case mode == "":
		return routeSkippedMode, "has no " + tagRoute + " tag"
	case !slices.Contains(Modes, mode):
		return routeSkippedMode, tagRoute + "=" + mode + " is not one of " + strings.Join(Modes, ", ")
	}
	if len(leftovers) > 0 {
		return routeUsableNow, "kept although it still carries " + strings.Join(leftovers, " and ")
	}
	return routeUsableNow, ""
}

// checkAnchors compares the wikidata tag of every relation the table binds with
// the anchor it records. A different value means the relation now describes
// something else, which is exactly the drift the anchor exists to catch.
func checkAnchors(line *resolvedLine, relations map[osm.RelationID]*osm.Relation, d *Diagnostics) {
	if line.bound.Wikidata == nil || *line.bound.Wikidata == "" {
		d.WarnFor(line.bound.City, line.bound.Code, CodeWikidataMissing,
			"the table records no wikidata anchor, so drift on this line cannot be detected")
		return
	}
	want := *line.bound.Wikidata
	checked := 0
	for _, id := range slices.Concat(line.bound.MasterIDs, line.bound.RouteIDs) {
		rel, ok := relations[osm.RelationID(id)]
		if !ok {
			continue
		}
		got := rel.Tags.Find(tagWikidata)
		checked++
		switch {
		case got == "":
			d.WarnFor(line.bound.City, line.bound.Code, CodeWikidataMissing,
				"relation %d has no wikidata tag; the table expects %s", id, want)
		case got != want:
			d.ErrorFor(line.bound.City, line.bound.Code, CodeWikidataDrift,
				"relation %d is now wikidata %s but the table anchors the line at %s", id, got, want)
		}
	}
	if checked == 0 {
		d.WarnFor(line.bound.City, line.bound.Code, CodeWikidataMissing,
			"no bound relation was read, so the wikidata anchor %s was not checked", want)
	}
}

// checkRouteSet compares the routes the extract provides with the ones the table
// recorded. A difference is not an error — a master that gained a branch is
// normal — but it is the signal that the table needs reviewing.
func checkRouteSet(line *resolvedLine, d *Diagnostics) {
	if len(line.bound.ExpectedRouteIDs) == 0 {
		return
	}
	var got, want []int64
	for _, rel := range line.routes {
		got = append(got, int64(rel.ID))
	}
	slices.Sort(got)
	want = slices.Clone(line.bound.ExpectedRouteIDs)
	slices.Sort(want)
	if slices.Equal(got, want) {
		return
	}
	d.WarnFor(line.bound.City, line.bound.Code, CodeRouteSetChanged,
		"the extract provides route%s %s but the table recorded %s",
		plural(len(got), "", "s"), joinIDs(got), joinIDs(want))
}

func joinIDs(ids []int64) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// collectMembers gathers the way and node IDs the drawn routes need: the track
// ways, the stop and platform nodes, and the platform ways a station may be named
// from when the route names no stop.
func collectMembers(lines []*resolvedLine, d *Diagnostics) (map[osm.WayID]bool, map[osm.NodeID]bool, error) {
	ways := map[osm.WayID]bool{}
	nodes := map[osm.NodeID]bool{}
	for _, line := range lines {
		for _, rel := range line.routes {
			for _, m := range rel.Members {
				switch m.Type {
				case osm.TypeWay:
					// Track ways and platform ways are both read; only the track
					// ways become geometry.
					ways[osm.WayID(m.Ref)] = true
				case osm.TypeNode:
					if roleKind(m.Role) != "" {
						nodes[osm.NodeID(m.Ref)] = true
					}
				case osm.TypeRelation:
					if roleKind(m.Role) != "" {
						continue // a station area relation, not a stop node
					}
					d.WarnFor(line.bound.City, line.bound.Code, CodeNestedMemberSkipped,
						"route %d contains relation %d as track; nested routes are not drawn", rel.ID, m.Ref)
				}
			}
		}
	}
	return ways, nodes, nil
}

// trackNodes is unused; the node pass reads the ways' own nodes.

// cityOutput is one city's GeoJSON and the numbers the manifest records about it.
type cityOutput struct {
	Slug      string
	GeoJSON   []byte
	BBox      [4]float64
	Center    [2]float64
	Lines     int
	Stations  int
	LineCodes []string
	Features  int
}

// buildCities turns the resolved lines into one GeoJSON document per city.
func buildCities(lines []*resolvedLine, ways map[osm.WayID]*osm.Way, nodes map[osm.NodeID]nodePoint, d *Diagnostics) ([]cityOutput, []CityReport, error) {
	byCity := map[string][]*resolvedLine{}
	var order []string
	for _, line := range lines {
		if byCity[line.bound.City] == nil {
			order = append(order, line.bound.City)
		}
		byCity[line.bound.City] = append(byCity[line.bound.City], line)
	}
	slices.Sort(order)

	var reports []CityReport
	var out []cityOutput
	for _, slug := range order {
		cityLines := byCity[slug]
		slices.SortFunc(cityLines, func(a, b *resolvedLine) int {
			return cmp.Compare(a.bound.Code, b.bound.Code)
		})
		geo, stats, err := buildCity(slug, cityLines, ways, nodes, d)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, geo)
		reports = append(reports, stats)
	}
	return out, reports, nil
}

// wayGeometry returns the simplified coordinates of a way.
func wayGeometry(w *osm.Way, nodes map[osm.NodeID]nodePoint) []coordinate {
	points := make([]coordinate, 0, len(w.Nodes))
	for _, n := range w.Nodes {
		p, ok := nodes[n.ID]
		if !ok {
			continue
		}
		points = append(points, coordinate{Lon: p.Lon, Lat: p.Lat})
	}
	if len(points) < 2 {
		return nil
	}
	return simplify(points, SimplifyToleranceM)
}

// wayCenter returns the middle of a way, used for a station that is mapped as a
// platform rather than a stop node.
func wayCenter(w *osm.Way, nodes map[osm.NodeID]nodePoint) (coordinate, bool) {
	var sum coordinate
	n := 0
	for _, node := range w.Nodes {
		if p, ok := nodes[node.ID]; ok {
			sum.Lon += p.Lon
			sum.Lat += p.Lat
			n++
		}
	}
	if n == 0 {
		return coordinate{}, false
	}
	return coordinate{Lon: sum.Lon / float64(n), Lat: sum.Lat / float64(n)}, true
}
