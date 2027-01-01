package poc

import (
	"math"
	"sort"
	"strings"
	"time"
)

// Route statuses.
const (
	// StatusConfirmedExclusive: the source claims complete coverage of a window
	// of at least MinConfirmWindowDays, and exactly one operating carrier flew
	// the route in it.
	StatusConfirmedExclusive = "confirmed_exclusive"
	// StatusSingleObserved: only one operating carrier was observed, but that
	// does not prove it is the only one (incomplete, unknown or short coverage).
	StatusSingleObserved = "single_observed"
	// StatusMultiOperator: two or more operating carriers were observed. This
	// is a fact even when coverage is incomplete; the count is then a lower bound.
	StatusMultiOperator = "multi_operator"
	// StatusMultiGroup: two or more airline groups were observed. Only
	// group_status uses it; the other three statuses mean for groups what they
	// mean for carriers.
	StatusMultiGroup = "multi_group"
	// StatusUndetermined: too little data to say anything about exclusivity.
	StatusUndetermined = "undetermined"
)

// Reason codes explaining a status.
const (
	ReasonMultipleOperators   = "multiple_operators_observed"
	ReasonCoverageComplete    = "coverage_complete"
	ReasonCoverageIncomplete  = "coverage_incomplete"
	ReasonCoverageUnknown     = "coverage_unknown"
	ReasonWindowTooShort      = "window_too_short"
	ReasonNoFlights           = "no_flights_observed"
	ReasonInsufficientSample  = "insufficient_sample"
	ReasonRejectedRecords     = "rejected_records_present"
	ReasonOperatorCountBound  = "operator_count_is_lower_bound"
	ReasonSingleOperatorFound = "single_operator_observed"
	ReasonMultipleGroups      = "multiple_groups_observed"
	ReasonSingleGroupFound    = "single_group_observed"
	ReasonGroupUnknown        = "group_unknown"
	ReasonGroupCountBound     = "group_count_is_lower_bound"
)

// Confidence levels. There is deliberately no numeric risk score.
const (
	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceLow    = "low"
	ConfidenceNone   = "none"
)

// Frequency bases.
const (
	// FrequencyComplete: the window is fully covered, the frequency is the real one.
	FrequencyComplete = "complete_window"
	// FrequencyLowerBound: coverage is incomplete, flights may be missing.
	FrequencyLowerBound = "observed_lower_bound"
	// FrequencyUnavailable: no covered window, no frequency.
	FrequencyUnavailable = "unavailable"
)

// MinConfirmWindowDays is the shortest fully covered window that can confirm an
// exclusive route: a week, so that a weekly schedule is seen at least once.
const MinConfirmWindowDays = 7

// MinObservedFlights is the fewest distinct flights from which a single observed
// operator is reported as such; one flight alone says nothing about a route.
const MinObservedFlights = 2

// flightKey identifies rows of one departure. Rows that share it are one flight
// whatever their marketing number; mergeInstances then folds departures of one
// flight number on one local date into one instance.
type flightKey struct {
	origin, dest, carrier, number string
	instant                       string // UTC, nanosecond precision
}

type flightAcc struct {
	carrier, number string
	departure       time.Time
	rendered        string
	marketing       map[string]bool
	rows            int
	conflicts       []string // other departures given for the same instance
}

// localDate is the literal origin-local date of the rendered departure, and
// localTime its wall clock.
func (f *flightAcc) localDate() string { return f.rendered[:len(dateLayout)] }
func (f *flightAcc) localTime() string { return f.rendered[len(dateLayout)+1:][:len("15:04")] }

// instanceKey is a flight instance within its route: an operating flight number
// on an origin-local date.
type instanceKey struct{ number, date string }

type routeAcc struct {
	cov      *CoverageRecord
	days     int
	flights  map[flightKey]*flightAcc
	rejected int
	outside  map[flightKey]instanceKey
}

