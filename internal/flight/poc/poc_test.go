package poc

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden reports in testdata")

func cov(origin, dest, start, end string, complete bool) CoverageRecord {
	return CoverageRecord{Origin: origin, Dest: dest, StartDate: start, EndDate: end, Complete: complete}
}

func fl(origin, dest, carrier, no, departure string) FlightRecord {
	return FlightRecord{Origin: origin, Dest: dest, OperatingCarrier: carrier, OperatingFlightNo: no, Departure: departure}
}

func analyze(cs []CoverageRecord, fs ...FlightRecord) Report {
	return Analyze(Input{SchemaVersion: SchemaVersion, Coverage: cs, Flights: fs})
}

func route(t *testing.T, r Report, origin, dest string) RouteReport {
	t.Helper()
	for _, rt := range r.Routes {
		if rt.Origin == origin && rt.Dest == dest {
			return rt
		}
	}
	t.Fatalf("route %s->%s not in report: %+v", origin, dest, r.Routes)
	return RouteReport{}
}

func f64(t *testing.T, name string, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s = null, want %v", name, want)
		return
	}
	if *got != want {
		t.Errorf("%s = %v, want %v", name, *got, want)
	}
}

func isNull(t *testing.T, name string, got *float64) {
	t.Helper()
	if got != nil {
		t.Errorf("%s = %v, want null", name, *got)
	}
}

const week = "2026-03-02" // Monday; the sample week is 03-02..03-08

func weekCov(complete bool) []CoverageRecord {
	return []CoverageRecord{cov("ZZA", "ZZB", "2026-03-02", "2026-03-08", complete)}
}

// The hand-computed example of docs/flight/poc.md: six rows are four flights of
// two carriers, shares 3:1 give HHI 0.75² + 0.25² = 0.625, departures on
// 03-02, 03-03, 03-05 and 03-06 (08:00) give gaps 24h, 48h, 24h.
func TestSixRowsDeduplicateToFourFlights(t *testing.T) {
	r := analyze(weekCov(true),
		fl("ZZA", "ZZB", "Z1", "Z1101", "2026-03-02T08:00:00+08:00"),
		FlightRecord{Origin: "ZZA", Dest: "ZZB", OperatingCarrier: "Z1", OperatingFlightNo: "Z1101", MarketingCarrier: "Z2", MarketingFlightNo: "Z2 9101", Departure: "2026-03-02T08:00:00+08:00"},
		fl("zza", "zzb", "z1", " 0101 ", "2026-03-03T08:00:00+08:00"),
		fl("ZZA", "ZZB", "Z2", "201", "2026-03-05T08:00:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-06T08:00:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-06T08:00:00.000+08:00"),
	)
	if r.Summary.InputRecords != 6 || r.Summary.AcceptedRecords != 6 || r.Summary.RejectedRecords != 0 {
		t.Fatalf("summary = %+v", r.Summary)
	}
	rt := route(t, r, "ZZA", "ZZB")
	if rt.FlightCount != 4 || rt.MergedDuplicateRows != 2 || rt.OperatorCount != 2 {
		t.Fatalf("flights=%d merged=%d operators=%d, want 4, 2, 2", rt.FlightCount, rt.MergedDuplicateRows, rt.OperatorCount)
	}
	f64(t, "market_hhi", rt.MarketHHI, 0.625)
	f64(t, "max_flight_gap_hours", rt.MaxFlightGapHours, 48)
	f64(t, "avg_flight_gap_hours", rt.AvgFlightGapHours, 32)
	f64(t, "daily_frequency", rt.DailyFrequency, 0.5714)
	f64(t, "weekly_frequency", rt.WeeklyFrequency, 4)
	if rt.Status != StatusMultiOperator || rt.Confidence != ConfidenceHigh {
		t.Errorf("status = %s/%s", rt.Status, rt.Confidence)
	}
	wantOps := []OperatorShare{
		{Carrier: "Z1", Flights: 3, Share: 0.75, OperatingModel: ModelUnknown},
		{Carrier: "Z2", Flights: 1, Share: 0.25, OperatingModel: ModelUnknown},
	}
	if !reflect.DeepEqual(rt.Operators, wantOps) {
		t.Errorf("operators = %+v, want %+v", rt.Operators, wantOps)
	}
	// The code-share row's marketing number is kept next to the operating one.
	if got := rt.Flights[0].MarketingFlightNo; !reflect.DeepEqual(got, []string{"Z1101", "Z29101"}) {
		t.Errorf("marketing of the first flight = %v", got)
	}
	// A missing marketing number equals the operating number.
	if got := rt.Flights[1].MarketingFlightNo; !reflect.DeepEqual(got, []string{"Z1101"}) {
		t.Errorf("marketing of the second flight = %v", got)
	}
}

