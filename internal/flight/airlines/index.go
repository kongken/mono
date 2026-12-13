package airlines

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode"
)

// Loaded is a validated seed together with what the service needs to describe
// it: the digest of the exact bytes and the non-fatal findings.
type Loaded struct {
	Catalog  *Catalog
	SHA256   string
	Warnings []Diagnostic
}

// LoadFile reads and validates a seed file with the same rules as Parse. A seed
// that breaks a rule is refused as a whole; warnings (a missing code, a file
// that is not in canonical form) do not stop loading and are returned.
func LoadFile(path string) (*Loaded, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read airline catalog: %w", err)
	}
	c, warnings, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("airline catalog %s is not valid: %w", path, err)
	}
	sum := sha256.Sum256(data)
	return &Loaded{Catalog: c, SHA256: hex.EncodeToString(sum[:]), Warnings: warnings}, nil
}

// Index answers airline queries from memory. It is built once from a validated
// Catalog and never changes afterwards, so it is safe for concurrent use.
type Index struct {
	info     Catalog // everything but Airlines
	sha256   string
	airlines []Airline // canonical order: IATA, ICAO, Wikidata id
	byIATA   map[string]int
	byICAO   map[string]int
	// names holds each airline's folded name, in the same order.
	names []string
}

// NewIndex indexes a catalog returned by Parse. The order of the catalog (the
// canonical order) is the order of every result.
func NewIndex(c *Catalog, sha256 string) *Index {
	ix := &Index{
		info:     Catalog{SchemaVersion: c.SchemaVersion, Source: c.Source, Scope: c.Scope},
		sha256:   sha256,
		airlines: slices.Clone(c.Airlines),
		byIATA:   map[string]int{},
		byICAO:   map[string]int{},
		names:    make([]string, len(c.Airlines)),
	}
	for i, a := range ix.airlines {
		if a.IATACode != nil {
			ix.byIATA[*a.IATACode] = i
		}
		if a.ICAOCode != nil {
			ix.byICAO[*a.ICAOCode] = i
		}
		ix.names[i] = fold(a.Name)
	}
	return ix
}

// Info returns the seed description (schema, source and scope); Airlines is empty.
func (ix *Index) Info() Catalog { return ix.info }

// SHA256 is the hex digest of the seed bytes the index was built from.
func (ix *Index) SHA256() string { return ix.sha256 }

// Len is the number of airlines loaded.
func (ix *Index) Len() int { return len(ix.airlines) }

// ByIATA finds an airline by exact (case-insensitive) IATA designator.
func (ix *Index) ByIATA(code string) (Airline, bool) {
	i, ok := ix.byIATA[normalizeCode(code)]
	if !ok {
		return Airline{}, false
	}
	return ix.airlines[i], true
}

// ByICAO finds an airline by exact (case-insensitive) ICAO designator.
func (ix *Index) ByICAO(code string) (Airline, bool) {
	i, ok := ix.byICAO[normalizeCode(code)]
	if !ok {
		return Airline{}, false
	}
	return ix.airlines[i], true
}

// Search returns the airlines whose name contains query (case-insensitive, plain
// substring) or whose IATA or ICAO designator equals it, in catalog order, at
// most limit of them, with the number that matched. An empty query matches every
// airline. limit must be positive.
func (ix *Index) Search(query string, limit int) (matches []Airline, total int) {
	q := fold(query)
	code := normalizeCode(query)
	for i, a := range ix.airlines {
		if q != "" && !strings.Contains(ix.names[i], q) && !hasCode(a, code) {
			continue
		}
		total++
		if len(matches) < limit {
			matches = append(matches, a)
		}
	}
	return matches, total
}

func hasCode(a Airline, code string) bool {
	return code != "" && ((a.IATACode != nil && *a.IATACode == code) || (a.ICAOCode != nil && *a.ICAOCode == code))
}

// fold lower-cases text and collapses runs of white space.
func fold(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), unicode.IsSpace), " ")
}