// Analyze computes the report. It never fails: rows that cannot be analysed are
// listed as rejected records, and routes without enough data are reported as
// undetermined.
func Analyze(in Input) Report {
	routes := map[routeKey]*routeAcc{}
	get := func(k routeKey) *routeAcc {
		r := routes[k]
		if r == nil {
			r = &routeAcc{flights: map[flightKey]*flightAcc{}, outside: map[flightKey]instanceKey{}}
			routes[k] = r
		}
		return r
	}
	for i := range in.Coverage {
		c := in.Coverage[i]
		// Normalised and validated by ParseInput; tolerate hand-built inputs too.
		c.Origin, c.Dest = strings.ToUpper(c.Origin), strings.ToUpper(c.Dest)
		r := get(routeKey{c.Origin, c.Dest})
		start, e1 := time.Parse(dateLayout, c.StartDate)
		end, e2 := time.Parse(dateLayout, c.EndDate)
		if e1 != nil || e2 != nil || end.Before(start) {
			continue // unusable coverage counts as no coverage
		}
		r.cov = &c
		r.days = int(end.Sub(start)/(24*time.Hour)) + 1
	}

	var rejected []Rejection
	accepted := 0
	for i, raw := range in.Flights {
		nf, key, rej := normalizeRecord(raw)
		if rej != nil {
			rejected = append(rejected, Rejection{Record: i + 1, Code: rej.code, Message: rej.message})
			if key != nil {
				get(*key).rejected++
				rejected[len(rejected)-1].Origin, rejected[len(rejected)-1].Dest = key.origin, key.dest
			}
			continue
		}
		accepted++
		r := get(routeKey{nf.origin, nf.dest})
		fk := flightKey{nf.origin, nf.dest, nf.carrier, nf.number, nf.departure.UTC().Format(time.RFC3339Nano)}
		if r.cov != nil {
			local := nf.departure.Format(dateLayout) // literal origin-local date
			if local < r.cov.StartDate || local > r.cov.EndDate {
				if prev, ok := r.outside[fk]; !ok || local < prev.date {
					r.outside[fk] = instanceKey{nf.number, local}
				}
				continue
			}
		}
		f := r.flights[fk]
		if f == nil {
			f = &flightAcc{carrier: nf.carrier, number: nf.number, departure: nf.departure, marketing: map[string]bool{}}
			r.flights[fk] = f
		}
		f.rows++
		f.marketing[nf.marketing] = true
		// Rows of one flight may spell the instant with different offsets; keep the
		// smallest rendering so the output does not depend on row order.
		if s := nf.departure.Format(time.RFC3339Nano); f.rendered == "" || s < f.rendered {
			f.rendered = s
		}
	}

	keys := make([]routeKey, 0, len(routes))
	for k := range routes {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].origin != keys[j].origin {
			return keys[i].origin < keys[j].origin
		}
		return keys[i].dest < keys[j].dest
	})
	rep := Report{
		SchemaVersion: SchemaVersion,
		Summary: Summary{
			InputRecords:    len(in.Flights),
			AcceptedRecords: accepted,
			RejectedRecords: len(rejected),
			Routes:          len(keys),
		},
		Routes:   make([]RouteReport, 0, len(keys)),
		Rejected: rejected,
	}
	if rep.Rejected == nil {
		rep.Rejected = []Rejection{}
	}
	profiles := carrierProfiles(in.Carriers)
	for _, k := range keys {
		rep.Routes = append(rep.Routes, analyzeRoute(k, routes[k], profiles))
	}
	return rep
}

// mergeInstances returns the flight instances in departure order. A flight number
// flies a route once per local date, so a second departure on that date is a
// conflict between rows, not another flight: the earliest is kept and the others
// are listed.
func mergeInstances(flights map[flightKey]*flightAcc) []*flightAcc {
	sorted := make([]*flightAcc, 0, len(flights))
	for _, f := range flights {
		sorted = append(sorted, f)
	}
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if !a.departure.Equal(b.departure) {
			return a.departure.Before(b.departure)
		}
		return a.number < b.number
	})
	byKey := map[instanceKey]*flightAcc{}
	out := sorted[:0]
	for _, f := range sorted {
		k := instanceKey{f.number, f.localDate()}
		kept := byKey[k]
		if kept == nil {
			byKey[k] = f
			out = append(out, f)
			continue
		}
		kept.rows += f.rows
		kept.conflicts = append(kept.conflicts, f.rendered)
		for m := range f.marketing {
			kept.marketing[m] = true
		}
	}
	return out
}

