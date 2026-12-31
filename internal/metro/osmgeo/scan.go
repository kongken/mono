package osmgeo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf"
)

// Extract is one .osm.pbf input. The label names it in diagnostics and in the
// manifest; the path is read once per pass and never stored in the output.
type Extract struct {
	Label string
	Path  string
}

// scanProcs is the number of decoder goroutines per extract. The decoder is
// I/O-bound on zlib, so a few workers are enough; more only raise peak memory
// because each worker holds a decoded block.
const scanProcs = 4

// extractHeader is the part of a PBF header the manifest records.
type extractHeader struct {
	ReplicationTimestamp string
	WritingProgram       string
	RequiredFeatures     []string
	Bounds               *[4]float64 // min lon, min lat, max lon, max lat
}

// readHeader reads the header block of one extract.
func readHeader(e Extract) (extractHeader, error) {
	f, err := os.Open(e.Path)
	if err != nil {
		return extractHeader{}, err
	}
	defer f.Close()
	s := osmpbf.New(context.Background(), f, 1)
	s.SkipNodes, s.SkipWays, s.SkipRelations = true, true, true
	h, err := s.Header()
	closeErr := s.Close()
	if err != nil {
		return extractHeader{}, fmt.Errorf("read header of %s: %w", e.Label, err)
	}
	if closeErr != nil {
		return extractHeader{}, fmt.Errorf("read header of %s: %w", e.Label, closeErr)
	}
	out := extractHeader{WritingProgram: h.WritingProgram}
	if !h.ReplicationTimestamp.IsZero() {
		out.ReplicationTimestamp = h.ReplicationTimestamp.UTC().Format("2006-01-02T15:04:05Z")
	}
	out.RequiredFeatures = slices.Clone(h.RequiredFeatures)
	slices.Sort(out.RequiredFeatures)
	if b := h.Bounds; b != nil {
		out.Bounds = &[4]float64{b.MinLon, b.MinLat, b.MaxLon, b.MaxLat}
	}
	return out, nil
}

