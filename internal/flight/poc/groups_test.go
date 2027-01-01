package poc

import (
	"reflect"
	"strings"
	"testing"
)

func carrier(code, group, model string) CarrierRecord {
	return CarrierRecord{Carrier: code, Group: group, OperatingModel: model}
}

func analyzeWith(carriers []CarrierRecord, cs []CoverageRecord, fs ...FlightRecord) Report {
	return Analyze(Input{SchemaVersion: SchemaVersion, Coverage: cs, Flights: fs, Carriers: carriers})
}

// The hand-computed example again, now with what is known about the carriers:
// Z1 (full service) flies 3 of the 4 flights and Z2 (low cost) 1, and both belong
// to one group. So the route has two operators but one group, and 1/4 of its
// flights are low cost.
func TestHandComputedGroupAndLCCShare(t *testing.T) {
	rt := route(t, sampleReport(t), "ZZA", "ZZB")
	if rt.FlightCount != 4 || rt.OperatorCount != 2 || rt.ScheduleCount != 2 {
		t.Fatalf("flights=%d operators=%d schedules=%d, want 4, 2, 2", rt.FlightCount, rt.OperatorCount, rt.ScheduleCount)
	}
	if rt.Status != StatusMultiOperator || rt.GroupStatus != StatusConfirmedExclusive || rt.GroupConfidence != ConfidenceHigh {
		t.Errorf("status = %s, group = %s/%s", rt.Status, rt.GroupStatus, rt.GroupConfidence)
	}
	if rt.GroupCount == nil || *rt.GroupCount != 1 {
		t.Errorf("group_count = %v, want 1", rt.GroupCount)
	}
	want := []GroupShare{{Group: "Synthetic Group A", Carriers: []string{"Z1", "Z2"}, Flights: 4, Share: 1}}
	if !reflect.DeepEqual(rt.Groups, want) {
		t.Errorf("groups = %+v, want %+v", rt.Groups, want)
	}
	f64(t, "lcc_share", rt.LCCShare, 0.25)
	if rt.LCCFlights != 1 || rt.OperatingModelUnknownFlights != 0 {
		t.Errorf("lcc=%d unknown=%d, want 1 and 0", rt.LCCFlights, rt.OperatingModelUnknownFlights)
	}
	wantSchedules := []ScheduleReport{
		{"Z1", "Z1101", 3, []string{"2026-03-02", "2026-03-03", "2026-03-06"}, []string{"08:00"}},
		{"Z2", "Z2201", 1, []string{"2026-03-05"}, []string{"08:00"}},
	}
	if !reflect.DeepEqual(rt.Schedules, wantSchedules) {
		t.Errorf("schedules = %+v, want %+v", rt.Schedules, wantSchedules)
	}
}

