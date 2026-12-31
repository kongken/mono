package osmgeo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

// CatalogFormat is the value of "format" in a metro-catalog/1 document, the
// Metro admin console's import/export format. Only the fields the geographic
// package joins on are read; everything else is ignored, so an export from a
// newer console still checks.
const CatalogFormat = "metro-catalog/1"

// OperatingStatus is the catalog status whose lines the package covers. A
// planned or retired line has no operating geometry to draw.
const OperatingStatus = "operating"

// CatalogLine is one operating line of the Metro catalog.
type CatalogLine struct {
	City   string `json:"city"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// CatalogCity is one city of the Metro catalog.
type CatalogCity struct {
	Slug string `json:"slug"`
}

// Catalog is the part of a metro-catalog/1 export the package checks against.
type Catalog struct {
	Format string        `json:"format"`
	Cities []CatalogCity `json:"cities"`
	Lines  []CatalogLine `json:"lines"`
}

// ErrCatalog is returned by LoadCatalog when the document is not a catalog.
var ErrCatalog = errors.New("invalid metro-catalog/1 document")

// LoadCatalog decodes a metro-catalog/1 export. Unknown fields are accepted:
// the catalog has fields this package does not join on, and it may grow more.
func LoadCatalog(data []byte) (*Catalog, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	c := &Catalog{}
	if err := dec.Decode(c); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCatalog, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: data after the document", ErrCatalog)
	}
	if c.Format != CatalogFormat {
		return nil, fmt.Errorf("%w: format is %q, want %q", ErrCatalog, c.Format, CatalogFormat)
	}
	return c, nil
}

// Operating returns the catalog's operating lines, sorted by city then code.
func (c *Catalog) Operating() []CatalogLine {
	var out []CatalogLine
	for _, l := range c.Lines {
		if l.Status == OperatingStatus {
			out = append(out, l)
		}
	}
	slices.SortStableFunc(out, func(a, b CatalogLine) int {
		if a.City != b.City {
			return cmpString(a.City, b.City)
		}
		return cmpString(a.Code, b.Code)
	})
	return out
}

// CitySlugs returns the catalog's city slugs, sorted.
func (c *Catalog) CitySlugs() []string {
	out := make([]string, 0, len(c.Cities))
	for _, city := range c.Cities {
		out = append(out, city.Slug)
	}
	slices.Sort(out)
	return out
}

func cmpString(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// crossCheck compares the table with the catalog in both directions: every
// operating catalog line must be bound, and every bound line must still be an
// operating catalog line. It reports differences as errors, because a package
// built from a table that no longer matches the catalog would draw a line the
// catalog does not have, or silently leave one out.
func (b *Bindings) crossCheck(c *Catalog, d *Diagnostics) {
	bound := map[string]BoundLine{}
	for _, l := range b.Lines() {
		bound[l.Code] = l
	}
	catalogCities := map[string]bool{}
	for _, slug := range c.CitySlugs() {
		catalogCities[slug] = true
	}
	for _, line := range c.Operating() {
		boundLine, ok := bound[line.Code]
		switch {
		case !ok:
			d.ErrorFor(line.City, line.Code, CodeCatalogLineUnbound,
				"the catalog has this operating line but the binding table does not")
			continue
		case boundLine.City != line.City:
			d.ErrorFor(line.City, line.Code, CodeCatalogCityMismatch,
				"the binding table puts the line in city %q", boundLine.City)
		case boundLine.Name != line.Name:
			d.ErrorFor(line.City, line.Code, CodeCatalogNameMismatch,
				"the binding table calls the line %q but the catalog calls it %q", boundLine.Name, line.Name)
		}
	}
	for _, l := range b.Lines() {
		if !catalogCities[l.City] {
			d.ErrorFor(l.City, l.Code, CodeCatalogCityMismatch,
				"the binding table has a line in a city the catalog does not have")
		}
	}
	operating := map[string]bool{}
	for _, line := range c.Operating() {
		operating[line.Code] = true
	}
	for _, l := range b.Lines() {
		if !operating[l.Code] && catalogCities[l.City] {
			d.ErrorFor(l.City, l.Code, CodeCatalogLineUnknown,
				"the binding table binds a line the catalog does not have as an operating line")
		}
	}
}
