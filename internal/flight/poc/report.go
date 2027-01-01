package poc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Report is the analysis result. Routes are sorted by origin, then dest, and the
// report carries no generation time, so equal inputs give equal bytes.
type Report struct {
	SchemaVersion int           `json:"schema_version"`
	Summary       Summary       `json:"summary"`
	Routes        []RouteReport `json:"routes"`
	Rejected      []Rejection   `json:"rejected"`
}

// Summary counts rows, not flights: a code-share row is a row of its own.
type Summary struct {
	InputRecords    int `json:"input_records"`
	AcceptedRecords int `json:"accepted_records"`
	RejectedRecords int `json:"rejected_records"`
	Routes          int `json:"routes"`
}

// Rejection records why one input row was not analysed. Origin and Dest are set
// only when both airports of the row were valid.
type Rejection struct {
	Record  int    `json:"record"` // 1-based position in the input's flights array
	Code    string `json:"code"`
	Message string `json:"message"`
	Origin  string `json:"origin,omitempty"`
	Dest    string `json:"dest,omitempty"`
}

// RouteReport is the result for one directed airport pair. Metrics that cannot
// be computed are null, never zero: zero would read as a measurement.
type RouteReport struct {
	Origin     string          `json:"origin"`
	Dest       string          `json:"dest"`
	Status     string          `json:"status"`
	Confidence string          `json:"confidence"`
	Reasons    []string        `json:"reasons"`
	Coverage   *CoverageReport `json:"coverage"`

	// ScheduleCount is the number of distinct operating flight numbers, and
	// FlightCount the number of their instances: one flight number on one
	// origin-local date. Both cover the covered window, or everything observed
	// when no window is known.
	ScheduleCount int `json:"schedule_count"`
	FlightCount   int `json:"flight_count"`
	// MergedDuplicateRows is how many extra rows (code-shares, repeats) were
	// folded into those flights.
	MergedDuplicateRows int `json:"merged_duplicate_rows"`
	// OutsideCoverageFlights were valid but departed outside the covered dates
	// and are not part of any metric.
	OutsideCoverageFlights int `json:"outside_coverage_flights"`
	// DepartureConflicts counts flights that rows gave more than one departure
	// time on the same local date. The earliest one is used.
	DepartureConflicts int `json:"departure_conflicts"`
	// RejectedRecords counts rejected rows of this route; while there are any, the
	// route cannot be confirmed exclusive.
	RejectedRecords int `json:"rejected_records"`

	OperatorCount int             `json:"operator_count"`
	Operators     []OperatorShare `json:"operators"`

	// GroupStatus is the exclusivity call for airline groups, with the same
	// confidence levels as Status. One carrier is one group even when the group is
	// not known by name; with several carriers an unknown group can hide either
	// answer.
	GroupStatus     string   `json:"group_status"`
	GroupConfidence string   `json:"group_confidence"`
	GroupReasons    []string `json:"group_reasons"`
	// GroupCount is null when several carriers were observed and the group of at
	// least one of them is unknown.
	GroupCount *int `json:"group_count"`
	// Groups lists the known groups only.
	Groups               []GroupShare `json:"groups"`
	GroupUnknownCarriers []string     `json:"group_unknown_carriers"`

	// LCCShare is the share of the observed flights whose operating carrier is an
	// LCC (Hybrid is not). It is null while any flight's operating model is
	// unknown.
	LCCShare                     *float64 `json:"lcc_share"`
	LCCFlights                   int      `json:"lcc_flights"`
	OperatingModelUnknownFlights int      `json:"operating_model_unknown_flights"`

	FrequencyBasis  string   `json:"frequency_basis"`
	DailyFrequency  *float64 `json:"daily_frequency"`
	WeeklyFrequency *float64 `json:"weekly_frequency"`

	// MarketHHI is the sum of squared flight shares (0..1) of the observed flights.
	MarketHHI *float64 `json:"market_hhi"`
	// The gaps are between consecutive observed departures. With incomplete
	// coverage they are samples, not a bound on the real gap.
	MaxFlightGapHours *float64 `json:"max_flight_gap_hours"`
	AvgFlightGapHours *float64 `json:"avg_flight_gap_hours"`

	Schedules []ScheduleReport `json:"schedules"`
	Flights   []FlightReport   `json:"flights"`
}

// CoverageReport echoes the covered origin-local dates.
type CoverageReport struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Days      int    `json:"days"`
	Complete  bool   `json:"complete"`
}

// OperatorShare is one operating carrier's share of the route's flights. Group is
// null when unknown.
type OperatorShare struct {
	Carrier        string  `json:"carrier"`
	Flights        int     `json:"flights"`
	Share          float64 `json:"share"`
	Group          *string `json:"group"`
	OperatingModel string  `json:"operating_model"`
}

// GroupShare is one airline group's share of the route's flights.
type GroupShare struct {
	Group    string   `json:"group"`
	Carriers []string `json:"carriers"`
	Flights  int      `json:"flights"`
	Share    float64  `json:"share"`
}

// ScheduleReport is one operating flight number with the origin-local dates and
// departure times it was observed on. A date that is not listed was not observed;
// that alone never means the flight does not operate then.
type ScheduleReport struct {
	OperatingCarrier  string   `json:"operating_carrier"`
	OperatingFlightNo string   `json:"operating_flight_no"`
	Flights           int      `json:"flights"`
	ObservedDates     []string `json:"observed_dates"`
	LocalTimes        []string `json:"local_times"`
}