func analyzeRoute(k routeKey, r *routeAcc, profiles map[string]carrierProfile) RouteReport {
	rr := RouteReport{
		Origin:               k.origin,
		Dest:                 k.dest,
		RejectedRecords:      r.rejected,
		Operators:            []OperatorShare{},
		Groups:               []GroupShare{},
		GroupUnknownCarriers: []string{},
		Schedules:            []ScheduleReport{},
		Flights:              []FlightReport{},
		Reasons:              []string{},
	}
	complete := false
	if r.cov != nil {
		complete = r.cov.Complete
		rr.Coverage = &CoverageReport{StartDate: r.cov.StartDate, EndDate: r.cov.EndDate, Days: r.days, Complete: r.cov.Complete}
	}

	outside := map[instanceKey]bool{}
	for fk, ik := range r.outside {
		if r.flights[fk] == nil {
			outside[ik] = true
		}
	}
	rr.OutsideCoverageFlights = len(outside)

	flights := mergeInstances(r.flights)
	rows := 0
	for _, f := range flights {
		rows += f.rows
		if len(f.conflicts) > 0 {
			rr.DepartureConflicts++
		}
	}
	n := len(flights)
	rr.FlightCount = n
	rr.MergedDuplicateRows = rows - n

	perCarrier := map[string]int{}
	for _, f := range flights {
		perCarrier[f.carrier]++
		m := make([]string, 0, len(f.marketing))
		for s := range f.marketing {
			m = append(m, s)
		}
		sort.Strings(m)
		rr.Flights = append(rr.Flights, FlightReport{
			OperatingCarrier:      f.carrier,
			OperatingFlightNo:     f.number,
			LocalDate:             f.localDate(),
			Departure:             f.rendered,
			ConflictingDepartures: append([]string{}, f.conflicts...),
			MarketingFlightNo:     m,
		})
	}
	rr.Schedules = schedulesOf(flights)
	rr.ScheduleCount = len(rr.Schedules)
	carriers := make([]string, 0, len(perCarrier))
	for c := range perCarrier {
		carriers = append(carriers, c)
	}
	sort.Strings(carriers)
	rr.OperatorCount = len(carriers)
	hhi := 0.0
	for _, c := range carriers {
		share := float64(perCarrier[c]) / float64(n)
		hhi += share * share
		p := profileOf(profiles, c)
		o := OperatorShare{Carrier: c, Flights: perCarrier[c], Share: round4(share), OperatingModel: p.model}
		if p.group != "" {
			o.Group = &p.group
		}
		rr.Operators = append(rr.Operators, o)
	}
	if n > 0 {
		v := round4(hhi)
		rr.MarketHHI = &v
	}

	// Gaps between consecutive observed departures, in absolute time. They are
	// observed gaps only: with incomplete coverage the largest one is not an
	// upper bound for the whole window.
	if n >= 2 {
		var sum, max time.Duration
		for i := 1; i < n; i++ {
			g := flights[i].departure.Sub(flights[i-1].departure)
			sum += g
			if g > max {
				max = g
			}
		}
		mx := round4(max.Hours())
		av := round4(sum.Hours() / float64(n-1))
		rr.MaxFlightGapHours, rr.AvgFlightGapHours = &mx, &av
	}

	rr.FrequencyBasis = FrequencyUnavailable
	if r.cov != nil {
		d := round4(float64(n) / float64(r.days))
		w := round4(float64(n) / float64(r.days) * 7)
		rr.DailyFrequency, rr.WeeklyFrequency = &d, &w
		rr.FrequencyBasis = FrequencyLowerBound
		if complete {
			rr.FrequencyBasis = FrequencyComplete
		}
	}

	coverageReason := ReasonCoverageUnknown
	switch {
	case r.cov == nil:
	case complete:
		coverageReason = ReasonCoverageComplete
	default:
		coverageReason = ReasonCoverageIncomplete
	}
	confirmable := complete && r.days >= MinConfirmWindowDays && r.rejected == 0

	switch {
	case rr.OperatorCount >= 2:
		rr.Status = StatusMultiOperator
		rr.Confidence = ConfidenceHigh
		rr.Reasons = append(rr.Reasons, ReasonMultipleOperators, coverageReason)
		if !complete {
			rr.Confidence = ConfidenceMedium
			rr.Reasons = append(rr.Reasons, ReasonOperatorCountBound)
		}
	case rr.OperatorCount == 1 && confirmable:
		rr.Status = StatusConfirmedExclusive
		rr.Confidence = ConfidenceHigh
		rr.Reasons = append(rr.Reasons, ReasonSingleOperatorFound, coverageReason)
	case rr.OperatorCount == 1 && n >= MinObservedFlights:
		rr.Status = StatusSingleObserved
		rr.Confidence = ConfidenceLow
		rr.Reasons = append(rr.Reasons, ReasonSingleOperatorFound, coverageReason)
		rr.Reasons = append(rr.Reasons, notConfirmedReasons(r, complete)...)
	default:
		rr.Status = StatusUndetermined
		rr.Confidence = ConfidenceNone
		if n == 0 {
			rr.Reasons = append(rr.Reasons, ReasonNoFlights)
		} else {
			rr.Reasons = append(rr.Reasons, ReasonInsufficientSample)
		}
		rr.Reasons = append(rr.Reasons, coverageReason)
		rr.Reasons = append(rr.Reasons, notConfirmedReasons(r, complete)...)
	}
	rr.Reasons = dedupeStrings(rr.Reasons)
	analyzeGroups(&rr, r, complete, confirmable, coverageReason)
	analyzeLCC(&rr)
	return rr
}

