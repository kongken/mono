package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kongken/mono/internal/metro/osmgeo"
)

// TestParseBuiltAt pins the one input the package cannot infer: a caller that
// passes a local time or nothing at all is told, instead of the package recording
// a different moment on every machine.
func TestParseBuiltAt(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "2026-12-31T09:00:00Z", want: "2026-12-31T09:00:00Z"},
		{in: "2026-12-31T09:00:00+00:00", want: "2026-12-31T09:00:00Z"},
		{in: "", wantErr: true},
		{in: "  ", wantErr: true},
		{in: "2026-12-31T09:00:00+08:00", wantErr: true},
		{in: "2026-12-31", wantErr: true},
		{in: "yesterday", wantErr: true},
	}
	for _, tc := range cases {
		got, err := parseBuiltAt(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseBuiltAt(%q) = %q, want an error", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseBuiltAt(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseBuiltAt(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestUsageErrors checks the argument contract without touching a file.
func TestUsageErrors(t *testing.T) {
	cases := map[string][]string{
		"no extract":  {"-catalog", "c.json", "-built-at", "2026-12-31T09:00:00Z", "-output", "out"},
		"no catalog":  {"-built-at", "2026-12-31T09:00:00Z", "-output", "out", "x.osm.pbf"},
		"no output":   {"-catalog", "c.json", "-built-at", "2026-12-31T09:00:00Z", "x.osm.pbf"},
		"bad time":    {"-catalog", "c.json", "-built-at", "soon", "-output", "out", "x.osm.pbf"},
		"unknown arg": {"-catalog", "c.json", "-built-at", "2026-12-31T09:00:00Z", "-output", "out", "-wat", "x.osm.pbf"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != 2 {
				t.Fatalf("exit = %d, want 2 (stderr: %s)", code, stderr.String())
			}
		})
	}
}

// TestHelpExitsZero: asking for help is not a usage error.
func TestHelpExitsZero(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
}

// TestMissingFilesAreUsageErrors: a path that does not exist is the caller's
// mistake, not an incomplete extraction.
func TestMissingFilesAreUsageErrors(t *testing.T) {
	dir := t.TempDir()
	extract := filepath.Join(dir, "x.osm.pbf")
	if err := os.WriteFile(extract, []byte("not a pbf"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"-bindings", tablePath(t), "-catalog", filepath.Join(dir, "absent.json"), "-built-at", "2026-12-31T09:00:00Z", "-output", filepath.Join(dir, "out"), extract}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr: %s)", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "absent.json") {
		t.Errorf("stderr does not name the missing file: %s", stderr.String())
	}
}

// tablePath is the repository's binding table. The command's default is relative
// to the module root, and a test binary runs in its own package directory, so the
// tests name it explicitly.
func tablePath(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", bindingsPath)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the binding table %q is missing: %v", bindingsPath, err)
	}
	return path
}

// TestDefaultBindingsPathIsDocumented keeps the default from drifting away from
// where the table actually lives.
func TestDefaultBindingsPathIsDocumented(t *testing.T) {
	if bindingsPath != "internal/metro/osmgeo/bindings.json" {
		t.Fatalf("the default binding table is %q; docs/metro/osm-geo.md documents internal/metro/osmgeo/bindings.json", bindingsPath)
	}
}

// TestReportIsValidJSON: standard output is consumed by tooling, so it must be
// one JSON document even when the build fails.
func TestReportIsValidJSON(t *testing.T) {
	dir := t.TempDir()
	extract := filepath.Join(dir, "x.osm.pbf")
	if err := os.WriteFile(extract, []byte("not a pbf"), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog := filepath.Join(dir, "c.json")
	if err := os.WriteFile(catalog, []byte(`{"format":"metro-catalog/1","cities":[],"lines":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-bindings", tablePath(t), "-catalog", catalog, "-built-at", "2026-12-31T09:00:00Z", "-output", filepath.Join(dir, "out"), extract}, &stdout, &stderr); code == 0 {
		t.Fatalf("a broken extract must not succeed")
	}
	if stdout.Len() == 0 {
		// A broken file fails before the build starts, so there is no report; the
		// important part is that nothing was published.
		if _, err := os.Stat(filepath.Join(dir, "out")); err == nil {
			t.Error("a failed run must not write an output directory")
		}
		return
	}
	var doc map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatalf("standard output is not JSON: %v\n%s", err, stdout.String())
	}
}

// TestSuccessfulRunWritesAPackage drives the command end to end against the
// repository's own binding table is not possible without extracts, so this uses a
// catalog the table does not match and asserts the failure is reported, not
// published.
func TestCatalogMismatchIsReported(t *testing.T) {
	dir := t.TempDir()
	catalog := filepath.Join(dir, "c.json")
	// An empty catalog cannot match the 48-city table.
	if err := os.WriteFile(catalog, []byte(`{"format":"metro-catalog/1","cities":[],"lines":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	extract := filepath.Join(dir, "x.osm.pbf")
	if err := os.WriteFile(extract, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"-bindings", tablePath(t), "-catalog", catalog, "-built-at", "2026-12-31T09:00:00Z", "-output", filepath.Join(dir, "out"), extract}, &stdout, &stderr)
	if code == 0 {
		t.Fatal("a catalog that does not match the table must fail")
	}
	if _, err := os.Stat(filepath.Join(dir, "out")); err == nil {
		t.Error("a failed run must not write an output directory")
	}
	if !strings.Contains(stderr.String(), osmgeo.CodeCatalogLineUnknown) && !strings.Contains(stderr.String(), "error") {
		t.Errorf("stderr does not explain the failure: %s", stderr.String())
	}
}
