package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/kongken/mono/internal/flight/ourairports"
)

func fixtureArgs(t *testing.T, target string) []string {
	t.Helper()
	args := []string{"-output", target, "-retrieved-at", "2026-12-14"}
	for _, name := range []string{"airports", "countries", "regions"} {
		path, err := filepath.Abs("../../internal/flight/ourairports/testdata/" + name + ".csv")
		if err != nil {
			t.Fatal(err)
		}
		args = append(args, "-"+name, path)
	}
	return args
}

func TestRunAndFailurePreserveVersion(t *testing.T) {
	target := filepath.Join(t.TempDir(), "v1")
	args := fixtureArgs(t, target)
	args = append(args, "-regions-retrieved-at", "2026-12-13")
	var stdout, stderr bytes.Buffer
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, &stderr)
	}
	var report ourairports.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil || report.Tables["airports"].RowsRetained != 6 {
		t.Fatal(err, stdout.String())
	}
	original, err := os.ReadFile(filepath.Join(target, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest ourairports.Manifest
	if err := json.Unmarshal(original, &manifest); err != nil || manifest.Sources["regions"].RetrievedAt != "2026-12-13" || manifest.Sources["airports"].RetrievedAt != "2026-12-14" {
		t.Fatal(manifest, err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run(args, &stdout, &stderr); code != 1 {
		t.Fatal("overwrote existing version", code)
	}
	bad := filepath.Join(t.TempDir(), "bad.csv")
	if err := os.WriteFile(bad, []byte("id,broken\n1,2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args = append(args, "-airports", bad)
	stdout.Reset()
	stderr.Reset()
	if code := run(args, &stdout, &stderr); code != 2 {
		t.Fatal(code)
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil || report.Status != "invalid" {
		t.Fatal(stdout.String(), err)
	}
	after, _ := os.ReadFile(filepath.Join(target, "manifest.json"))
	if !bytes.Equal(original, after) {
		t.Fatal("old manifest changed after failure")
	}
	for _, name := range []string{"airports.ndjson", "countries.ndjson", "regions.ndjson", "report.json"} {
		if _, err := os.Stat(filepath.Join(target, name)); err != nil {
			t.Fatal(err)
		}
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken report sink") }

func TestReportFailureDoesNotPublish(t *testing.T) {
	target := filepath.Join(t.TempDir(), "version")
	if code := run(fixtureArgs(t, target), brokenWriter{}, io.Discard); code != 1 {
		t.Fatal(code)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatal("published despite report write failure", err)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{nil, {"-unknown"}, {"-output", "v1"}, append(fixtureArgs(t, "v1"), "extra"), append(fixtureArgs(t, "v1"), "-retrieved-at", ""), append(fixtureArgs(t, "v1"), "-airports", "absent-file.csv")} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 {
			t.Fatalf("%v: %d %s", args, code, &stdout)
		}
	}
	if code := run([]string{"-help"}, io.Discard, io.Discard); code != 0 {
		t.Fatal(code)
	}
}
