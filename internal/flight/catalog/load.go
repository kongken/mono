package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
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

// Parse decodes and validates a catalog document. The format is strict:
// unknown fields, trailing data, an unsupported schema_version, a missing or
// malformed required field, an unknown zone name, a coordinate out of range
// and any duplicate IATA code, ICAO code or source id are all refused. A zone
// of "unknown" is valid and stays unknown. The catalog must hold at least one
// airport.
func Parse(data []byte) (*Catalog, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c Catalog
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("decode airport catalog: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("decode airport catalog: unexpected data after the JSON document")
	}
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
	if len(c.Airports) == 0 {
		add("airports is empty")
	}

	iata := map[string]string{}
	icao := map[string]string{}
	ids := map[string]string{}
	for i, a := range c.Airports {
		at := fmt.Sprintf("airports[%d]", i)
		if a.IATACode != "" {
			at += " " + a.IATACode
		}
		if !iataPattern.MatchString(a.IATACode) {
			add("%s: iata_code %q is not three capital letters", at, a.IATACode)
		} else if first, dup := iata[a.IATACode]; dup {
			add("%s: duplicate iata_code (also %s)", at, first)
		} else {
			iata[a.IATACode] = at
		}
		if !icaoPattern.MatchString(a.ICAOCode) {
			add("%s: icao_code %q is not three or four capital letters or digits", at, a.ICAOCode)
		} else if first, dup := icao[a.ICAOCode]; dup {
			add("%s: duplicate icao_code %s (also %s)", at, a.ICAOCode, first)
		} else {
			icao[a.ICAOCode] = at
		}
		if a.SourceID == "" {
			add("%s: source_id is empty", at)
		} else if first, dup := ids[a.SourceID]; dup {
			add("%s: duplicate source_id %s (also %s)", at, a.SourceID, first)
		} else {
			ids[a.SourceID] = at
		}
		if strings.TrimSpace(a.Name) == "" {
			add("%s: name is empty", at)
		}
		if strings.TrimSpace(a.CountryCode) == "" {
			add("%s: country_code is empty", at)
		}
		if !validCoordinate(a.Latitude, 90) || !validCoordinate(a.Longitude, 180) {
			add("%s: coordinates (%v, %v) are out of range", at, a.Latitude, a.Longitude)
		}
		if err := checkTimezone(a.Timezone); err != nil {
			add("%s: %v", at, err)
		}
	}
	if len(problems) > 0 {
		e := &LoadError{Problems: problems}
		if len(problems) > maxProblems {
			e.Problems, e.More = problems[:maxProblems], len(problems)-maxProblems
		}
		return nil, e
	}
	return &c, nil
}

func validCoordinate(v, limit float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= -limit && v <= limit
}

func checkTimezone(zone string) error {
	switch zone {
	case UnknownTimezone:
		return nil
	case "", "Local":
		return fmt.Errorf("timezone %q is neither an IANA zone nor %q", zone, UnknownTimezone)
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return fmt.Errorf("timezone %q is not an IANA zone", zone)
	}
	return nil
}