func TestNormalizeFlightNo(t *testing.T) {
	cases := []struct {
		carrier, raw, want, code string
	}{
		{"Z1", "101", "Z1101", ""},
		{"Z1", "Z1101", "Z1101", ""},
		{"Z1", " z1 0101 ", "Z1101", ""},
		{"Z1", "0001", "Z11", ""},
		{"Z1", "9999", "Z19999", ""},
		{"9C", "9C8888", "9C8888", ""},
		{"Z1", "0000", "", RejectInvalidFlightNo},
		{"Z1", "", "", RejectInvalidFlightNo},
		{"Z1", "Z1", "", RejectInvalidFlightNo},
		{"Z1", "12345", "", RejectInvalidFlightNo},
		{"Z1", "Z2101", "", RejectInvalidFlightNo},
		{"Z1", "10-1", "", RejectInvalidFlightNo},
		{"Z1", "101A", "", RejectUnsupportedSuffix},
		{"Z1", "z1 0101c", "", RejectUnsupportedSuffix},
	}
	for _, c := range cases {
		got, err := normalizeFlightNo("operating_flight_no", c.carrier, c.raw)
		switch {
		case c.code == "" && err != nil:
			t.Errorf("%s %q: unexpected %v", c.carrier, c.raw, err)
		case c.code == "" && got != c.want:
			t.Errorf("%s %q = %q, want %q", c.carrier, c.raw, got, c.want)
		case c.code != "" && (err == nil || err.code != c.code):
			t.Errorf("%s %q: err = %v, want code %s", c.carrier, c.raw, err, c.code)
		}
	}
}

func TestRejectedRecords(t *testing.T) {
	good := fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00")
	mut := func(f func(*FlightRecord)) FlightRecord {
		r := good
		f(&r)
		return r
	}
	cases := []struct {
		name string
		rec  FlightRecord
		code string
		// whether the rejection is attached to ZZA->ZZB
		onRoute bool
	}{
		{"bad origin", mut(func(r *FlightRecord) { r.Origin = "ZZ" }), RejectInvalidAirport, false},
		{"bad dest", mut(func(r *FlightRecord) { r.Dest = "Z1B" }), RejectInvalidAirport, false},
		{"empty origin", mut(func(r *FlightRecord) { r.Origin = "" }), RejectInvalidAirport, false},
		{"same airport", mut(func(r *FlightRecord) { r.Dest = "zza" }), RejectSameAirport, false},
		{"bad carrier", mut(func(r *FlightRecord) { r.OperatingCarrier = "ZZZ" }), RejectInvalidCarrier, true},
		{"digit-only carrier", mut(func(r *FlightRecord) { r.OperatingCarrier = "12" }), RejectInvalidCarrier, true},
		{"missing flight no", mut(func(r *FlightRecord) { r.OperatingFlightNo = "" }), RejectInvalidFlightNo, true},
		{"suffix", mut(func(r *FlightRecord) { r.OperatingFlightNo = "101A" }), RejectUnsupportedSuffix, true},
		{"marketing suffix", mut(func(r *FlightRecord) { r.MarketingFlightNo = "9001B" }), RejectUnsupportedSuffix, true},
		{"marketing carrier only", mut(func(r *FlightRecord) { r.MarketingCarrier = "Z2" }), RejectMarketingIncomplete, true},
		{"bad marketing carrier", mut(func(r *FlightRecord) { r.MarketingCarrier, r.MarketingFlightNo = "Z", "9" }), RejectInvalidCarrier, true},
		{"no offset", mut(func(r *FlightRecord) { r.Departure = "2026-03-02T08:00:00" }), RejectInvalidDeparture, true},
		{"date only", mut(func(r *FlightRecord) { r.Departure = "2026-03-02" }), RejectInvalidDeparture, true},
		{"empty departure", mut(func(r *FlightRecord) { r.Departure = "" }), RejectInvalidDeparture, true},
	}
	for _, c := range cases {
		r := analyze(weekCov(true), c.rec)
		if r.Summary.RejectedRecords != 1 || r.Summary.AcceptedRecords != 0 || len(r.Rejected) != 1 {
			t.Errorf("%s: summary %+v rejected %+v", c.name, r.Summary, r.Rejected)
			continue
		}
		got := r.Rejected[0]
		if got.Code != c.code || got.Record != 1 || got.Message == "" {
			t.Errorf("%s: rejection = %+v, want code %s record 1", c.name, got, c.code)
		}
		if c.onRoute {
			if got.Origin != "ZZA" || got.Dest != "ZZB" || route(t, r, "ZZA", "ZZB").RejectedRecords != 1 {
				t.Errorf("%s: not attached to its route: %+v", c.name, got)
			}
		} else if got.Origin != "" || got.Dest != "" {
			t.Errorf("%s: rejection carries airports %+v", c.name, got)
		}
	}
}

