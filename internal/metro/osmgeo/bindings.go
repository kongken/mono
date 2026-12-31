// Package osmgeo turns explicit OpenStreetMap bindings of the Metro catalog into
// a separate geographic package: one GeoJSON file per city, a manifest and an
// ODbL notice.
//
// It is offline by construction. It reads .osm.pbf extracts, the versioned
// binding table in this directory and a metro-catalog/1 export; it never calls
// the network, a service, a database or a clock. Nothing here touches the Metro
// PostgreSQL catalog: the only link back to it is the pair of keys
// (city slug, line code) that the front end joins on.
//
// The output is a produced work of the OpenStreetMap database, so the geometry,
// station names and the binding table are all ODbL 1.0. See the NOTICE file the
// builder writes.
package osmgeo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Format and SchemaVersion identify the binding table document.
const (
	BindingsFormat  = "metro-osm-bindings/1"
	BindingsVersion = 1
)

// Modes are the OpenStreetMap route values the extractor accepts. Metro's own
// lines are subway, light rail, monorail, tram and commuter rail; the catalog
// does not record a mode, so the table does, and an observed route of another
// mode is a drift.
var Modes = []string{"subway", "light_rail", "monorail", "tram", "train"}

// Bindings is the versioned, hand-maintained table of (city slug, line code) to
// OpenStreetMap relations. It is the only place a relation ID appears.
type Bindings struct {
	Format      string         `json:"format"`
	GeneratedAt string         `json:"generated_at"`
	Source      BindingsSource `json:"source"`
	Scope       string         `json:"scope"`
	Cities      []CityBinding  `json:"cities"`
}

// BindingsSource records where the OpenStreetMap snapshot came from. It is
// copied into the package manifest so a published package can be traced back to
// the extract it was built from.
type BindingsSource struct {
	Provider             string `json:"provider"`
	ReplicationTimestamp string `json:"replication_timestamp"`
	Provinces            int    `json:"provinces"`
	License              string `json:"license"`
	LicenseURL           string `json:"license_url"`
	CopyrightURL         string `json:"copyright_url"`
}

// CityBinding groups the lines of one Metro city.
type CityBinding struct {
	Slug  string        `json:"slug"`
	Lines []LineBinding `json:"lines"`
}

// LineBinding binds one Metro line to OpenStreetMap relations.
//
// MasterIDs are route_master relations; their child route relations are read
// from the extract, so a master that gains a branch needs no table change.
// RouteIDs are route relations bound one by one, for the lines whose master
// carries more than the operating service (branches, short-turn services, a
// whole-loop relation) or that have no master at all.
//
// ExpectedRouteIDs is what the table's author observed. It is not an input: the
// extract decides which relations are used. A difference is a warning that the
// OpenStreetMap data moved since the table was reviewed.
type LineBinding struct {
	Code             string  `json:"code"`
	Name             string  `json:"name"`
	Stations         int     `json:"stations"`
	Mode             string  `json:"mode"`
	MasterIDs        []int64 `json:"master_ids"`
	RouteIDs         []int64 `json:"route_ids"`
	ExpectedRouteIDs []int64 `json:"expected_route_ids"`
	Wikidata         *string `json:"wikidata"`
	Status           string  `json:"status"`
	Note             string  `json:"note"`
}

// ErrBindings is returned by LoadBindings when the table is unusable.
var ErrBindings = errors.New("invalid OSM binding table")

// LoadBindings decodes the versioned binding table. It rejects a document it
// does not fully understand: an unknown field, an unknown format, an unknown
// mode or a line that names no relation. A binding table that silently loses a
// field would bind the wrong geometry, so nothing is defaulted.
func LoadBindings(data []byte) (*Bindings, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	b := &Bindings{}
	if err := dec.Decode(b); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBindings, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: data after the document", ErrBindings)
	}
	if err := b.validate(); err != nil {
		return nil, err
	}
	return b, nil
}