// FlightReport is one flight instance after code-share de-duplication.
// MarketingFlightNo lists every marketing number seen for it, for manual review,
// and ConflictingDepartures the other departure times rows gave for it.
type FlightReport struct {
	OperatingCarrier      string   `json:"operating_carrier"`
	OperatingFlightNo     string   `json:"operating_flight_no"`
	LocalDate             string   `json:"local_date"`
	Departure             string   `json:"departure"`
	ConflictingDepartures []string `json:"conflicting_departures"`
	MarketingFlightNo     []string `json:"marketing_flight_no"`
}

// JSON renders the report as indented JSON with a trailing newline.
func (r Report) JSON() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Text renders the report for people. Null metrics print as "-".
func (r Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Route resilience PoC report (schema %d)\n", r.SchemaVersion)
	fmt.Fprintf(&b, "records: %d input, %d accepted, %d rejected; routes: %d\n",
		r.Summary.InputRecords, r.Summary.AcceptedRecords, r.Summary.RejectedRecords, r.Summary.Routes)
	for _, rt := range r.Routes {
		fmt.Fprintf(&b, "\n%s->%s  status=%s confidence=%s\n", rt.Origin, rt.Dest, rt.Status, rt.Confidence)
		fmt.Fprintf(&b, "  reasons: %s\n", strings.Join(rt.Reasons, ", "))
		if c := rt.Coverage; c != nil {
			state := "incomplete"
			if c.Complete {
				state = "complete"
			}
			fmt.Fprintf(&b, "  coverage: %s..%s (%d days, %s)\n", c.StartDate, c.EndDate, c.Days, state)
		} else {
			b.WriteString("  coverage: unknown\n")
		}
		fmt.Fprintf(&b, "  schedules=%d flights=%d operators=%d merged_rows=%d outside_coverage=%d departure_conflicts=%d rejected=%d\n",
			rt.ScheduleCount, rt.FlightCount, rt.OperatorCount, rt.MergedDuplicateRows, rt.OutsideCoverageFlights, rt.DepartureConflicts, rt.RejectedRecords)
		fmt.Fprintf(&b, "  daily=%s weekly=%s (%s) hhi=%s gap_max_h=%s gap_avg_h=%s\n",
			num(rt.DailyFrequency), num(rt.WeeklyFrequency), rt.FrequencyBasis,
			num(rt.MarketHHI), num(rt.MaxFlightGapHours), num(rt.AvgFlightGapHours))
		if len(rt.Operators) > 0 {
			parts := make([]string, len(rt.Operators))
			for i, o := range rt.Operators {
				parts[i] = fmt.Sprintf("%s %d (%s) %s", o.Carrier, o.Flights, num(&o.Share), o.OperatingModel)
			}
			fmt.Fprintf(&b, "  operators: %s\n", strings.Join(parts, ", "))
		}
		groupCount := "-"
		if rt.GroupCount != nil {
			groupCount = strconv.Itoa(*rt.GroupCount)
		}
		fmt.Fprintf(&b, "  group_status=%s confidence=%s groups=%s\n", rt.GroupStatus, rt.GroupConfidence, groupCount)
		fmt.Fprintf(&b, "  group reasons: %s\n", strings.Join(rt.GroupReasons, ", "))
		if len(rt.Groups) > 0 {
			parts := make([]string, len(rt.Groups))
			for i, g := range rt.Groups {
				parts[i] = fmt.Sprintf("%s [%s] %d (%s)", g.Group, strings.Join(g.Carriers, ","), g.Flights, num(&g.Share))
			}
			fmt.Fprintf(&b, "  groups: %s\n", strings.Join(parts, ", "))
		}
		if len(rt.GroupUnknownCarriers) > 0 {
			fmt.Fprintf(&b, "  group unknown: %s\n", strings.Join(rt.GroupUnknownCarriers, ", "))
		}
		fmt.Fprintf(&b, "  lcc_share=%s lcc_flights=%d model_unknown_flights=%d\n",
			num(rt.LCCShare), rt.LCCFlights, rt.OperatingModelUnknownFlights)
		for _, s := range rt.Schedules {
			fmt.Fprintf(&b, "  * %s at %s on %s\n", s.OperatingFlightNo, strings.Join(s.LocalTimes, ","), strings.Join(s.ObservedDates, ","))
		}
		for _, f := range rt.Flights {
			fmt.Fprintf(&b, "  - %s %s marketing=%s", f.OperatingFlightNo, f.Departure, strings.Join(f.MarketingFlightNo, ","))
			if len(f.ConflictingDepartures) > 0 {
				fmt.Fprintf(&b, " conflicting=%s", strings.Join(f.ConflictingDepartures, ","))
			}
			b.WriteString("\n")
		}
	}
	if len(r.Rejected) > 0 {
		b.WriteString("\nrejected records:\n")
		for _, x := range r.Rejected {
			fmt.Fprintf(&b, "  #%d %s: %s\n", x.Record, x.Code, x.Message)
		}
	}
	return b.String()
}

func num(v *float64) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}