// A rejected row of a route may be a flight of another operator, so it blocks
// the "confirmed exclusive" call of that route.
func TestRejectedRecordBlocksExclusiveConfirmation(t *testing.T) {
	flights := []FlightRecord{
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-03T08:00:00+08:00"),
	}
	rt := route(t, analyze(weekCov(true), flights...), "ZZA", "ZZB")
	if rt.Status != StatusConfirmedExclusive {
		t.Fatalf("baseline status = %s", rt.Status)
	}
	bad := fl("ZZA", "ZZB", "Z2", "201A", "2026-03-04T08:00:00+08:00")
	rt = route(t, analyze(weekCov(true), append(flights, bad)...), "ZZA", "ZZB")
	if rt.Status != StatusSingleObserved || !contains(rt.Reasons, ReasonRejectedRecords) {
		t.Errorf("status = %s reasons = %v, want single_observed with rejected_records_present", rt.Status, rt.Reasons)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestCrossDayAndCrossTimezoneGaps(t *testing.T) {
	// Same wall clock in two offsets: 23:00+08:00 is 15:00Z, 23:00-05:00 is 04:00Z
	// of the next UTC day. The gap is 13h on the absolute timeline although the
	// literal times are equal.
	r := analyze([]CoverageRecord{cov("ZZA", "ZZB", "2026-03-02", "2026-03-03", true)},
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T23:00:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "102", "2026-03-02T23:00:00-05:00"),
	)
	rt := route(t, r, "ZZA", "ZZB")
	f64(t, "max gap", rt.MaxFlightGapHours, 13)
	f64(t, "avg gap", rt.AvgFlightGapHours, 13)
	// Sorted by absolute time: the +08:00 flight departs first.
	if rt.Flights[0].OperatingFlightNo != "Z1101" || rt.Flights[1].OperatingFlightNo != "Z1102" {
		t.Errorf("order = %+v", rt.Flights)
	}

	// A flight across midnight: 23:30 and 00:30 local are one hour apart and on
	// two local dates.
	r = analyze([]CoverageRecord{cov("ZZA", "ZZB", "2026-03-02", "2026-03-03", true)},
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T23:30:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "102", "2026-03-03T00:30:00+08:00"),
	)
	f64(t, "midnight gap", route(t, r, "ZZA", "ZZB").MaxFlightGapHours, 1)
}

// The window is counted in origin-local dates taken literally from the
// timestamp, not in UTC dates.
func TestWindowUsesOriginLocalDate(t *testing.T) {
	cs := []CoverageRecord{cov("ZZA", "ZZB", "2026-03-02", "2026-03-08", true)}
	r := analyze(cs,
		// Local 03-02 00:30 is still 03-01 in UTC: inside the window.
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T00:30:00+01:00"),
		// Local 03-08 23:30 is inside; local 03-09 00:30 (03-08 in UTC) is outside.
		fl("ZZA", "ZZB", "Z1", "102", "2026-03-08T23:30:00+01:00"),
		fl("ZZA", "ZZB", "Z1", "103", "2026-03-09T00:30:00+01:00"),
		// Local 03-01 23:30 is outside although it is 03-02 in UTC.
		fl("ZZA", "ZZB", "Z1", "104", "2026-03-01T23:30:00-01:00"),
	)
	rt := route(t, r, "ZZA", "ZZB")
	if rt.FlightCount != 2 || rt.OutsideCoverageFlights != 2 {
		t.Fatalf("flights=%d outside=%d, want 2 and 2", rt.FlightCount, rt.OutsideCoverageFlights)
	}
	f64(t, "weekly", rt.WeeklyFrequency, 2)
	if rt.Coverage == nil || rt.Coverage.Days != 7 {
		t.Errorf("coverage = %+v", rt.Coverage)
	}
}

