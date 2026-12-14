package ourairports

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type TableReport struct {
	RowsRead      int                       `json:"rows_read"`
	RowsRetained  int                       `json:"rows_retained"`
	BadRows       int                       `json:"bad_rows"`
	Complete      bool                      `json:"complete"`
	Missing       map[string]int            `json:"missing"`
	Distributions map[string]map[string]int `json:"distributions"`
}

type CodePresence struct {
	IATAMissing int `json:"iata_missing"`
	ICAOMissing int `json:"icao_missing"`
	BothMissing int `json:"both_missing"`
	BothPresent int `json:"both_present"`
	IATAOnly    int `json:"iata_only"`
	ICAOOnly    int `json:"icao_only"`
}

type Diagnostic struct {
	Severity  string   `json:"severity"`
	Table     string   `json:"table"`
	Code      string   `json:"code"`
	Field     string   `json:"field,omitempty"`
	Value     string   `json:"value,omitempty"`
	SourceID  string   `json:"source_id,omitempty"`
	Record    int      `json:"record,omitempty"`
	SourceIDs []string `json:"source_ids,omitempty"`
}

type Report struct {
	Format           string                  `json:"format"`
	SchemaVersion    int                     `json:"schema_version"`
	Status           string                  `json:"status"`
	Tables           map[string]*TableReport `json:"tables"`
	AirportCodes     CodePresence            `json:"airport_codes"`
	DiagnosticCounts map[string]int          `json:"diagnostic_counts"`
	Diagnostics      []Diagnostic            `json:"diagnostics"`
}

func (r *Report) JSON() ([]byte, error) { return marshal(r) }

func (r *Report) add(severity, table, code, field, value, id string, record int, ids []string) {
	if r.DiagnosticCounts == nil {
		r.DiagnosticCounts = map[string]int{}
	}
	r.DiagnosticCounts[code]++
	r.Diagnostics = append(r.Diagnostics, Diagnostic{severity, table, code, field, value, id, record, ids})
}

func sortDiagnostics(ds []Diagnostic) {
	slices.SortFunc(ds, func(a, b Diagnostic) int {
		for _, pair := range [][2]string{{a.Table, b.Table}, {a.Code, b.Code}, {a.Field, b.Field}, {a.Value, b.Value}, {a.SourceID, b.SourceID}, {strings.Join(a.SourceIDs, ","), strings.Join(b.SourceIDs, ",")}} {
			if c := strings.Compare(pair[0], pair[1]); c != 0 {
				return c
			}
		}
		return cmp.Compare(a.Record, b.Record)
	})
}

var (
	iataPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	icaoPattern = regexp.MustCompile(`^[A-Z]{4}$`)
)

