package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	synthetic = "../../internal/flight/airlines/testdata/synthetic.json"
	seed      = "../../internal/flight/airlines/seed/airlines.pilot.json"
)

func runCmd(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestValidSeedsExitZero(t *testing.T) {
	if code, _, stderr := runCmd("-input", seed, "-strict"); code != 0 {
		t.Fatalf("pilot seed: exit %d: %s", code, stderr)
	}
	// The synthetic fixture warns about the two missing codes: fine normally, a failure with -strict.
	code, _, stderr := runCmd("-input", synthetic)
	if code != 0 || !strings.Contains(stderr, "missing_icao_code") || !strings.Contains(stderr, "missing_iata_code") {
		t.Fatalf("fixture: exit %d, stderr %q", code, stderr)
	}
	if code, _, _ := runCmd("-input", synthetic, "-strict"); code != 1 {
		t.Fatalf("fixture -strict: exit %d, want 1", code)
	}
}

func TestCanonicalOutputMatchesInput(t *testing.T) {
	want, err := os.ReadFile(synthetic)
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCmd("-input", synthetic, "-canonical")
	if code != 0 || stdout != string(want) {
		t.Fatalf("exit %d, canonical output differs from the canonical fixture", code)
	}
}

func TestRuleViolationExitsOne(t *testing.T) {
	data, _ := os.ReadFile(synthetic)
	bad := strings.Replace(string(data), `"iata_code": "X2"`, `"iata_code": "x1"`, 1)
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCmd("-input", path, "-canonical")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "duplicate_iata_code") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestUsageAndInputErrorsExitTwo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		nil,
		{"-input", filepath.Join(t.TempDir(), "missing.json")},
		{"-input", path},
		{"-input", seed, "extra"},
	} {
		if code, _, _ := runCmd(args...); code != 2 {
			t.Errorf("args %v: exit %d, want 2", args, code)
		}
	}
}