func TestGroupStatus(t *testing.T) {
	a := fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00")
	a2 := fl("ZZA", "ZZB", "Z1", "101", "2026-03-03T08:00:00+08:00")
	b := fl("ZZA", "ZZB", "Z2", "201", "2026-03-04T08:00:00+08:00")
	c := fl("ZZA", "ZZB", "Z3", "301", "2026-03-05T08:00:00+08:00")
	bad := fl("ZZA", "ZZB", "Z4", "401A", "2026-03-06T08:00:00+08:00")
	same := []CarrierRecord{carrier("Z1", "A", ""), carrier("Z2", "A", "")}
	differ := []CarrierRecord{carrier("Z1", "A", ""), carrier("Z2", "B", "")}
	short := []CoverageRecord{cov("ZZA", "ZZB", "2026-03-02", "2026-03-04", true)}
	count := func(n int) *int { return &n }

	cases := []struct {
		name       string
		carriers   []CarrierRecord
		cov        []CoverageRecord
		flights    []FlightRecord
		status     string
		confidence string
		count      *int
		reasons    []string
		unknown    []string
	}{
		{"no flights", nil, weekCov(true), nil, StatusUndetermined, ConfidenceNone, count(0),
			[]string{ReasonNoFlights, ReasonCoverageComplete}, []string{}},
		// One carrier is one group, whether or not its name is known.
		{"one carrier, group unknown", nil, weekCov(true), []FlightRecord{a, a2}, StatusConfirmedExclusive, ConfidenceHigh, count(1),
			[]string{ReasonSingleOperatorFound, ReasonCoverageComplete}, []string{"Z1"}},
		{"one carrier, incomplete", same, weekCov(false), []FlightRecord{a, a2}, StatusSingleObserved, ConfidenceLow, count(1),
			[]string{ReasonSingleOperatorFound, ReasonCoverageIncomplete}, []string{}},
		{"one group, complete", same, weekCov(true), []FlightRecord{a, b}, StatusConfirmedExclusive, ConfidenceHigh, count(1),
			[]string{ReasonSingleGroupFound, ReasonCoverageComplete}, []string{}},
		{"one group, incomplete", same, weekCov(false), []FlightRecord{a, b}, StatusSingleObserved, ConfidenceLow, count(1),
			[]string{ReasonSingleGroupFound, ReasonCoverageIncomplete}, []string{}},
		{"one group, coverage unknown", same, nil, []FlightRecord{a, b}, StatusSingleObserved, ConfidenceLow, count(1),
			[]string{ReasonSingleGroupFound, ReasonCoverageUnknown}, []string{}},
		{"one group, short window", same, short, []FlightRecord{a, b}, StatusSingleObserved, ConfidenceLow, count(1),
			[]string{ReasonSingleGroupFound, ReasonCoverageComplete, ReasonWindowTooShort}, []string{}},
		{"one group, rejected row", same, weekCov(true), []FlightRecord{a, b, bad}, StatusSingleObserved, ConfidenceLow, count(1),
			[]string{ReasonSingleGroupFound, ReasonCoverageComplete, ReasonRejectedRecords}, []string{}},
		{"two groups, complete", differ, weekCov(true), []FlightRecord{a, b}, StatusMultiGroup, ConfidenceHigh, count(2),
			[]string{ReasonMultipleGroups, ReasonCoverageComplete}, []string{}},
		{"two groups, incomplete", differ, weekCov(false), []FlightRecord{a, b}, StatusMultiGroup, ConfidenceMedium, count(2),
			[]string{ReasonMultipleGroups, ReasonCoverageIncomplete, ReasonGroupCountBound}, []string{}},
		// Two known groups are a fact; how many there are is not.
		{"two groups and an unknown", differ, weekCov(true), []FlightRecord{a, b, c}, StatusMultiGroup, ConfidenceMedium, nil,
			[]string{ReasonMultipleGroups, ReasonCoverageComplete, ReasonGroupUnknown}, []string{"Z3"}},
		// The unknown group may or may not be A: neither answer may be given.
		{"one group and an unknown", same, weekCov(true), []FlightRecord{a, b, c}, StatusUndetermined, ConfidenceNone, nil,
			[]string{ReasonGroupUnknown, ReasonCoverageComplete}, []string{"Z3"}},
		{"all unknown", nil, weekCov(true), []FlightRecord{a, b}, StatusUndetermined, ConfidenceNone, nil,
			[]string{ReasonGroupUnknown, ReasonCoverageComplete}, []string{"Z1", "Z2"}},
	}
	for _, tc := range cases {
		cs := tc.cov
		rt := route(t, analyzeWith(tc.carriers, cs, tc.flights...), "ZZA", "ZZB")
		if rt.GroupStatus != tc.status || rt.GroupConfidence != tc.confidence ||
			!reflect.DeepEqual(rt.GroupReasons, tc.reasons) || !reflect.DeepEqual(rt.GroupUnknownCarriers, tc.unknown) {
			t.Errorf("%s: got %s/%s %v unknown=%v, want %s/%s %v unknown=%v", tc.name,
				rt.GroupStatus, rt.GroupConfidence, rt.GroupReasons, rt.GroupUnknownCarriers,
				tc.status, tc.confidence, tc.reasons, tc.unknown)
		}
		if !reflect.DeepEqual(rt.GroupCount, tc.count) {
			t.Errorf("%s: group_count = %v, want %v", tc.name, rt.GroupCount, tc.count)
		}
	}
}

func TestLCCShareIsNullWhileAnyModelIsUnknown(t *testing.T) {
	a := fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00")
	b := fl("ZZA", "ZZB", "Z2", "201", "2026-03-03T08:00:00+08:00")
	get := func(models ...string) RouteReport {
		t.Helper()
		var cs []CarrierRecord
		for i, m := range models {
			cs = append(cs, carrier([]string{"Z1", "Z2"}[i], "", m))
		}
		return route(t, analyzeWith(cs, weekCov(true), a, b), "ZZA", "ZZB")
	}
	f64(t, "all LCC", get("lcc", "LCC").LCCShare, 1)
	// A known share of zero is a measurement, unlike null.
	f64(t, "no LCC", get("FSC", "Other").LCCShare, 0)
	// Hybrid is a category of its own, not half an LCC.
	f64(t, "hybrid", get("LCC", "Hybrid").LCCShare, 0.5)
	for _, rt := range []RouteReport{get("LCC"), get("LCC", "Unknown"), get("LCC", "")} {
		isNull(t, "lcc_share", rt.LCCShare)
		if rt.LCCFlights != 1 || rt.OperatingModelUnknownFlights != 1 {
			t.Errorf("lcc=%d unknown=%d, want 1 and 1", rt.LCCFlights, rt.OperatingModelUnknownFlights)
		}
	}
	isNull(t, "no flights", route(t, analyzeWith(nil, weekCov(true)), "ZZA", "ZZB").LCCShare)
}