func TestSameInstantWithDifferentOffsetsMergesOrderIndependently(t *testing.T) {
	a := fl("ZZA", "ZZB", "Z1", "101", "2026-03-04T00:00:00Z")
	b := fl("ZZA", "ZZB", "Z1", "101", "2026-03-04T08:00:00+08:00")
	cs := []CoverageRecord{cov("ZZA", "ZZB", "2026-03-04", "2026-03-04", true)}
	r1, r2 := analyze(cs, a, b), analyze(cs, b, a)
	if n := route(t, r1, "ZZA", "ZZB").FlightCount; n != 1 {
		t.Fatalf("flight count = %d, want 1", n)
	}
	j1, _ := r1.JSON()
	j2, _ := r2.JSON()
	if !bytes.Equal(j1, j2) {
		t.Errorf("row order changed the report:\n%s\n%s", j1, j2)
	}
}

func TestDirectedPairsAreSeparate(t *testing.T) {
	r := analyze(nil,
		fl("ZZB", "ZZA", "Z2", "201", "2026-03-02T08:00:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-03T08:00:00+08:00"),
	)
	if len(r.Routes) != 2 || r.Routes[0].Origin != "ZZA" || r.Routes[1].Origin != "ZZB" {
		t.Fatalf("routes = %+v", r.Routes)
	}
	if route(t, r, "ZZA", "ZZB").OperatorCount != 1 || route(t, r, "ZZB", "ZZA").OperatorCount != 1 {
		t.Errorf("operators leaked between directions")
	}
}

func TestStatusAndConfidence(t *testing.T) {
	two := []FlightRecord{
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-03T08:00:00+08:00"),
	}
	one := two[:1]
	multi := []FlightRecord{
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00"),
		fl("ZZA", "ZZB", "Z2", "201", "2026-03-03T08:00:00+08:00"),
	}
	shortComplete := []CoverageRecord{cov("ZZA", "ZZB", "2026-03-02", "2026-03-04", true)}
	cases := []struct {
		name       string
		cov        []CoverageRecord
		flights    []FlightRecord
		status     string
		confidence string
		reasons    []string
		basis      string
	}{
		{"complete week, one carrier", weekCov(true), two, StatusConfirmedExclusive, ConfidenceHigh,
			[]string{ReasonSingleOperatorFound, ReasonCoverageComplete}, FrequencyComplete},
		{"complete week, one carrier, one flight", weekCov(true), one, StatusConfirmedExclusive, ConfidenceHigh,
			[]string{ReasonSingleOperatorFound, ReasonCoverageComplete}, FrequencyComplete},
		{"incomplete week, one carrier", weekCov(false), two, StatusSingleObserved, ConfidenceLow,
			[]string{ReasonSingleOperatorFound, ReasonCoverageIncomplete}, FrequencyLowerBound},
		{"no coverage, one carrier", nil, two, StatusSingleObserved, ConfidenceLow,
			[]string{ReasonSingleOperatorFound, ReasonCoverageUnknown}, FrequencyUnavailable},
		{"complete but short window, one carrier", shortComplete, two, StatusSingleObserved, ConfidenceLow,
			[]string{ReasonSingleOperatorFound, ReasonCoverageComplete, ReasonWindowTooShort}, FrequencyComplete},
		{"incomplete, single flight", weekCov(false), one, StatusUndetermined, ConfidenceNone,
			[]string{ReasonInsufficientSample, ReasonCoverageIncomplete}, FrequencyLowerBound},
		{"complete short window, single flight", shortComplete, one, StatusUndetermined, ConfidenceNone,
			[]string{ReasonInsufficientSample, ReasonCoverageComplete, ReasonWindowTooShort}, FrequencyComplete},
		{"complete week, no flights", weekCov(true), nil, StatusUndetermined, ConfidenceNone,
			[]string{ReasonNoFlights, ReasonCoverageComplete}, FrequencyComplete},
		{"incomplete week, no flights", weekCov(false), nil, StatusUndetermined, ConfidenceNone,
			[]string{ReasonNoFlights, ReasonCoverageIncomplete}, FrequencyLowerBound},
		{"complete week, two carriers", weekCov(true), multi, StatusMultiOperator, ConfidenceHigh,
			[]string{ReasonMultipleOperators, ReasonCoverageComplete}, FrequencyComplete},
		{"incomplete week, two carriers", weekCov(false), multi, StatusMultiOperator, ConfidenceMedium,
			[]string{ReasonMultipleOperators, ReasonCoverageIncomplete, ReasonOperatorCountBound}, FrequencyLowerBound},
		{"no coverage, two carriers", nil, multi, StatusMultiOperator, ConfidenceMedium,
			[]string{ReasonMultipleOperators, ReasonCoverageUnknown, ReasonOperatorCountBound}, FrequencyUnavailable},
	}
	for _, c := range cases {
		cs := c.cov
		if cs == nil && len(c.flights) == 0 {
			cs = weekCov(true)
		}
		var r Report
		if len(c.flights) == 0 {
			r = analyze(cs)
		} else {
			r = analyze(cs, c.flights...)
		}
		rt := route(t, r, "ZZA", "ZZB")
		if rt.Status != c.status || rt.Confidence != c.confidence || !reflect.DeepEqual(rt.Reasons, c.reasons) || rt.FrequencyBasis != c.basis {
			t.Errorf("%s: got %s/%s %v basis=%s, want %s/%s %v basis=%s", c.name,
				rt.Status, rt.Confidence, rt.Reasons, rt.FrequencyBasis, c.status, c.confidence, c.reasons, c.basis)
		}
	}
}

