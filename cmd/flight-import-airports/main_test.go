package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtures = "../../internal/flight/catalog/testdata/"

func TestRunWritesTheGoldenCatalog(t *testing.T) {
	want, err := os.ReadFile(fixtures + "pilot.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	args := []string{
		"-input", fixtures + "airports_sample.csv",
		"-source-version", "fixture-1", "-snapshot-date", "2026-12-08", "-retrieved-at", "2026-12-08",
	}

	var stdout, stderr bytes.Buffer
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !bytes.Equal(stdout.Bytes(), want) {
		t.Fatalf("default pilot list on stdout differs from the golden file:\n%s", stdout.String())
	}

	out := filepath.Join(t.TempDir(), "airports.json")
	list := filepath.Join(t.TempDir(), "list.txt")
	if err := os.WriteFile(list, []byte("# pilot\nHKG\nszx # Shenzhen\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := run(append(args, "-output", out, "-airports", "CAN,SIN,BKK,TPE", "-airports-file", list), &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("-output file differs from the golden file:\n%s", got)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout should be empty with -output, got %q", stdout.String())
	}
}

func TestRunFailureWritesNothing(t *testing.T) {
	out := filepath.Join(t.TempDir(), "airports.json")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-input", fixtures + "airports_sample.csv", "-airports", "HKG,XXX", "-output", out}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit %d, want 1; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "XXX airport_missing") {
		t.Fatalf("stderr lacks the diagnostic: %s", stderr.String())
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("output file was written despite the failure")
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRunWarnsAboutUnknownTimezone(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-input", fixtures + "airports_warnings.csv", "-airports", "NRT"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "warning: NRT unknown_timezone") || !strings.Contains(stdout.String(), `"timezone": "unknown"`) {
		t.Fatalf("stderr: %s\nstdout: %s", stderr.String(), stdout.String())
	}
}

func TestRunUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no input":        {},
		"missing file":    {"-input", "does-not-exist.csv"},
		"bad code":        {"-input", fixtures + "airports_sample.csv", "-airports", "HK"},
		"bad date":        {"-input", fixtures + "airports_sample.csv", "-retrieved-at", "yesterday"},
		"extra arguments": {"-input", fixtures + "airports_sample.csv", "stray"},
		"unknown flag":    {"-nope"},
		"missing list":    {"-input", fixtures + "airports_sample.csv", "-airports-file", "does-not-exist.txt"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("%s: exit %d, want 2 (%s)", name, code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("%s: wrote to stdout", name)
		}
	}
}