func (b *Bindings) validate() error {
	if b.Format != BindingsFormat {
		return fmt.Errorf("%w: format is %q, want %q", ErrBindings, b.Format, BindingsFormat)
	}
	if b.Source.License == "" || b.Source.CopyrightURL == "" {
		return fmt.Errorf("%w: source.license and source.copyright_url are required", ErrBindings)
	}
	if len(b.Cities) == 0 {
		return fmt.Errorf("%w: no cities", ErrBindings)
	}
	seenCity := map[string]bool{}
	seenLine := map[string]string{}
	prevCity := ""
	for i := range b.Cities {
		c := &b.Cities[i]
		if !validSlug(c.Slug) {
			return fmt.Errorf("%w: cities[%d].slug %q is not a slug", ErrBindings, i, c.Slug)
		}
		if seenCity[c.Slug] {
			return fmt.Errorf("%w: city %q appears twice", ErrBindings, c.Slug)
		}
		seenCity[c.Slug] = true
		// Sorted input makes the file diffable and its order reproducible.
		if c.Slug < prevCity {
			return fmt.Errorf("%w: city %q is out of order", ErrBindings, c.Slug)
		}
		prevCity = c.Slug
		if len(c.Lines) == 0 {
			return fmt.Errorf("%w: city %q binds no line", ErrBindings, c.Slug)
		}
		prevLine := ""
		for j := range c.Lines {
			l := &c.Lines[j]
			path := fmt.Sprintf("city %q line %q", c.Slug, l.Code)
			if !validSlug(l.Code) {
				return fmt.Errorf("%w: %s: code is not a slug", ErrBindings, path)
			}
			if other, dup := seenLine[l.Code]; dup {
				return fmt.Errorf("%w: line %q is bound twice (%s and %s)", ErrBindings, l.Code, other, c.Slug)
			}
			seenLine[l.Code] = c.Slug
			if l.Code < prevLine {
				return fmt.Errorf("%w: %s: lines are out of order", ErrBindings, path)
			}
			prevLine = l.Code
			if strings.TrimSpace(l.Name) == "" {
				return fmt.Errorf("%w: %s: name is required", ErrBindings, path)
			}
			if l.Stations < 1 {
				return fmt.Errorf("%w: %s: stations must be positive", ErrBindings, path)
			}
			if !slices.Contains(Modes, l.Mode) {
				return fmt.Errorf("%w: %s: mode %q is not one of %s", ErrBindings, path, l.Mode, strings.Join(Modes, ", "))
			}
			if len(l.MasterIDs) == 0 && len(l.RouteIDs) == 0 {
				return fmt.Errorf("%w: %s: binds no relation", ErrBindings, path)
			}
			if err := checkIDs(path, "master_ids", l.MasterIDs); err != nil {
				return err
			}
			if err := checkIDs(path, "route_ids", l.RouteIDs); err != nil {
				return err
			}
			if err := checkIDs(path, "expected_route_ids", l.ExpectedRouteIDs); err != nil {
				return err
			}
			if l.Wikidata != nil && !validQID(*l.Wikidata) {
				return fmt.Errorf("%w: %s: wikidata %q is not a QID", ErrBindings, path, *l.Wikidata)
			}
			if strings.TrimSpace(l.Status) == "" {
				return fmt.Errorf("%w: %s: status is required", ErrBindings, path)
			}
			if strings.TrimSpace(l.Note) == "" {
				return fmt.Errorf("%w: %s: note is required", ErrBindings, path)
			}
		}
	}
	return nil
}

func checkIDs(path, field string, ids []int64) error {
	for i, id := range ids {
		if id <= 0 {
			return fmt.Errorf("%w: %s: %s[%d] is %d", ErrBindings, path, field, i, id)
		}
		if i > 0 && ids[i-1] >= id {
			return fmt.Errorf("%w: %s: %s is not sorted and unique", ErrBindings, path, field)
		}
	}
	return nil
}

func validSlug(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, part := range strings.Split(s, "-") {
		if part == "" {
			return false
		}
		for _, r := range part {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
				return false
			}
		}
	}
	return true
}

func validQID(s string) bool {
	if len(s) < 2 || s[0] != 'Q' {
		return false
	}
	for _, r := range s[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Lines returns every bound line keyed by line code, in table order.
func (b *Bindings) Lines() []BoundLine {
	var out []BoundLine
	for _, c := range b.Cities {
		for _, l := range c.Lines {
			out = append(out, BoundLine{City: c.Slug, LineBinding: l})
		}
	}
	return out
}

// BoundLine is one line of the table together with its city slug.
type BoundLine struct {
	City string
	LineBinding
}

// AllRouteIDs returns every relation ID the table names, sorted and unique.
func (b *Bindings) AllRouteIDs() []int64 {
	seen := map[int64]bool{}
	var out []int64
	for _, l := range b.Lines() {
		for _, id := range append(slices.Clone(l.MasterIDs), l.RouteIDs...) {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	slices.Sort(out)
	return out
}
