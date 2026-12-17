package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata" // zone names are validated with the build's own tz database, not the host's
)

var (
	icaoPattern   = regexp.MustCompile(`^[A-Z0-9]{3,4}$`)
	sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// maxProblems bounds how many findings one LoadError lists.
const maxProblems = 20

// LoadError lists what is wrong with a catalog file. Nothing is loaded when it
// is returned.
type LoadError struct {
	Problems []string
	// More is how many further problems were found but not listed.
	More int
}

func (e *LoadError) Error() string {
	text := "airport catalog is not valid: " + strings.Join(e.Problems, "; ")
	if e.More > 0 {
		text += fmt.Sprintf("; and %d more", e.More)
	}
	return text
}

// LoadFile reads and validates a catalog JSON file written by Marshal.
func LoadFile(path string) (*Catalog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read airport catalog: %w", err)
	}
	return Parse(data)
}

// airportDoc and catalogDoc decode the document so that a missing or null
// latitude_deg/longitude_deg is told apart from a real 0 (a float64 cannot).
// Fields of the embedded types with the same JSON name are shadowed by the
// shallower ones, and unknown fields are still refused.
type airportDoc struct {
	Airport
	Latitude  *float64 `json:"latitude_deg"`
	Longitude *float64 `json:"longitude_deg"`
}

type catalogDoc struct {
	Catalog
	Airports []airportDoc `json:"airports"`
}

// Parse decodes and validates a catalog document. The format is strict:
// unknown fields, trailing data, an unsupported schema_version, a missing or
// malformed required field (a missing or null coordinate included; 0 is a
// valid coordinate), an unknown zone name, a coordinate out of range and any
// duplicate IATA code, ICAO code or source id are all refused. A zone of
// "unknown" is valid and stays unknown. The catalog must hold at least one
// airport. Each airport is checked by the same rules Import applies.
func Parse(data []byte) (*Catalog, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var doc catalogDoc
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode airport catalog: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("decode airport catalog: unexpected data after the JSON document")
	}
	c := doc.Catalog
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if c.SchemaVersion != SchemaVersion {
		add("schema_version is %d, want %d", c.SchemaVersion, SchemaVersion)
	}
	if strings.TrimSpace(c.Source.Name) == "" {
		add("source.name is empty")
	}
	if !sha256Pattern.MatchString(c.Source.InputSHA256) {
		add("source.input_sha256 is not a lowercase hex SHA-256")
	}
	for _, d := range []struct {
		name  string
		value *string
	}{{"source.snapshot_date", c.Source.SnapshotDate}, {"source.retrieved_at", c.Source.RetrievedAt}} {
		if d.value == nil {
			continue
		}
		if _, err := time.Parse("2006-01-02", *d.value); err != nil || !datePattern.MatchString(*d.value) {
			add("%s %q is not YYYY-MM-DD", d.name, *d.value)
		}
	}
	if len(doc.Airports) == 0 {
		add("airports is empty")
	}

	airports := make([]Airport, len(doc.Airports))
	label := make([]string, len(doc.Airports))
	for i, d := range doc.Airports {
		a := d.Airport
		label[i] = fmt.Sprintf("airports[%d]", i)
		if a.IATACode != "" {
			label[i] += " " + a.IATACode
		}
		// A coordinate that is absent or null is never read as 0.
		if d.Latitude == nil {
			add("%s: latitude_deg is missing or null", label[i])
		} else {
			a.Latitude = *d.Latitude
		}
		if d.Longitude == nil {
			add("%s: longitude_deg is missing or null", label[i])
		} else {
			a.Longitude = *d.Longitude
		}
		for _, p := range airportProblems(a) {
			if p.Code == CodeInvalidCoordinates && (d.Latitude == nil || d.Longitude == nil) {
				continue // already reported as missing; the placeholder 0 is not a finding
			}
			add("%s: %s", label[i], p.Message)
		}
		airports[i] = a
	}
	for _, d := range duplicates(airports) {
		var where []string
		for _, i := range d.Indexes {
			where = append(where, label[i])
		}
		add("duplicate %s %s shared by %s", d.Field, d.Key, strings.Join(where, " and "))
	}
	if len(problems) > 0 {
		e := &LoadError{Problems: problems}
		if len(problems) > maxProblems {
			e.Problems, e.More = problems[:maxProblems], len(problems)-maxProblems
		}
		return nil, e
	}
	c.Airports = airports
	return &c, nil
}
