package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var testdata = filepath.Join("..", "..", "internal", "flight", "poc", "testdata")

func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "in.json")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReportsMatchGolden(t *testing.T) {
	in := filepath.Join(testdata, "sample.input.json")
	for _, c := range []struct {
		args   []string
		golden string
	}{
		{[]string{"-in", in}, "sample.report.json"},
		{[]string{"-in", in, "-format", "json"}, "sample.report.json"},
		{[]string{"-in", in, "-format", "text"}, "sample.report.txt"},
	} {
		want, err := os.ReadFile(filepath.Join(testdata, c.golden))
		if err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := runCLI(c.args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v: code %d stderr %q", c.args, code, stderr)
		}
		if stdout != string(want) {
			t.Errorf("%v: output differs from %s", c.args, c.golden)
		}
	}
}

// Routes with too little data are a result, not a failure.
func TestUndeterminedRouteExitsZero(t *testing.T) {
	in := write(t, `{"schema_version":1,"flights":[
	  {"origin":"ZZA","dest":"ZZB","operating_carrier":"Z1","operating_flight_no":"101","departure":"2026-03-02T08:00:00+08:00"}]}`)
	code, stdout, stderr := runCLI("-in", in, "-format", "text")
	if code != 0 || stderr != "" {
		t.Fatalf("code %d stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, "ZZA->ZZB  status=undetermined") {
		t.Errorf("stdout = %s", stdout)
	}
}

func TestRejectedRowsAloneExitZero(t *testing.T) {
	in := write(t, `{"schema_version":1,"flights":[{"origin":"bad"}]}`)
	if code, stdout, _ := runCLI("-in", in); code != 0 || !strings.Contains(stdout, `"invalid_airport"`) {
		t.Errorf("code %d stdout %s", code, stdout)
	}
}

func TestInputErrorsExitTwo(t *testing.T) {
	cases := map[string][]string{
		"no flags":       {},
		"missing file":   {"-in", filepath.Join(t.TempDir(), "absent.json")},
		"bad json":       {"-in", write(t, `{`)},
		"bad version":    {"-in", write(t, `{"schema_version":9}`)},
		"unknown field":  {"-in", write(t, `{"schema_version":1,"x":1}`)},
		"bad coverage":   {"-in", write(t, `{"schema_version":1,"coverage":[{"origin":"ZZA","dest":"ZZB","start_date":"x","end_date":"y"}]}`)},
		"bad format":     {"-in", write(t, `{"schema_version":1}`), "-format", "xml"},
		"unknown flag":   {"-bogus"},
		"extra argument": {"-in", write(t, `{"schema_version":1}`), "extra"},
	}
	for name, args := range cases {
		code, stdout, stderr := runCLI(args...)
		if code != 2 {
			t.Errorf("%s: code %d, want 2", name, code)
		}
		if stdout != "" {
			t.Errorf("%s: wrote a report on an input error: %s", name, stdout)
		}
		if stderr == "" {
			t.Errorf("%s: no message on stderr", name)
		}
	}
}