// scanObjects streams one extract and hands every object the filter accepts to
// visit. It is the only place an extract is read, so every pass skips what it
// does not need at the protobuf level.
func scanObjects(e Extract, nodes, ways, relations bool, filter func(osm.Object) bool, visit func(osm.Object)) error {
	f, err := os.Open(e.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	s := osmpbf.New(context.Background(), f, scanProcs)
	s.SkipNodes, s.SkipWays, s.SkipRelations = !nodes, !ways, !relations
	if filter != nil {
		s.FilterNode = func(n *osm.Node) bool { return filter(n) }
		s.FilterWay = func(w *osm.Way) bool { return filter(w) }
		s.FilterRelation = func(r *osm.Relation) bool { return filter(r) }
	}
	for s.Scan() {
		visit(s.Object())
	}
	scanErr := s.Err()
	closeErr := s.Close()
	if scanErr != nil {
		return fmt.Errorf("read %s: %w", e.Label, scanErr)
	}
	if closeErr != nil {
		return fmt.Errorf("read %s: %w", e.Label, closeErr)
	}
	return nil
}

// extractReader reads a set of extracts as one stream of objects, so a relation
// and the ways and nodes it needs are found wherever they were cut apart by the
// province boundaries. The same object in two extracts is one object: the
// extract that carries the most members or nodes wins, and a disagreement about
// the shape is a warning rather than a silent choice.
type extractReader struct {
	extracts []Extract
	diag     *Diagnostics
	// seenExtracts maps an absolute path to its label, so one file given twice
	// is read once.
	seenExtracts map[string]bool
}

func newExtractReader(extracts []Extract, d *Diagnostics) (*extractReader, error) {
	r := &extractReader{diag: d, seenExtracts: map[string]bool{}}
	for _, e := range extracts {
		abs, err := filepath.Abs(e.Path)
		if err != nil {
			return nil, err
		}
		if r.seenExtracts[abs] {
			continue
		}
		r.seenExtracts[abs] = true
		label := e.Label
		if label == "" {
			label = filepath.Base(abs)
		}
		r.extracts = append(r.extracts, Extract{Label: label, Path: abs})
	}
	if len(r.extracts) == 0 {
		return nil, errors.New("no .osm.pbf input")
	}
	for _, e := range r.extracts {
		if _, err := os.Stat(e.Path); err != nil {
			return nil, fmt.Errorf("extract %s: %w", e.Label, err)
		}
	}
	return r, nil
}

// headers returns the header of every extract in input order.
func (r *extractReader) headers() ([]extractHeader, error) {
	out := make([]extractHeader, 0, len(r.extracts))
	for _, e := range r.extracts {
		h, err := readHeader(e)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, nil
}

// relations reads relations once and keeps the ones the filter accepts, merging
// duplicates across extracts.
func (r *extractReader) relations(accept func(*osm.Relation) bool) (map[osm.RelationID]*osm.Relation, error) {
	type seen struct {
		rel   *osm.Relation
		label string
	}
	merged := map[osm.RelationID]*seen{}
	for _, e := range r.extracts {
		err := scanObjects(e, false, false, true, func(o osm.Object) bool {
			rel, ok := o.(*osm.Relation)
			return ok && accept(rel)
		}, func(o osm.Object) {
			rel := o.(*osm.Relation)
			prev, ok := merged[rel.ID]
			if !ok {
				merged[rel.ID] = &seen{rel: cloneRelation(rel), label: e.Label}
				return
			}
			switch {
			case len(rel.Members) > len(prev.rel.Members):
				r.diag.Warnf(CodeRelationMerged,
					"relation %d has %d members in %s but %d in %s; the longer one is used",
					rel.ID, len(prev.rel.Members), prev.label, len(rel.Members), e.Label)
				merged[rel.ID] = &seen{rel: cloneRelation(rel), label: e.Label}
			case len(rel.Members) < len(prev.rel.Members):
				r.diag.Warnf(CodeRelationMerged,
					"relation %d has %d members in %s but %d in %s; the longer one is used",
					rel.ID, len(prev.rel.Members), prev.label, len(rel.Members), e.Label)
			case !sameMembers(prev.rel.Members, rel.Members):
				r.diag.Warnf(CodeRelationMerged,
					"relation %d has the same number of members in %s and %s but they differ; the first extract wins",
					rel.ID, prev.label, e.Label)
			}
		})
		if err != nil {
			return nil, err
		}
	}
	out := make(map[osm.RelationID]*osm.Relation, len(merged))
	for id, s := range merged {
		out[id] = s.rel
	}
	return out, nil
}

// ways reads the ways whose IDs the set contains, merging duplicates.
func (r *extractReader) ways(ids map[osm.WayID]bool) (map[osm.WayID]*osm.Way, error) {
	if len(ids) == 0 {
		return map[osm.WayID]*osm.Way{}, nil
	}
	out := make(map[osm.WayID]*osm.Way, len(ids))
	label := map[osm.WayID]string{}
	for _, e := range r.extracts {
		err := scanObjects(e, false, true, false, func(o osm.Object) bool {
			w, ok := o.(*osm.Way)
			return ok && ids[w.ID]
		}, func(o osm.Object) {
			w := o.(*osm.Way)
			prev, ok := out[w.ID]
			if !ok {
				out[w.ID] = cloneWay(w)
				label[w.ID] = e.Label
				return
			}
			switch {
			case len(w.Nodes) > len(prev.Nodes):
				r.diag.Warnf(CodeWayConflict,
					"way %d has %d nodes in %s but %d in %s; the longer one is used",
					w.ID, len(prev.Nodes), label[w.ID], len(w.Nodes), e.Label)
				out[w.ID] = cloneWay(w)
				label[w.ID] = e.Label
			case len(w.Nodes) < len(prev.Nodes):
				r.diag.Warnf(CodeWayConflict,
					"way %d has %d nodes in %s but %d in %s; the longer one is used",
					w.ID, len(prev.Nodes), label[w.ID], len(w.Nodes), e.Label)
			case !sameNodes(prev.Nodes, w.Nodes):
				r.diag.Warnf(CodeWayConflict,
					"way %d has the same number of nodes in %s and %s but they differ; the first extract wins",
					w.ID, label[w.ID], e.Label)
			}
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// nodePoint is the position and name of one node.
type nodePoint struct {
	Lon  float64
	Lat  float64
	Name string
}

// nodes reads the nodes whose IDs the set contains, merging duplicates.
func (r *extractReader) nodes(ids map[osm.NodeID]bool) (map[osm.NodeID]nodePoint, error) {
	if len(ids) == 0 {
		return map[osm.NodeID]nodePoint{}, nil
	}
	out := make(map[osm.NodeID]nodePoint, len(ids))
	label := map[osm.NodeID]string{}
	for _, e := range r.extracts {
		err := scanObjects(e, true, false, false, func(o osm.Object) bool {
			n, ok := o.(*osm.Node)
			return ok && ids[n.ID]
		}, func(o osm.Object) {
			n := o.(*osm.Node)
			p := nodePoint{Lon: n.Lon, Lat: n.Lat, Name: n.Tags.Find("name")}
			prev, ok := out[n.ID]
			if !ok {
				out[n.ID] = p
				label[n.ID] = e.Label
				return
			}
			if prev.Lon != p.Lon || prev.Lat != p.Lat {
				r.diag.Warnf(CodeNodeConflict,
					"node %d is at %v,%v in %s and %v,%v in %s; the first extract wins",
					n.ID, prev.Lon, prev.Lat, label[n.ID], p.Lon, p.Lat, e.Label)
			}
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func cloneRelation(r *osm.Relation) *osm.Relation {
	c := *r
	c.Members = slices.Clone(r.Members)
	c.Tags = slices.Clone(r.Tags)
	return &c
}

func cloneWay(w *osm.Way) *osm.Way {
	c := *w
	c.Nodes = slices.Clone(w.Nodes)
	c.Tags = slices.Clone(w.Tags)
	return &c
}

func sameMembers(a, b osm.Members) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Type != b[i].Type || a[i].Ref != b[i].Ref || a[i].Role != b[i].Role {
			return false
		}
	}
	return true
}

func sameNodes(a, b osm.WayNodes) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID {
			return false
		}
	}
	return true
}