func analyze(tables map[string][]row, report *Report) {
	for _, spec := range specs {
		rows := tables[spec.name]
		duplicates(rows, spec.name, "id", "duplicate_source_id", "fatal", report)
		if spec.name != "airports" {
			duplicates(rows, spec.name, "code", "code_conflict", "warning", report)
		}
		for _, r := range rows {
			if r["name"] == "" {
				report.add("warning", spec.name, "missing_name", "name", "", r["id"], 0, nil)
			}
		}
	}
	airports := tables["airports"]
	for _, field := range []string{"ident", "iata_code", "icao_code", "gps_code"} {
		duplicates(airports, "airports", field, "code_conflict", "warning", report)
	}
	// local_code has national scope; retain and diagnose conflicts within each
	// country rather than reporting unrelated countries' codes as collisions.
	localGroups := map[string][]row{}
	for _, r := range airports {
		localGroups[r["iso_country"]] = append(localGroups[r["iso_country"]], r)
	}
	for country, rows := range localGroups {
		groups := index(rows, "local_code")
		for value, rs := range groups {
			if len(rs) > 1 {
				report.add("warning", "airports", "local_code_conflict", "local_code", country+":"+value, "", 0, idsOf(rs))
			}
		}
	}
	countries, regions := index(tables["countries"], "code"), index(tables["regions"], "code")
	for _, r := range tables["countries"] {
		if r["code"] == "" {
			report.add("warning", "countries", "missing_code", "code", "", r["id"], 0, nil)
		}
	}
	for _, r := range tables["regions"] {
		checkReference("regions", r, "iso_country", countries, report)
		if r["code"] == "" || r["local_code"] == "" || r["code"] != r["iso_country"]+"-"+r["local_code"] {
			report.add("warning", "regions", "region_code_mismatch", "code", r["code"], r["id"], 0, nil)
		}
	}
	tr := report.Tables["airports"]
	tr.Distributions["type"] = map[string]int{}
	tr.Distributions["scheduled_service"] = map[string]int{}
	for _, r := range airports {
		tr.Distributions["type"][r["type"]]++
		tr.Distributions["scheduled_service"][r["scheduled_service"]]++
		p := &report.AirportCodes
		if r["iata_code"] == "" {
			p.IATAMissing++
		}
		if r["icao_code"] == "" {
			p.ICAOMissing++
		}
		switch {
		case r["iata_code"] == "" && r["icao_code"] == "":
			p.BothMissing++
		case r["iata_code"] != "" && r["icao_code"] != "":
			p.BothPresent++
		case r["iata_code"] != "":
			p.IATAOnly++
		default:
			p.ICAOOnly++
		}
		for _, code := range []struct {
			field   string
			pattern *regexp.Regexp
		}{{"iata_code", iataPattern}, {"icao_code", icaoPattern}} {
			if value := r[code.field]; value != "" && !code.pattern.MatchString(value) {
				report.add("warning", "airports", "invalid_code", code.field, value, r["id"], 0, nil)
			}
		}
		for _, coord := range []struct {
			field string
			limit float64
		}{{"latitude_deg", 90}, {"longitude_deg", 180}} {
			value := r[coord.field]
			v, err := strconv.ParseFloat(value, 64)
			if value != "" && (err != nil || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > coord.limit) {
				report.add("warning", "airports", "invalid_coordinate", coord.field, value, r["id"], 0, nil)
			}
		}
		if value := r["scheduled_service"]; value != "yes" && value != "no" {
			report.add("warning", "airports", "unknown_scheduled_service", "scheduled_service", value, r["id"], 0, nil)
		}
		checkReference("airports", r, "iso_country", countries, report)
		region := checkReference("airports", r, "iso_region", regions, report)
		if region != nil {
			if region["iso_country"] != r["iso_country"] {
				report.add("warning", "airports", "region_country_mismatch", "iso_region", r["iso_region"], r["id"], 0, nil)
			}
			if region["local_code"] == "U-A" {
				report.add("warning", "airports", "unassigned_region", "iso_region", r["iso_region"], r["id"], 0, nil)
			}
		}
	}
}

func index(rows []row, field string) map[string][]row {
	groups := map[string][]row{}
	for _, r := range rows {
		if r[field] != "" {
			groups[r[field]] = append(groups[r[field]], r)
		}
	}
	return groups
}

func idsOf(rows []row) []string {
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r["id"])
	}
	slices.Sort(ids)
	return ids
}

func duplicates(rows []row, table, field, code, severity string, report *Report) {
	for value, group := range index(rows, field) {
		if len(group) > 1 {
			report.add(severity, table, code, field, value, "", 0, idsOf(group))
		}
	}
}

// Only a unique exact match can be used for a relationship check. Ambiguous
// codes stay ambiguous; there is no first/last-row-wins lookup.
func checkReference(table string, r row, field string, target map[string][]row, report *Report) row {
	value := r[field]
	code := ""
	switch {
	case value == "":
		code = "missing_reference"
	case len(target[value]) == 0:
		code = "unknown_reference"
	case len(target[value]) > 1:
		code = "ambiguous_reference"
	default:
		return target[value][0]
	}
	report.add("warning", table, code, field, value, r["id"], 0, nil)
	return nil
}
