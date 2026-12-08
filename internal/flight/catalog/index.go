package catalog

import (
	"slices"
	"strings"
	"unicode"
)

// Index answers airport queries from memory. It is built once from a validated
// Catalog and never changes afterwards, so it is safe for concurrent use.
type Index struct {
	info     Catalog // everything but Airports and Warnings
	airports []Airport
	byIATA   map[string]int
	byICAO   map[string]int
	// searchName and searchCity hold each airport's folded name and serving city, in the same order.
	searchName []string
	searchCity []string
}

// NewIndex indexes a catalog returned by Parse or Import. Airports are kept
// in IATA order, which is also the order of every result.
func NewIndex(c *Catalog) *Index {
	airports := slices.Clone(c.Airports)
	slices.SortFunc(airports, func(a, b Airport) int { return strings.Compare(a.IATACode, b.IATACode) })
	ix := &Index{
		info:       Catalog{SchemaVersion: c.SchemaVersion, Source: c.Source, TimezoneSource: c.TimezoneSource},
		airports:   airports,
		byIATA:     make(map[string]int, len(airports)),
		byICAO:     make(map[string]int, len(airports)),
		searchName: make([]string, len(airports)),
		searchCity: make([]string, len(airports)),
	}
	for i, a := range airports {
		ix.byIATA[a.IATACode] = i
		ix.byICAO[a.ICAOCode] = i
		ix.searchName[i] = fold(a.Name)
		ix.searchCity[i] = fold(a.ServiceCity)
	}
	return ix
}

// Info returns the snapshot description: schema version, source and timezone
// source. Its Airports and Warnings are empty.
func (ix *Index) Info() Catalog { return ix.info }

// Len is the number of airports loaded.
func (ix *Index) Len() int { return len(ix.airports) }

// ByIATA finds an airport by exact (case-insensitive) IATA code.
func (ix *Index) ByIATA(code string) (Airport, bool) {
	i, ok := ix.byIATA[strings.ToUpper(strings.TrimSpace(code))]
	if !ok {
		return Airport{}, false
	}
	return ix.airports[i], true
}

// ByICAO finds an airport by exact (case-insensitive) ICAO code.
func (ix *Index) ByICAO(code string) (Airport, bool) {
	i, ok := ix.byICAO[strings.ToUpper(strings.TrimSpace(code))]
	if !ok {
		return Airport{}, false
	}
	return ix.airports[i], true
}

// Search returns the airports whose name or serving city contains query
// (case-insensitive, plain substring), ordered by IATA code, at most limit of
// them, together with the number of airports that matched. An empty query
// matches every airport. limit must be positive.
func (ix *Index) Search(query string, limit int) (matches []Airport, total int) {
	q := fold(query)
	for i, a := range ix.airports {
		if q != "" && !strings.Contains(ix.searchName[i], q) && !strings.Contains(ix.searchCity[i], q) {
			continue
		}
		total++
		if len(matches) < limit {
			matches = append(matches, a)
		}
	}
	return matches, total
}

// fold lower-cases text and collapses runs of white space, so "Hong  KONG"
// matches "hong kong".
func fold(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), unicode.IsSpace), " ")
}