// With incomplete coverage "0 flights" only means none observed: the route
// stays undetermined, never "no service" or "exclusive", and no metric that
// would pass as a measurement of the whole window is produced except the
// clearly labelled lower bound.
func TestIncompleteCoverageNeverClaimsExclusivity(t *testing.T) {
	for _, withCoverage := range []bool{true, false} {
		var cs []CoverageRecord
		if withCoverage {
			cs = weekCov(false)
		}
		r := analyze(cs,
			fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00"),
			fl("ZZA", "ZZB", "Z1", "101", "2026-03-03T08:00:00+08:00"),
			fl("ZZA", "ZZB", "Z1", "101", "2026-03-04T08:00:00+08:00"),
		)
		rt := route(t, r, "ZZA", "ZZB")
		if rt.Status == StatusConfirmedExclusive {
			t.Errorf("coverage=%v: status = %s", withCoverage, rt.Status)
		}
		if withCoverage && rt.FrequencyBasis != FrequencyLowerBound {
			t.Errorf("incomplete coverage: basis = %s", rt.FrequencyBasis)
		}
		if !withCoverage {
			isNull(t, "daily_frequency", rt.DailyFrequency)
			isNull(t, "weekly_frequency", rt.WeeklyFrequency)
		}
	}
}

func TestMetricsAreNullWhenNotComputable(t *testing.T) {
	r := analyze(weekCov(true))
	rt := route(t, r, "ZZA", "ZZB")
	isNull(t, "market_hhi", rt.MarketHHI)
	isNull(t, "max_flight_gap_hours", rt.MaxFlightGapHours)
	isNull(t, "avg_flight_gap_hours", rt.AvgFlightGapHours)
	f64(t, "daily_frequency", rt.DailyFrequency, 0)

	r = analyze(weekCov(true), fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00"))
	rt = route(t, r, "ZZA", "ZZB")
	f64(t, "market_hhi", rt.MarketHHI, 1)
	isNull(t, "max_flight_gap_hours", rt.MaxFlightGapHours)

	out, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"max_flight_gap_hours": null`) {
		t.Errorf("a missing gap is not an explicit null:\n%s", out)
	}
}

func TestParseInputErrors(t *testing.T) {
	validCov := `{"origin":"ZZA","dest":"ZZB","start_date":"2026-03-02","end_date":"2026-03-08","complete":true}`
	cases := map[string]string{
		"not json":            `nope`,
		"empty":               ``,
		"wrong version":       `{"schema_version":2}`,
		"missing version":     `{}`,
		"unknown field":       `{"schema_version":1,"flight":[]}`,
		"unknown nested":      `{"schema_version":1,"flights":[{"origin":"ZZA","extra":1}]}`,
		"trailing data":       `{"schema_version":1} {}`,
		"wrong type":          `{"schema_version":1,"flights":[{"operating_flight_no":101}]}`,
		"bad coverage code":   `{"schema_version":1,"coverage":[{"origin":"ZZ","dest":"ZZB","start_date":"2026-03-02","end_date":"2026-03-08"}]}`,
		"same coverage ends":  `{"schema_version":1,"coverage":[{"origin":"ZZA","dest":"zza","start_date":"2026-03-02","end_date":"2026-03-08"}]}`,
		"bad start":           `{"schema_version":1,"coverage":[{"origin":"ZZA","dest":"ZZB","start_date":"2026-3-2","end_date":"2026-03-08"}]}`,
		"bad end":             `{"schema_version":1,"coverage":[{"origin":"ZZA","dest":"ZZB","start_date":"2026-03-02","end_date":"2026-02-30"}]}`,
		"end before start":    `{"schema_version":1,"coverage":[{"origin":"ZZA","dest":"ZZB","start_date":"2026-03-08","end_date":"2026-03-02"}]}`,
		"duplicate coverage":  `{"schema_version":1,"coverage":[` + validCov + `,` + validCov + `]}`,
		"bad carrier code":    `{"schema_version":1,"carriers":[{"carrier":"ZZZ"}]}`,
		"bad model":           `{"schema_version":1,"carriers":[{"carrier":"Z1","operating_model":"budget"}]}`,
		"duplicate carrier":   `{"schema_version":1,"carriers":[{"carrier":"Z1"},{"carrier":"z1"}]}`,
		"group spelled twice": `{"schema_version":1,"carriers":[{"carrier":"Z1","group":"Group A"},{"carrier":"Z2","group":"group  a"}]}`,
		"unknown in carrier":  `{"schema_version":1,"carriers":[{"carrier":"Z1","alliance":"x"}]}`,
		"duplicate, case mix": `{"schema_version":1,"coverage":[` + validCov + `,{"origin":"zza","dest":"zzb","start_date":"2026-03-02","end_date":"2026-03-08"}]}`,
	}
	for name, doc := range cases {
		if _, err := ParseInput([]byte(doc)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := ParseInput([]byte(`{"schema_version":1}`)); err != nil {
		t.Errorf("minimal input: %v", err)
	}
	// Bad rows are not parse errors: they become rejected records.
	in, err := ParseInput([]byte(`{"schema_version":1,"flights":[{"origin":"x"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if r := Analyze(in); r.Summary.RejectedRecords != 1 {
		t.Errorf("summary = %+v", r.Summary)
	}
}

func TestEmptyInputGivesEmptyReport(t *testing.T) {
	in, err := ParseInput([]byte(`{"schema_version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	r := Analyze(in)
	out, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"routes": []`) || !strings.Contains(string(out), `"rejected": []`) {
		t.Errorf("empty lists must be [] not null:\n%s", out)
	}
	if !strings.HasPrefix(r.Text(), "Route resilience PoC report") {
		t.Errorf("text = %q", r.Text())
	}
}

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func sampleReport(t *testing.T) Report {
	t.Helper()
	in, err := ParseInput(readTestdata(t, "sample.input.json"))
	if err != nil {
		t.Fatal(err)
	}
	return Analyze(in)
}

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := readTestdata(t, name)
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the report (run go test ./internal/flight/poc -update after reviewing the change):\n%s", name, got)
	}
}

func TestGoldenReports(t *testing.T) {
	r := sampleReport(t)
	j, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "sample.report.json", j)
	checkGolden(t, "sample.report.txt", []byte(r.Text()))
}

func TestReportIsDeterministic(t *testing.T) {
	base := readTestdata(t, "sample.input.json")
	in, err := ParseInput(base)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := Analyze(in).JSON()
	for i := 0; i < 5; i++ {
		got, _ := Analyze(in).JSON()
		if !bytes.Equal(got, want) {
			t.Fatal("repeated runs differ")
		}
	}

	// Row and coverage order do not matter either, except for the 1-based
	// record numbers of rejected rows.
	rev := in
	rev.Flights = append([]FlightRecord(nil), in.Flights...)
	for i, j := 0, len(rev.Flights)-1; i < j; i, j = i+1, j-1 {
		rev.Flights[i], rev.Flights[j] = rev.Flights[j], rev.Flights[i]
	}
	rev.Coverage = append([]CoverageRecord(nil), in.Coverage...)
	for i, j := 0, len(rev.Coverage)-1; i < j; i, j = i+1, j-1 {
		rev.Coverage[i], rev.Coverage[j] = rev.Coverage[j], rev.Coverage[i]
	}
	rev.Carriers = append([]CarrierRecord(nil), in.Carriers...)
	for i, j := 0, len(rev.Carriers)-1; i < j; i, j = i+1, j-1 {
		rev.Carriers[i], rev.Carriers[j] = rev.Carriers[j], rev.Carriers[i]
	}
	if got, want := routesJSON(t, Analyze(rev)), routesJSON(t, Analyze(in)); got != want {
		t.Errorf("routes depend on input order:\n%s\n%s", got, want)
	}

	// No timestamp of generation anywhere.
	for _, bad := range []string{"generated", "created", "timestamp"} {
		if strings.Contains(strings.ToLower(string(want)), bad) {
			t.Errorf("report mentions %q", bad)
		}
	}
}

func routesJSON(t *testing.T, r Report) string {
	t.Helper()
	b, err := json.Marshal(r.Routes)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The sample documents each status, and its expectations are spelled out here so
// that a change of the golden file cannot silently change a verdict.
func TestSampleStatuses(t *testing.T) {
	r := sampleReport(t)
	want := map[string]string{
		"ZZA->ZZB": StatusMultiOperator,
		"ZZA->ZZC": StatusSingleObserved,
		"ZZA->ZZF": StatusUndetermined,
		"ZZB->ZZA": StatusConfirmedExclusive,
		"ZZB->ZZE": StatusSingleObserved,
		"ZZC->ZZA": StatusUndetermined,
		"ZZD->ZZA": StatusMultiOperator,
		"ZZE->ZZB": StatusUndetermined,
		"ZZF->ZZA": StatusMultiOperator,
	}
	wantGroup := map[string]string{
		"ZZA->ZZB": StatusConfirmedExclusive, // Z1 and Z2 are one group
		"ZZA->ZZC": StatusSingleObserved,
		"ZZA->ZZF": StatusUndetermined,
		"ZZB->ZZA": StatusConfirmedExclusive,
		"ZZB->ZZE": StatusSingleObserved,
		"ZZC->ZZA": StatusUndetermined,
		"ZZD->ZZA": StatusUndetermined, // the group of Z6 is unknown
		"ZZE->ZZB": StatusUndetermined,
		"ZZF->ZZA": StatusMultiGroup,
	}
	if len(r.Routes) != len(want) {
		t.Fatalf("routes = %d, want %d", len(r.Routes), len(want))
	}
	for i, rt := range r.Routes {
		if got := want[rt.Origin+"->"+rt.Dest]; got != rt.Status {
			t.Errorf("%s->%s = %s, want %s", rt.Origin, rt.Dest, rt.Status, got)
		}
		if want := wantGroup[rt.Origin+"->"+rt.Dest]; want != rt.GroupStatus {
			t.Errorf("%s->%s group = %s, want %s", rt.Origin, rt.Dest, rt.GroupStatus, want)
		}
		if i > 0 {
			p := r.Routes[i-1]
			if p.Origin+","+p.Dest >= rt.Origin+","+rt.Dest {
				t.Errorf("routes not sorted by origin,dest: %s,%s before %s,%s", p.Origin, p.Dest, rt.Origin, rt.Dest)
			}
		}
	}
	if len(r.Rejected) != 2 || r.Rejected[0].Record != 15 || r.Rejected[1].Record != 20 {
		t.Errorf("rejected = %+v", r.Rejected)
	}
}
