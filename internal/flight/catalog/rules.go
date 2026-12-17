package catalog

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// The rules in this file are the single definition of a valid catalog airport.
// Import applies them to what it is about to write and Parse applies them to
// what a service is about to load, so a catalog the importer writes is always a
// catalog the service accepts.

// Diagnostic codes for the shared rules (see also the codes in catalog.go).
const (
	CodeInvalidIATACode = "invalid_iata_code"
	CodeInvalidICAOCode = "invalid_icao_code"
	CodeInvalidTimezone = "invalid_timezone"
	CodeDuplicateICAO   = "duplicate_icao_code"
	CodeDuplicateSource = "duplicate_source_id"
)

// problem is one broken rule of one airport.
type problem struct {
	Code    string
	Message string
}

// airportProblems checks one airport against every per-airport rule.
func airportProblems(a Airport) []problem {
	var ps []problem
	add := func(code, format string, args ...any) {
		ps = append(ps, problem{Code: code, Message: fmt.Sprintf(format, args...)})
	}
	if !iataPattern.MatchString(a.IATACode) {
		add(CodeInvalidIATACode, "iata_code %q is not three capital letters", a.IATACode)
	}
	switch {
	case a.ICAOCode == "":
		add(CodeMissingICAOCode, "icao_code is missing")
	case !icaoPattern.MatchString(a.ICAOCode):
		add(CodeInvalidICAOCode, "icao_code %q is not three or four capital letters or digits", a.ICAOCode)
	}
	if a.SourceID == "" {
		add(CodeMissingSourceID, "source_id is empty")
	}
	if strings.TrimSpace(a.Name) == "" {
		add(CodeMissingName, "name is empty")
	}
	if strings.TrimSpace(a.CountryCode) == "" {
		add(CodeMissingCountry, "country_code is empty")
	}
	if !validCoordinate(a.Latitude, 90) || !validCoordinate(a.Longitude, 180) {
		add(CodeInvalidCoordinates, "coordinates (%v, %v) are not valid decimal degrees (latitude -90..90, longitude -180..180)", a.Latitude, a.Longitude)
	}
	if err := checkTimezone(a.Timezone); err != nil {
		add(CodeInvalidTimezone, "%v", err)
	}
	return ps
}

// duplicate is a key shared by several airports of one catalog.
type duplicate struct {
	Code    string // CodeDuplicateIATA, CodeDuplicateICAO or CodeDuplicateSource
	Field   string // the JSON field name
	Key     string
	Indexes []int // positions in the airport list, ascending, at least two
}

// duplicates finds every IATA code, ICAO code and source id used by more than
// one airport. Nothing is resolved: a duplicate makes the catalog invalid.
func duplicates(airports []Airport) []duplicate {
	var out []duplicate
	for _, f := range []struct {
		code, field string
		key         func(Airport) string
	}{
		{CodeDuplicateIATA, "iata_code", func(a Airport) string { return a.IATACode }},
		{CodeDuplicateICAO, "icao_code", func(a Airport) string { return a.ICAOCode }},
		{CodeDuplicateSource, "source_id", func(a Airport) string { return a.SourceID }},
	} {
		seen := map[string][]int{}
		var order []string
		for i, a := range airports {
			k := f.key(a)
			if k == "" {
				continue // reported as missing by airportProblems
			}
			if _, ok := seen[k]; !ok {
				order = append(order, k)
			}
			seen[k] = append(seen[k], i)
		}
		for _, k := range order {
			if len(seen[k]) > 1 {
				out = append(out, duplicate{Code: f.code, Field: f.field, Key: k, Indexes: seen[k]})
			}
		}
	}
	return out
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
