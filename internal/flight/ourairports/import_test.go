package ourairports

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"
)

func fixture(t *testing.T) map[string]Input {
	t.Helper()
	inputs := map[string]Input{}
	for _, spec := range specs {
		b, err := os.ReadFile("testdata/" + spec.name + ".csv")
		if err != nil {
			t.Fatal(err)
		}
		inputs[spec.name] = Input{CSV: b, RetrievedAt: "2026-12-14"}
	}
	return inputs
}

func buildFixture(t *testing.T) *Result {
	t.Helper()
	r, err := Build(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func decodeRows(t *testing.T, data []byte) []row {
	t.Helper()
	var rows []row
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var r row
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, r)
	}
	return rows
}

func editCSV(t *testing.T, inputs map[string]Input, table string, edit func([][]string) [][]string) {
	t.Helper()
	in := inputs[table]
	recs, err := csv.NewReader(bytes.NewReader(in.CSV)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	if err := w.WriteAll(edit(recs)); err != nil {
		t.Fatal(err)
	}
	in.CSV = b.Bytes()
	inputs[table] = in
}

func setField(recs [][]string, record int, field, value string) {
	recs[record][slices.Index(recs[0], field)] = value
}

func hasDiagnostic(r *Result, table, code, field, id string) bool {
	for _, d := range r.Report.Diagnostics {
		if d.Table == table && d.Code == code && d.Field == field && (id == "" || d.SourceID == id) {
			return true
		}
	}
	return false
}

func TestLosslessFullTablesAndHashes(t *testing.T) {
	inputs := fixture(t)
	result, err := Build(inputs)
	if err != nil {
		t.Fatal(err)
	}
	rows := decodeRows(t, result.Files["airports.ndjson"])
	var ids, types []string
	for _, r := range rows {
		ids = append(ids, r["id"])
		types = append(types, r["type"])
	}
	if !reflect.DeepEqual(ids, []string{"2", "10", "30", "40", "50", "60"}) {
		t.Fatal(ids)
	}
	if !slices.Contains(types, "closed") || !slices.Contains(types, "heliport") || !slices.Contains(types, "balloonport") || !slices.Contains(types, "seaplane_base") {
		t.Fatal(types)
	}
	if rows[0]["gps_code"] != "GPSH" || rows[0]["icao_code"] != "" || rows[0]["iata_code"] != "" {
		t.Fatal(rows[0])
	}
	if rows[2]["latitude_deg"] != "1.500" {
		t.Fatal("numeric text changed")
	}
	for _, spec := range specs {
		source, err := csv.NewReader(bytes.NewReader(inputs[spec.name].CSV)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		expected := map[string]row{}
		for _, rec := range source[1:] {
			r := row{}
			for i, field := range source[0] {
				r[field] = rec[i]
			}
			expected[r["id"]] = r
		}
		actual := decodeRows(t, result.Files[spec.name+".ndjson"])
		if len(actual) != len(expected) {
			t.Fatal("row lost")
		}
		for _, r := range actual {
			if !reflect.DeepEqual(r, expected[r["id"]]) {
				t.Fatalf("changed fields: %v", r)
			}
		}
		tr := result.Report.Tables[spec.name]
		if tr.RowsRead != len(expected) || tr.RowsRetained != len(expected) || !tr.Complete || tr.BadRows != 0 {
			t.Fatal(tr)
		}
	}
	if p := result.Report.AirportCodes; p != (CodePresence{IATAMissing: 3, ICAOMissing: 3, BothMissing: 2, BothPresent: 2, IATAOnly: 1, ICAOOnly: 1}) {
		t.Fatal(p)
	}
	var manifest Manifest
	if err := json.Unmarshal(result.Files["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Format != Format || manifest.SchemaVersion != SchemaVersion || len(manifest.Outputs) != 4 {
		t.Fatal(manifest)
	}
	for name, hash := range manifest.Outputs {
		if digest(result.Files[name]) != hash {
			t.Fatalf("bad output hash %s", name)
		}
	}
	for table, source := range manifest.Sources {
		if source.InputSHA256 != digest(inputs[table].CSV) || source.OutputSHA256 != manifest.Outputs[table+".ndjson"] || source.RetrievedAt != inputs[table].RetrievedAt || source.License != "Public Domain" {
			t.Fatal(source)
		}
	}
	if !hasDiagnostic(result, "airports", "region_country_mismatch", "iso_region", "60") || !hasDiagnostic(result, "airports", "unassigned_region", "iso_region", "40") {
		t.Fatal(result.Report.Diagnostics)
	}
}

func TestDeterminismAndHeaderOrder(t *testing.T) {
	inputs := fixture(t)
	a, err := Build(inputs)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Build(inputs)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Files, b.Files) {
		t.Fatal("identical input changed output")
	}
	for _, spec := range specs {
		editCSV(t, inputs, spec.name, func(recs [][]string) [][]string {
			for _, rec := range recs {
				slices.Reverse(rec)
			}
			slices.Reverse(recs[1:])
			return recs
		})
		in := inputs[spec.name]
		in.CSV = append([]byte("\xef\xbb\xbf"), in.CSV...)
		inputs[spec.name] = in
	}
	c, err := Build(inputs)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range a.Files {
		if name != "manifest.json" && !bytes.Equal(data, c.Files[name]) {
			t.Fatalf("order changed %s", name)
		}
	}
	if bytes.Equal(a.Files["manifest.json"], c.Files["manifest.json"]) {
		t.Fatal("input byte hashes must change after CSV reordering")
	}
}

func TestCodeConflictsRetainedAndReferencesAmbiguous(t *testing.T) {
	inputs := fixture(t)
	editCSV(t, inputs, "airports", func(recs [][]string) [][]string {
		for _, field := range []string{"ident", "iata_code", "icao_code", "gps_code", "local_code"} {
			setField(recs, 2, field, recs[3][slices.Index(recs[0], field)])
		}
		return recs
	})
	for _, table := range []string{"countries", "regions"} {
		editCSV(t, inputs, table, func(recs [][]string) [][]string {
			copyRow := slices.Clone(recs[2])
			copyRow[0] = "100"
			return append(recs, copyRow)
		})
	}
	r, err := Build(inputs)
	if err != nil {
		t.Fatal(err)
	}
	if len(decodeRows(t, r.Files["airports.ndjson"])) != 6 {
		t.Fatal("conflicting row lost")
	}
	for _, field := range []string{"ident", "iata_code", "icao_code", "gps_code"} {
		if !hasDiagnostic(r, "airports", "code_conflict", field, "") {
			t.Fatal(field, r.Report.Diagnostics)
		}
	}
	for _, field := range []string{"iso_country", "iso_region"} {
		if !hasDiagnostic(r, "airports", "ambiguous_reference", field, "") {
			t.Fatal(field, r.Report.Diagnostics)
		}
	}
	if !hasDiagnostic(r, "airports", "local_code_conflict", "local_code", "") {
		t.Fatal(r.Report.Diagnostics)
	}
}

func TestMissingAndBrokenRelationships(t *testing.T) {
	inputs := fixture(t)
	editCSV(t, inputs, "airports", func(recs [][]string) [][]string {
		setField(recs, 1, "iso_country", "")
		setField(recs, 1, "iso_region", "")
		setField(recs, 2, "iso_country", "XX")
		setField(recs, 2, "iso_region", "XX-1")
		setField(recs, 3, "latitude_deg", "NaN")
		setField(recs, 3, "icao_code", "bad")
		setField(recs, 3, "scheduled_service", "unknown")
		return recs
	})
	editCSV(t, inputs, "regions", func(recs [][]string) [][]string { setField(recs, 1, "iso_country", "XX"); return recs })
	r, err := Build(inputs)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []struct{ table, code, field, id string }{
		{"airports", "missing_reference", "iso_country", "30"}, {"airports", "missing_reference", "iso_region", "30"},
		{"airports", "unknown_reference", "iso_country", "2"}, {"airports", "unknown_reference", "iso_region", "2"},
		{"regions", "unknown_reference", "iso_country", "20"}, {"regions", "region_code_mismatch", "code", "20"},
		{"airports", "invalid_coordinate", "latitude_deg", "10"}, {"airports", "invalid_code", "icao_code", "10"},
		{"airports", "unknown_scheduled_service", "scheduled_service", "10"},
	} {
		if !hasDiagnostic(r, d.table, d.code, d.field, d.id) {
			t.Fatal(d, r.Report.Diagnostics)
		}
	}
	if r.Report.Tables["airports"].Missing["iso_country"] != 1 || r.Report.Tables["airports"].Distributions["scheduled_service"]["unknown"] != 1 {
		t.Fatal(r.Report)
	}
}

func TestFatalInputs(t *testing.T) {
	for _, table := range []string{"airports", "countries", "regions"} {
		t.Run("duplicate ID/"+table, func(t *testing.T) {
			inputs := fixture(t)
			editCSV(t, inputs, table, func(recs [][]string) [][]string { return append(recs, slices.Clone(recs[1])) })
			r, err := Build(inputs)
			if !errors.Is(err, ErrInvalidInput) || r.Files != nil || !hasDiagnostic(r, table, "duplicate_source_id", "id", "") {
				t.Fatalf("%v %v", r, err)
			}
		})
	}
	for _, tc := range []struct {
		name, code string
		edit       func([]byte) []byte
	}{
		{"missing header", "invalid_header", func([]byte) []byte { return nil }},
		{"missing column", "missing_column", func(b []byte) []byte { return bytes.Replace(b, []byte("ident,"), []byte("old_ident,"), 1) }},
		{"duplicate column", "duplicate_or_empty_column", func(b []byte) []byte { return bytes.Replace(b, []byte("ident,"), []byte("id,"), 1) }},
		{"unknown column", "unexpected_columns", func(b []byte) []byte { return bytes.Replace(b, []byte("keywords\n"), []byte("keywords,extra\n"), 1) }},
		{"bad width", "malformed_csv", func(b []byte) []byte { return append(b, []byte("999,only,two\n")...) }},
		{"bad quote", "malformed_csv", func(b []byte) []byte { return append(b, []byte("\"unterminated")...) }},
		{"bad UTF8", "invalid_utf8", func(b []byte) []byte { return append(b, 0xff) }},
		{"bad ID", "invalid_source_id", func(b []byte) []byte { return bytes.Replace(b, []byte("30,"), []byte("x,"), 1) }},
		{"noncanonical ID", "invalid_source_id", func(b []byte) []byte { return bytes.Replace(b, []byte("30,"), []byte("030,"), 1) }},
		{"empty table", "empty_table", func(b []byte) []byte { return b[:bytes.IndexByte(b, '\n')+1] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inputs := fixture(t)
			in := inputs["airports"]
			in.CSV = tc.edit(in.CSV)
			inputs["airports"] = in
			r, err := Build(inputs)
			found := false
			for _, d := range r.Report.Diagnostics {
				if d.Table == "airports" && d.Code == tc.code && d.Severity == "fatal" {
					found = true
				}
			}
			if !errors.Is(err, ErrInvalidInput) || r.Report.Status != "invalid" || r.Files != nil || !found {
				t.Fatalf("%v %v", r, err)
			}
			if r.Report.Tables["airports"].Complete {
				t.Fatal("damaged input reported complete")
			}
		})
	}
}

func TestExplicitDates(t *testing.T) {
	for _, date := range []string{"", "today", "2026-2-01", "2026-02-30"} {
		inputs := fixture(t)
		in := inputs["regions"]
		in.RetrievedAt = date
		inputs["regions"] = in
		if _, err := Build(inputs); err == nil {
			t.Fatal(date)
		}
	}
	inputs := fixture(t)
	delete(inputs, "countries")
	if _, err := Build(inputs); err == nil {
		t.Fatal("missing table accepted")
	}
}