// schedulesOf groups flight instances by operating flight number, in number order.
func schedulesOf(flights []*flightAcc) []ScheduleReport {
	index := map[string]int{}
	out := []ScheduleReport{}
	for _, f := range flights {
		i, ok := index[f.number]
		if !ok {
			i = len(out)
			index[f.number] = i
			out = append(out, ScheduleReport{OperatingCarrier: f.carrier, OperatingFlightNo: f.number})
		}
		out[i].Flights++
		out[i].ObservedDates = append(out[i].ObservedDates, f.localDate())
		out[i].LocalTimes = append(out[i].LocalTimes, f.localTime())
	}
	for i := range out {
		sort.Strings(out[i].ObservedDates)
		sort.Strings(out[i].LocalTimes)
		out[i].LocalTimes = dedupeStrings(out[i].LocalTimes)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].OperatingFlightNo < out[j].OperatingFlightNo })
	return out
}

// analyzeGroups fills the group fields from the operators and the route's own
// verdict.
func analyzeGroups(rr *RouteReport, r *routeAcc, complete, confirmable bool, coverageReason string) {
	index := map[string]int{}
	for _, o := range rr.Operators {
		if o.Group == nil {
			rr.GroupUnknownCarriers = append(rr.GroupUnknownCarriers, o.Carrier)
			continue
		}
		i, ok := index[*o.Group]
		if !ok {
			i = len(rr.Groups)
			index[*o.Group] = i
			rr.Groups = append(rr.Groups, GroupShare{Group: *o.Group})
		}
		rr.Groups[i].Carriers = append(rr.Groups[i].Carriers, o.Carrier)
		rr.Groups[i].Flights += o.Flights
	}
	for i := range rr.Groups {
		rr.Groups[i].Share = round4(float64(rr.Groups[i].Flights) / float64(rr.FlightCount))
	}
	sort.Slice(rr.Groups, func(i, j int) bool { return rr.Groups[i].Group < rr.Groups[j].Group })

	// No carrier or one: the carrier verdict is the group verdict, and the name of
	// the group does not matter.
	if rr.OperatorCount <= 1 {
		n := rr.OperatorCount
		rr.GroupCount = &n
		rr.GroupStatus, rr.GroupConfidence = rr.Status, rr.Confidence
		rr.GroupReasons = append([]string{}, rr.Reasons...)
		return
	}

	known := len(rr.Groups)
	allKnown := len(rr.GroupUnknownCarriers) == 0
	if allKnown {
		rr.GroupCount = &known
	}
	switch {
	case known >= 2:
		rr.GroupStatus = StatusMultiGroup
		rr.GroupConfidence = ConfidenceHigh
		rr.GroupReasons = []string{ReasonMultipleGroups, coverageReason}
		if !allKnown {
			rr.GroupConfidence = ConfidenceMedium
			rr.GroupReasons = append(rr.GroupReasons, ReasonGroupUnknown)
		}
		if !complete {
			rr.GroupConfidence = ConfidenceMedium
			rr.GroupReasons = append(rr.GroupReasons, ReasonGroupCountBound)
		}
	case !allKnown:
		rr.GroupStatus = StatusUndetermined
		rr.GroupConfidence = ConfidenceNone
		rr.GroupReasons = []string{ReasonGroupUnknown, coverageReason}
	case confirmable:
		rr.GroupStatus = StatusConfirmedExclusive
		rr.GroupConfidence = ConfidenceHigh
		rr.GroupReasons = []string{ReasonSingleGroupFound, coverageReason}
	default:
		// Two carriers are at least two flights, so MinObservedFlights holds.
		rr.GroupStatus = StatusSingleObserved
		rr.GroupConfidence = ConfidenceLow
		rr.GroupReasons = append([]string{ReasonSingleGroupFound, coverageReason}, notConfirmedReasons(r, complete)...)
	}
}

// analyzeLCC fills the low-cost share of the observed flights.
func analyzeLCC(rr *RouteReport) {
	for _, o := range rr.Operators {
		switch o.OperatingModel {
		case ModelLCC:
			rr.LCCFlights += o.Flights
		case ModelUnknown:
			rr.OperatingModelUnknownFlights += o.Flights
		}
	}
	if rr.FlightCount > 0 && rr.OperatingModelUnknownFlights == 0 {
		v := round4(float64(rr.LCCFlights) / float64(rr.FlightCount))
		rr.LCCShare = &v
	}
}

// notConfirmedReasons lists why an exclusive route could not be confirmed,
// beyond the coverage state already named.
func notConfirmedReasons(r *routeAcc, complete bool) []string {
	var out []string
	if complete && r.days < MinConfirmWindowDays {
		out = append(out, ReasonWindowTooShort)
	}
	if r.rejected > 0 {
		out = append(out, ReasonRejectedRecords)
	}
	return out
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := in[:0]
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// round4 rounds to four decimals so that floating-point noise never reaches the
// report.
func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }
