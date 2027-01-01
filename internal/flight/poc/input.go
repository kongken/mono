// Package poc is the offline route-resilience analysis of the flight business
// (docs/flight/poc.md). It reads one JSON document of observed flights and the
// date ranges the data source claims to cover, and reports, per directed airport
// pair, how many operating carriers and airline groups were seen, how frequent
// the service is, how much of it is low cost and how confident the "exclusive
// route" and "exclusive group" calls are.
//
// The package uses only the standard library: no network, no clock, no other
// business package. The same input always yields byte-identical output; the
// report carries no generation timestamp.
package poc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// SchemaVersion is the only input and report schema version.
const SchemaVersion = 1

// Input is the parsed analysis input.
type Input struct {
	SchemaVersion int              `json:"schema_version"`
	Coverage      []CoverageRecord `json:"coverage"`
	Flights       []FlightRecord   `json:"flights"`
	// Carriers is optional; see CarrierRecord.
	Carriers []CarrierRecord `json:"carriers,omitempty"`
}

// CoverageRecord states which origin-local dates of one directed route the data
// source claims to have queried. Complete means the source listed every
// operator's flights of the route for the whole range; without it, "0 flights"
// only means "none observed".
type CoverageRecord struct {
	Origin    string `json:"origin"`
	Dest      string `json:"dest"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Complete  bool   `json:"complete"`
}

// FlightRecord is one raw observation: one row of a flight schedule, possibly a
// code-share row of a flight that another row already lists. Record-level
// problems do not fail parsing; Analyze reports them as rejected records.
type FlightRecord struct {
	Origin            string `json:"origin"`
	Dest              string `json:"dest"`
	OperatingCarrier  string `json:"operating_carrier"`
	OperatingFlightNo string `json:"operating_flight_no"`
	MarketingCarrier  string `json:"marketing_carrier,omitempty"`
	MarketingFlightNo string `json:"marketing_flight_no,omitempty"`
	// Departure is an RFC 3339 timestamp with an offset, read as the origin's
	// local wall clock: its literal date is the origin-local date.
	Departure string `json:"departure"`
}

var (
	airportRE = regexp.MustCompile(`^[A-Z]{3}$`)
	carrierRE = regexp.MustCompile(`^[A-Z0-9]{2}$`)
)

// ParseInput decodes and validates the structure of an input document: strict
// JSON (unknown fields and trailing data are errors), the schema version, and
// well-formed, non-duplicated coverage and carrier records. Flight rows are not
// judged here.
// Every returned problem is an input error (the CLI exits with 2).
func ParseInput(data []byte) (Input, error) {
	var in Input
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return Input{}, fmt.Errorf("decode input: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Input{}, errors.New("decode input: unexpected data after the JSON document")
	}
	if in.SchemaVersion != SchemaVersion {
		return Input{}, fmt.Errorf("schema_version must be %d, got %d", SchemaVersion, in.SchemaVersion)
	}
	seen := map[routeKey]bool{}
	for i := range in.Coverage {
		c := &in.Coverage[i]
		c.Origin = strings.ToUpper(strings.TrimSpace(c.Origin))
		c.Dest = strings.ToUpper(strings.TrimSpace(c.Dest))
		c.StartDate = strings.TrimSpace(c.StartDate)
		c.EndDate = strings.TrimSpace(c.EndDate)
		where := fmt.Sprintf("coverage[%d]", i)
		if !airportRE.MatchString(c.Origin) || !airportRE.MatchString(c.Dest) {
			return Input{}, fmt.Errorf("%s: origin and dest must be IATA airport codes (three letters)", where)
		}
		if c.Origin == c.Dest {
			return Input{}, fmt.Errorf("%s: origin and dest must differ", where)
		}
		start, err := time.Parse(dateLayout, c.StartDate)
		if err != nil {
			return Input{}, fmt.Errorf("%s: start_date must be YYYY-MM-DD: %w", where, err)
		}
		end, err := time.Parse(dateLayout, c.EndDate)
		if err != nil {
			return Input{}, fmt.Errorf("%s: end_date must be YYYY-MM-DD: %w", where, err)
		}
		if end.Before(start) {
			return Input{}, fmt.Errorf("%s: end_date is before start_date", where)
		}
		k := routeKey{c.Origin, c.Dest}
		if seen[k] {
			return Input{}, fmt.Errorf("%s: duplicate coverage for %s->%s", where, c.Origin, c.Dest)
		}
		seen[k] = true
	}
	if err := normalizeCarriers(in.Carriers); err != nil {
		return Input{}, err
	}
	return in, nil
}

const dateLayout = "2006-01-02"

type routeKey struct{ origin, dest string }