// A flight number is one schedule however often it flies, and one instance per
// origin-local date.
func TestSchedulesAndInstances(t *testing.T) {
	rt := route(t, analyze(weekCov(true),
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-03T09:30:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "103", "2026-03-02T20:00:00+08:00"),
	), "ZZA", "ZZB")
	if rt.ScheduleCount != 2 || rt.FlightCount != 3 || rt.DepartureConflicts != 0 {
		t.Fatalf("schedules=%d flights=%d conflicts=%d, want 2, 3, 0", rt.ScheduleCount, rt.FlightCount, rt.DepartureConflicts)
	}
	want := ScheduleReport{"Z1", "Z1101", 2, []string{"2026-03-02", "2026-03-03"}, []string{"08:00", "09:30"}}
	if !reflect.DeepEqual(rt.Schedules[0], want) {
		t.Errorf("schedule = %+v, want %+v", rt.Schedules[0], want)
	}
}

// Two departure times of one flight number on one local date are two versions of
// one flight: counting both would invent a flight and a short gap.
func TestConflictingDeparturesAreOneInstance(t *testing.T) {
	rows := []FlightRecord{
		{Origin: "ZZA", Dest: "ZZB", OperatingCarrier: "Z1", OperatingFlightNo: "101", MarketingCarrier: "Z2", MarketingFlightNo: "9101", Departure: "2026-03-02T08:20:00+08:00"},
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-02T08:00:00+08:00"),
		fl("ZZA", "ZZB", "Z1", "101", "2026-03-03T08:00:00+08:00"),
	}
	for _, order := range [][]int{{0, 1, 2}, {2, 1, 0}} {
		var in []FlightRecord
		for _, i := range order {
			in = append(in, rows[i])
		}
		r := analyze(weekCov(true), in...)
		rt := route(t, r, "ZZA", "ZZB")
		if rt.FlightCount != 2 || rt.DepartureConflicts != 1 || rt.MergedDuplicateRows != 1 {
			t.Fatalf("%v: flights=%d conflicts=%d merged=%d, want 2, 1, 1", order, rt.FlightCount, rt.DepartureConflicts, rt.MergedDuplicateRows)
		}
		f64(t, "max gap", rt.MaxFlightGapHours, 24)
		want := FlightReport{"Z1", "Z1101", "2026-03-02", "2026-03-02T08:00:00+08:00",
			[]string{"2026-03-02T08:20:00+08:00"}, []string{"Z1101", "Z29101"}}
		if !reflect.DeepEqual(rt.Flights[0], want) {
			t.Errorf("%v: flight = %+v, want %+v", order, rt.Flights[0], want)
		}
		if !strings.Contains(r.Text(), "conflicting=2026-03-02T08:20:00+08:00") {
			t.Errorf("%v: the text report hides the conflict:\n%s", order, r.Text())
		}
	}
	// The same holds for flights outside the window.
	rt := route(t, analyze([]CoverageRecord{cov("ZZA", "ZZB", "2026-03-03", "2026-03-09", true)}, rows...), "ZZA", "ZZB")
	if rt.FlightCount != 1 || rt.OutsideCoverageFlights != 1 {
		t.Errorf("flights=%d outside=%d, want 1 and 1", rt.FlightCount, rt.OutsideCoverageFlights)
	}
}

// Missing data never reads as a suspended service, whatever the coverage says.
func TestNoFlightsIsNeverASuspension(t *testing.T) {
	for _, complete := range []bool{true, false} {
		r := analyze(weekCov(complete))
		rt := route(t, r, "ZZA", "ZZB")
		if rt.Status != StatusUndetermined || rt.GroupStatus != StatusUndetermined {
			t.Errorf("complete=%v: %s, group %s, want undetermined", complete, rt.Status, rt.GroupStatus)
		}
		if !contains(rt.Reasons, ReasonNoFlights) {
			t.Errorf("complete=%v: reasons = %v", complete, rt.Reasons)
		}
	}
}

func TestParseInputNormalizesCarriers(t *testing.T) {
	in, err := ParseInput([]byte(`{"schema_version":1,"carriers":[
	  {"carrier":" z1 ","group":"  Group   A ","operating_model":"lcc"},
	  {"carrier":"Z2","group":null},
	  {"carrier":"Z3","group":" "}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []CarrierRecord{{"Z1", "Group A", ModelLCC}, {"Z2", "", ModelUnknown}, {"Z3", "", ModelUnknown}}
	if !reflect.DeepEqual(in.Carriers, want) {
		t.Errorf("carriers = %+v, want %+v", in.Carriers, want)
	}
}
