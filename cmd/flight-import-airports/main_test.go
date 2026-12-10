package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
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
		// 0644 filtered by whatever umask the test process has, never wider.
		if info, err := os.Stat(out); err != nil || info.Mode().Perm()&^0o644 != 0 || info.Mode().Perm()&0o600 != 0o600 {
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

func TestInvalidUTF8IDsFailWithoutTouchingTheOutput(t *testing.T) {
	// Two requested airports whose source ids are the single bytes 0xFF and 0xFE:
	// distinct in the CSV, both U+FFFD once encoded as JSON.
	csv := "\"id\",\"name\",\"latitude_deg\",\"longitude_deg\",\"iso_country\",\"municipality\",\"icao_code\",\"iata_code\"\n" +
		"\xff,\"Hong Kong International Airport\",22.3,113.9,\"HK\",\"Hong Kong\",\"VHHH\",\"HKG\"\n" +
		"\xfe,\"Shenzhen Bao'an International Airport\",22.6,113.8,\"CN\",\"Shenzhen\",\"ZGSZ\",\"SZX\"\n"
	dir := t.TempDir()
	in := filepath.Join(dir, "airports.csv")
	out := filepath.Join(dir, "airports.json")
	old := []byte(`{"previous":"snapshot"}` + "\n")
	if err := os.WriteFile(in, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, old, 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-input", in, "-airports", "HKG,SZX", "-output", out}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit %d, want 1; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "HKG invalid_utf8") || !strings.Contains(stderr.String(), "SZX invalid_utf8") || !strings.Contains(stderr.String(), "not valid UTF-8") {
		t.Fatalf("stderr lacks the readable diagnostics: %s", stderr.String())
	}
	if got, _ := os.ReadFile(out); !bytes.Equal(got, old) {
		t.Fatalf("the old snapshot was changed: %q", got)
	}
	if extra := leftovers(t, dir, "airports.json"); len(extra) != 1 || extra[0] != "airports.csv" {
		t.Fatalf("unexpected files: %v", extra)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q", stdout.String())
	}
	// Without -output nothing is printed either.
	stdout.Reset()
	if code := run([]string{"-input", in, "-airports", "HKG,SZX"}, &stdout, &stderr); code != 1 || stdout.Len() != 0 {
		t.Fatalf("exit %d, stdout %q", code, stdout.String())
	}
}

// TestUmaskChild is the child half of TestOutputPermissionsFollowTheUmask: the
// parent starts it through a shell that has set the umask, so this process's own
// umask is never changed or read by the code under test. With
// FLIGHT_UMASK_WRITE_LOG set it also records the permissions the temporary file
// has at the moment its bytes are written.
func TestUmaskChild(t *testing.T) {
	out := os.Getenv("FLIGHT_UMASK_OUT")
	if out == "" {
		t.Skip("only runs as a child of TestOutputPermissionsFollowTheUmask")
	}
	if writeLog := os.Getenv("FLIGHT_UMASK_WRITE_LOG"); writeLog != "" {
		orig := writeTemp
		defer func() { writeTemp = orig }()
		writeTemp = func(f *os.File, data []byte) error {
			info, err := f.Stat()
			if err != nil {
				return err
			}
			if err := os.WriteFile(writeLog, []byte(fmt.Sprintf("%04o\n", info.Mode().Perm())), 0o600); err != nil {
				return err
			}
			return orig(f, data)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-input", fixtures + "airports_sample.csv", "-output", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
}

func TestOutputPermissionsFollowTheUmask(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("umask is a POSIX concept")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh to set a umask for the child process")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runChild := func(t *testing.T, umask, out string, env ...string) {
		t.Helper()
		cmd := exec.Command(sh, "-c", `umask `+umask+` && exec "$0" -test.run='^TestUmaskChild$' -test.count=1`, self)
		cmd.Env = append(append(os.Environ(), "FLIGHT_UMASK_OUT="+out), env...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("child with umask %s: %v\n%s", umask, err, b)
		}
	}
	perm := func(t *testing.T, path string) os.FileMode {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	for umask, want := range map[string]os.FileMode{"077": 0o600, "027": 0o640, "022": 0o644} {
		t.Run("new file, umask "+umask, func(t *testing.T) {
			dir := t.TempDir()
			out := filepath.Join(dir, "airports.json")
			runChild(t, umask, out)
			if got := perm(t, out); got != want {
				t.Fatalf("new file mode = %v, want %v", got, want)
			}
			if extra := leftovers(t, dir, "airports.json"); len(extra) != 0 {
				t.Fatalf("temporary files left behind: %v", extra)
			}
		})
	}
	// An existing file keeps its own permissions whatever the umask is.
	for _, tc := range []struct {
		umask string
		mode  os.FileMode
	}{{"077", 0o644}, {"022", 0o600}, {"022", 0o664}} {
		t.Run(fmt.Sprintf("existing %v, umask %s", tc.mode, tc.umask), func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "airports.json")
			if err := os.WriteFile(out, []byte("old\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(out, tc.mode); err != nil {
				t.Fatal(err)
			}
			runChild(t, tc.umask, out)
			if got := perm(t, out); got != tc.mode {
				t.Fatalf("mode = %v, want the existing %v", got, tc.mode)
			}
			if b, _ := os.ReadFile(out); bytes.Equal(b, []byte("old\n")) {
				t.Fatal("the file was not replaced")
			}
		})
	}
	// While a replacement is being written, the temporary file must be no more
	// accessible than the file it replaces, whatever the umask is: a private
	// snapshot must not sit in a group- or world-readable file and be narrowed
	// only afterwards. The child records the temporary file's permissions at the
	// moment its bytes are written; the result still has the original mode.
	for _, tc := range []struct {
		umask string
		mode  os.FileMode
	}{{"022", 0o600}, {"000", 0o600}, {"022", 0o640}, {"022", 0o400}} {
		t.Run(fmt.Sprintf("temporary file while replacing %04o, umask %s", tc.mode, tc.umask), func(t *testing.T) {
			dir := t.TempDir()
			out := filepath.Join(dir, "airports.json")
			if err := os.WriteFile(out, []byte("old\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(out, tc.mode); err != nil {
				t.Fatal(err)
			}
			writeLog := filepath.Join(t.TempDir(), "temporary-file-mode")
			runChild(t, tc.umask, out, "FLIGHT_UMASK_WRITE_LOG="+writeLog)

			raw, err := os.ReadFile(writeLog)
			if err != nil {
				t.Fatalf("the write stage was not observed: %v", err)
			}
			seen, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 8, 32)
			if err != nil {
				t.Fatal(err)
			}
			if wider := os.FileMode(seen) &^ tc.mode; wider != 0 {
				t.Fatalf("the temporary file was %04o while it was written: %04o wider than the %04o file it replaces", seen, wider, tc.mode)
			}
			if got := perm(t, out); got != tc.mode {
				t.Fatalf("mode = %v, want the existing %v", got, tc.mode)
			}
			if b, _ := os.ReadFile(out); bytes.Equal(b, []byte("old\n")) {
				t.Fatal("the file was not replaced")
			}
			if extra := leftovers(t, dir, "airports.json"); len(extra) != 0 {
				t.Fatalf("temporary files left behind: %v", extra)
			}
		})
	}
}
