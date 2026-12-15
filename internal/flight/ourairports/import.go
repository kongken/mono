// Package ourairports builds an independent, lossless offline copy of the three
// published OurAirports CSV tables. It does not build a flight service snapshot.
package ourairports

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	Format        = "ourairports_offline"
	SchemaVersion = 1
	DictionaryURL = "https://ourairports.com/help/data-dictionary.html"
	LicenseURL    = "https://ourairports.com/data/"
)

type tableSpec struct {
	name    string
	columns []string
}

var specs = []tableSpec{
	{"airports", strings.Fields("id ident type name latitude_deg longitude_deg elevation_ft continent iso_country iso_region municipality scheduled_service icao_code iata_code gps_code local_code home_link wikipedia_link keywords")},
	{"countries", strings.Fields("id code name continent wikipedia_link keywords")},
	{"regions", strings.Fields("id code local_code name continent iso_country wikipedia_link keywords")},
}

// Input contains actual CSV bytes and the explicitly supplied download date for
// that table. Paths and the wall clock are deliberately absent from the format.
type Input struct {
	CSV         []byte
	RetrievedAt string
}

type Source struct {
	File         string `json:"file"`
	URL          string `json:"url"`
	License      string `json:"license"`
	LicenseURL   string `json:"license_url"`
	RetrievedAt  string `json:"retrieved_at"`
	InputSHA256  string `json:"input_sha256"`
	OutputFile   string `json:"output_file"`
	OutputSHA256 string `json:"output_sha256"`
}

type Manifest struct {
	Format         string            `json:"format"`
	SchemaVersion  int               `json:"schema_version"`
	DataDictionary string            `json:"data_dictionary"`
	Sources        map[string]Source `json:"sources"`
	// Outputs covers every other file, including the report. A manifest cannot
	// contain its own hash; hash manifest.json externally if needed.
	Outputs map[string]string `json:"outputs"`
}

type Result struct {
	Report Report
	Files  map[string][]byte
}

var ErrInvalidInput = errors.New("invalid OurAirports input; no version produced")

type row map[string]string

// Build always returns a report for CSV quality failures. On failure Files is
// nil: a partial table can never be mistaken for a publishable version.
// All source fields, including numbers and empty strings, remain CSV strings.
func Build(inputs map[string]Input) (*Result, error) {
	result := &Result{Report: Report{
		Format: Format, SchemaVersion: SchemaVersion, Status: "ok",
		Tables: map[string]*TableReport{}, Diagnostics: []Diagnostic{}, DiagnosticCounts: map[string]int{},
	}}
	tables := map[string][]row{}
	for _, spec := range specs {
		in, ok := inputs[spec.name]
		if !ok {
			return nil, fmt.Errorf("missing local input %s.csv", spec.name)
		}
		date, err := time.Parse("2006-01-02", in.RetrievedAt)
		if err != nil || date.Format("2006-01-02") != in.RetrievedAt {
			return nil, fmt.Errorf("%s: retrieved_at must be an explicit YYYY-MM-DD date", spec.name)
		}
		tr := &TableReport{Missing: map[string]int{}, Distributions: map[string]map[string]int{}}
		result.Report.Tables[spec.name] = tr
		tables[spec.name] = readTable(spec, in.CSV, tr, &result.Report)
	}
	analyze(tables, &result.Report)
	sortDiagnostics(result.Report.Diagnostics)
	for _, d := range result.Report.Diagnostics {
		if d.Severity == "fatal" {
			result.Report.Status = "invalid"
		}
	}
	if result.Report.Status == "invalid" {
		return result, ErrInvalidInput
	}
	result.Files = map[string][]byte{}
	manifest := Manifest{Format: Format, SchemaVersion: SchemaVersion,
		DataDictionary: DictionaryURL, Sources: map[string]Source{}, Outputs: map[string]string{}}
	for _, spec := range specs {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		for _, r := range tables[spec.name] {
			if err := enc.Encode(r); err != nil {
				return nil, err
			}
		}
		name := spec.name + ".ndjson"
		result.Files[name] = buf.Bytes()
		manifest.Outputs[name] = digest(buf.Bytes())
		manifest.Sources[spec.name] = Source{
			File: spec.name + ".csv", URL: "https://davidmegginson.github.io/ourairports-data/" + spec.name + ".csv",
			License: "Public Domain", LicenseURL: LicenseURL, RetrievedAt: inputs[spec.name].RetrievedAt,
			InputSHA256: digest(inputs[spec.name].CSV), OutputFile: name, OutputSHA256: manifest.Outputs[name],
		}
	}
	report, err := result.Report.JSON()
	if err != nil {
		return nil, err
	}
	result.Files["report.json"] = report
	manifest.Outputs["report.json"] = digest(report)
	result.Files["manifest.json"], err = marshal(manifest)
	return result, err
}

func readTable(spec tableSpec, data []byte, tr *TableReport, report *Report) []row {
	fatal := func(code, field, value string, record int) {
		report.add("fatal", spec.name, code, field, value, "", record, nil)
		tr.Complete = false
	}
	if !utf8.Valid(data) {
		fatal("invalid_utf8", "", "", 0)
		return nil
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	header, err := r.Read()
	if err != nil {
		fatal("invalid_header", "", err.Error(), 1)
		return nil
	}
	col := map[string]int{}
	for i, name := range header {
		if _, dup := col[name]; dup || name == "" {
			fatal("duplicate_or_empty_column", name, "", 1)
			return nil
		}
		col[name] = i
	}
	for _, name := range spec.columns {
		tr.Missing[name] = 0
		if _, ok := col[name]; !ok {
			fatal("missing_column", name, "", 1)
			return nil
		}
	}
	// Extra columns require a format review, rather than silently losing data.
	if len(header) != len(spec.columns) {
		fatal("unexpected_columns", "", strings.Join(header, ","), 1)
		return nil
	}
	var rows []row
	for record := 2; ; record++ {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		tr.RowsRead++
		if err != nil {
			tr.BadRows++
			fatal("malformed_csv", "", err.Error(), record)
			return rows
		}
		value := row{}
		for _, name := range spec.columns {
			value[name] = rec[col[name]]
			if value[name] == "" {
				tr.Missing[name]++
			}
		}
		id, err := strconv.ParseUint(value["id"], 10, 64)
		if err != nil || id == 0 || strconv.FormatUint(id, 10) != value["id"] {
			tr.BadRows++
			fatal("invalid_source_id", "id", value["id"], record)
			return rows
		}
		rows = append(rows, value)
		tr.RowsRetained++
	}
	tr.Complete = true
	if len(rows) == 0 {
		fatal("empty_table", "", "", 1)
	}
	slices.SortFunc(rows, func(a, b row) int {
		x, _ := strconv.ParseUint(a["id"], 10, 64)
		y, _ := strconv.ParseUint(b["id"], 10, 64)
		if x < y {
			return -1
		}
		if x > y {
			return 1
		}
		// Used only for duplicate-ID diagnostics on rejected inputs.
		for _, field := range spec.columns {
			if c := strings.Compare(a[field], b[field]); c != 0 {
				return c
			}
		}
		return 0
	})
	return rows
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func marshal(value any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(value)
	return b.Bytes(), err
}
