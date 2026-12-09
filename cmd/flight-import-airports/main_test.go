package main

import (
	"bytes"
	"errors"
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

// leftovers lists the entries of dir other than keep.
func leftovers(t *testing.T, dir, keep string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Name() != keep {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestOutputIsReplacedAtomicallyAndOldSnapshotSurvivesFailures(t *testing.T) {
	args := func(out string) []string {
		return []string{"-input", fixtures + "airports_sample.csv", "-source-version", "fixture-1", "-snapshot-date", "2026-12-08", "-retrieved-at", "2026-12-08", "-output", out}
	}
	want, err := os.ReadFile(fixtures + "pilot.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	old := []byte(`{"previous":"snapshot"}` + "\n")
	setup := func() (dir, out string) {
		dir = t.TempDir()
		out = filepath.Join(dir, "airports.json")
		if err := os.WriteFile(out, old, 0o640); err != nil {
			t.Fatal(err)
		}
		return dir, out
	}

	t.Run("success replaces the file and leaves no temporary file", func(t *testing.T) {
		dir, out := setup()
		var stdout, stderr bytes.Buffer
		if code := run(args(out), &stdout, &stderr); code != 0 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		if got, _ := os.ReadFile(out); !bytes.Equal(got, want) {
			t.Fatalf("output = %s", got)
		}
		if extra := leftovers(t, dir, "airports.json"); len(extra) != 0 {
			t.Fatalf("temporary files left behind: %v", extra)
		}
		if info, _ := os.Stat(out); info.Mode().Perm() != 0o640 {
			t.Fatalf("the replaced file's permissions changed: %v", info.Mode().Perm())
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q", stdout.String())
		}
	})

	t.Run("a new file is created with the default mode", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "new.json")
		var stdout, stderr bytes.Buffer
		if code := run(args(out), &stdout, &stderr); code != 0 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		if info, err := os.Stat(out); err != nil || info.Mode().Perm() != 0o644 {
			t.Fatalf("%v %v", info, err)
		}
	})

	t.Run("a failed write keeps the old bytes", func(t *testing.T) {
		dir, out := setup()
		defer func(orig func(*os.File, []byte) error) { writeTemp = orig }(writeTemp)
		writeTemp = func(f *os.File, data []byte) error {
			_, _ = f.Write(data[:len(data)/2]) // a partial write, then the disk "fills up"
			return errors.New("no space left on device")
		}
		var stdout, stderr bytes.Buffer
		if code := run(args(out), &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "no space left") {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		if got, _ := os.ReadFile(out); !bytes.Equal(got, old) {
			t.Fatalf("the old snapshot was damaged: %q", got)
		}
		if extra := leftovers(t, dir, "airports.json"); len(extra) != 0 {
			t.Fatalf("temporary files left behind: %v", extra)
		}
	})

	t.Run("a failed rename keeps the old bytes", func(t *testing.T) {
		dir, out := setup()
		defer func(orig func(string, string) error) { renameFile = orig }(renameFile)
		renameFile = func(string, string) error { return errors.New("rename refused") }
		var stdout, stderr bytes.Buffer
		if code := run(args(out), &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "rename refused") {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		if got, _ := os.ReadFile(out); !bytes.Equal(got, old) {
			t.Fatalf("the old snapshot was damaged: %q", got)
		}
		if extra := leftovers(t, dir, "airports.json"); len(extra) != 0 {
			t.Fatalf("temporary files left behind: %v", extra)
		}
	})

	t.Run("a directory that cannot be written keeps the old bytes", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("permissions do not restrict root")
		}
		dir, out := setup()
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dir, 0o700)
		var stdout, stderr bytes.Buffer
		if code := run(args(out), &stdout, &stderr); code != 1 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		if got, _ := os.ReadFile(out); !bytes.Equal(got, old) {
			t.Fatalf("the old snapshot was damaged: %q", got)
		}
	})

	t.Run("a read-only file is replaced as a whole or not at all", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("permissions do not restrict root")
		}
		_, out := setup()
		if err := os.Chmod(out, 0o400); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := run(args(out), &stdout, &stderr)
		got, _ := os.ReadFile(out)
		if code == 0 && !bytes.Equal(got, want) || code != 0 && !bytes.Equal(got, old) {
			t.Fatalf("exit %d left a mixed file: %q", code, got)
		}
	})

	t.Run("an output that is not a regular file is refused", func(t *testing.T) {
		dir := t.TempDir()
		var stdout, stderr bytes.Buffer
		if code := run(args(dir), &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "not a regular file") {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
	})

	t.Run("an import error never touches the output", func(t *testing.T) {
		dir, out := setup()
		var stdout, stderr bytes.Buffer
		a := append(args(out), "-airports", "HKG,XXX")
		if code := run(a, &stdout, &stderr); code != 1 {
			t.Fatalf("exit %d", code)
		}
		if got, _ := os.ReadFile(out); !bytes.Equal(got, old) {
			t.Fatalf("the old snapshot was damaged: %q", got)
		}
		if extra := leftovers(t, dir, "airports.json"); len(extra) != 0 {
			t.Fatalf("temporary files left behind: %v", extra)
		}
	})
}
