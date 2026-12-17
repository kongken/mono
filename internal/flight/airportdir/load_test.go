package airportdir_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kongken/mono/internal/flight/airportdir"
	"github.com/kongken/mono/internal/flight/airportdir/airportdirtest"
)

func sum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func small() []airportdirtest.Airport {
	return []airportdirtest.Airport{
		{ID: "1", Ident: "ZAAA", Type: "large_airport", Name: "Alpha", Scheduled: "yes", IATA: "AAA", Country: "ZZ", Region: "ZZ-1"},
		{ID: "2", Ident: "ZBBB", Type: "small_airport", Name: "Beta", Scheduled: "no", Country: "ZZ", Region: "ZZ-1"},
	}
}

// reseal replaces a file's bytes and rewrites the manifest so that its digests match: the
// result is a self-consistent version whose content (not its integrity) is wrong.
func reseal(t *testing.T, files map[string][]byte, name string, data []byte) {
	t.Helper()
	files[name] = data
	var m map[string]any
	if err := json.Unmarshal(files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	m["outputs"].(map[string]any)[name] = sum(data)
	for table, src := range m["sources"].(map[string]any) {
		if table+".ndjson" == name {
			src.(map[string]any)["output_sha256"] = sum(data)
		}
	}
	files["manifest.json"], _ = json.Marshal(m)
}

func TestLoadRejectsDamagedVersions(t *testing.T) {
	line1 := func(files map[string][]byte, table string) string {
		return strings.SplitN(string(files[table+".ndjson"]), "\n", 2)[0]
	}
	for _, tc := range []struct {
		name   string
		mutate func(t *testing.T, files map[string][]byte)
		want   string
	}{
		{"flipped data byte", func(t *testing.T, f map[string][]byte) {
			f["airports.ndjson"] = []byte(strings.Replace(string(f["airports.ndjson"]), "Alpha", "Alphb", 1))
		}, "does not match the manifest"},
		{"truncated data", func(t *testing.T, f map[string][]byte) { f["airports.ndjson"] = f["airports.ndjson"][:40] }, "does not match the manifest"},
		{"edited report", func(t *testing.T, f map[string][]byte) {
			f["report.json"] = []byte(strings.Replace(string(f["report.json"]), `"ok"`, `"invalid"`, 1))
		}, "does not match the manifest"},
		{"missing data file", func(t *testing.T, f map[string][]byte) { delete(f, "regions.ndjson") }, "regions.ndjson"},
		{"missing manifest", func(t *testing.T, f map[string][]byte) { delete(f, "manifest.json") }, "manifest.json"},
		{"manifest is not JSON", func(t *testing.T, f map[string][]byte) { f["manifest.json"] = []byte("{") }, "manifest.json"},
		{"empty file", func(t *testing.T, f map[string][]byte) { f["countries.ndjson"] = nil }, "does not match the manifest"},
		{"another format", func(t *testing.T, f map[string][]byte) {
			f["manifest.json"] = []byte(strings.Replace(string(f["manifest.json"]), "ourairports_offline", "something_else", 1))
		}, "is not ourairports_offline v1"},
		{"another schema version", func(t *testing.T, f map[string][]byte) {
			f["manifest.json"] = []byte(strings.Replace(string(f["manifest.json"]), `"schema_version": 1`, `"schema_version": 2`, 1))
		}, "is not ourairports_offline v1"},
		{"unknown manifest field", func(t *testing.T, f map[string][]byte) {
			f["manifest.json"] = []byte(strings.Replace(string(f["manifest.json"]), `"format"`, `"extra": 1, "format"`, 1))
		}, "unknown field"},
		{"manifest without a table", func(t *testing.T, f map[string][]byte) {
			f["manifest.json"] = []byte(strings.Replace(string(f["manifest.json"]), `"regions"`, `"regionz"`, 1))
		}, "sources.regions is missing"},
		{"unparsable retrieval date", func(t *testing.T, f map[string][]byte) {
			f["manifest.json"] = []byte(strings.ReplaceAll(string(f["manifest.json"]), "2026-12-14", "yesterday"))
		}, "retrieved_at"},
		{"extra column", func(t *testing.T, f map[string][]byte) {
			reseal(t, f, "airports.ndjson", []byte(strings.Replace(string(f["airports.ndjson"]), "{", `{"surprise":"1",`, 1)))
		}, "unknown field"},
		{"missing column", func(t *testing.T, f map[string][]byte) {
			l := line1(f, "airports")
			reseal(t, f, "airports.ndjson", []byte(strings.Replace(string(f["airports.ndjson"]), l, strings.Replace(l, `"keywords":"",`, "", 1), 1)))
		}, "missing or null"},
		{"null value", func(t *testing.T, f map[string][]byte) {
			l := line1(f, "airports")
			reseal(t, f, "airports.ndjson", []byte(strings.Replace(string(f["airports.ndjson"]), l, strings.Replace(l, `"name":"Alpha"`, `"name":null`, 1), 1)))
		}, "missing or null"},
		{"numeric where text is required", func(t *testing.T, f map[string][]byte) {
			l := line1(f, "airports")
			reseal(t, f, "airports.ndjson", []byte(strings.Replace(string(f["airports.ndjson"]), l, strings.Replace(l, `"id":"1"`, `"id":1`, 1), 1)))
		}, "airports.ndjson line 1"},
		{"non-canonical id", func(t *testing.T, f map[string][]byte) {
			reseal(t, f, "airports.ndjson", []byte(strings.Replace(string(f["airports.ndjson"]), `"id":"1"`, `"id":"01"`, 1)))
		}, "canonical"},
		{"duplicate id", func(t *testing.T, f map[string][]byte) {
			reseal(t, f, "airports.ndjson", []byte(strings.Replace(string(f["airports.ndjson"]), `"id":"2"`, `"id":"1"`, 1)))
		}, "duplicated or out of order"},
		{"ids out of order", func(t *testing.T, f map[string][]byte) {
			lines := strings.Split(strings.TrimSpace(string(f["airports.ndjson"])), "\n")
			reseal(t, f, "airports.ndjson", []byte(lines[1]+"\n"+lines[0]+"\n"))
		}, "duplicated or out of order"},
		{"two values on a line", func(t *testing.T, f map[string][]byte) {
			l := line1(f, "airports")
			reseal(t, f, "airports.ndjson", []byte(strings.Replace(string(f["airports.ndjson"]), l, l+" "+l, 1)))
		}, "more than one JSON value"},
		{"empty table", func(t *testing.T, f map[string][]byte) { reseal(t, f, "regions.ndjson", nil) }, "empty"},
		{"report says invalid", func(t *testing.T, f map[string][]byte) {
			reseal(t, f, "report.json", []byte(strings.Replace(string(f["report.json"]), `"status": "ok"`, `"status": "invalid"`, 1)))
		}, "status"},
		{"report row count differs", func(t *testing.T, f map[string][]byte) {
			reseal(t, f, "report.json", []byte(strings.Replace(string(f["report.json"]), `"rows_retained": 2`, `"rows_retained": 3`, 1)))
		}, "row count"},
		{"report marks a table incomplete", func(t *testing.T, f map[string][]byte) {
			reseal(t, f, "report.json", []byte(strings.Replace(string(f["report.json"]), `"complete": true`, `"complete": false`, 1)))
		}, "incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := airportdirtest.Files(t, small())
			tc.mutate(t, files)
			d, err := airportdir.Load(airportdirtest.WriteFiles(t, files), 0)
			if err == nil {
				t.Fatalf("loaded a damaged version (%d airports)", d.Len())
			}
			if d != nil {
				t.Fatalf("an error must not come with an index")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestLoadRequiresRegularFilesAndAnExistingDirectory(t *testing.T) {
	if _, err := airportdir.Load("", 0); err == nil {
		t.Fatal("empty path accepted")
	}
	if _, err := airportdir.Load(filepath.Join(t.TempDir(), "absent"), 0); err == nil {
		t.Fatal("missing directory accepted")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := airportdir.Load(file, 0); err == nil {
		t.Fatal("a file accepted as a version directory")
	}
	// A data file that is a directory (or anything but a regular file) is refused.
	dir := airportdirtest.Write(t, small())
	if err := os.Remove(filepath.Join(dir, "report.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "report.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := airportdir.Load(dir, 0); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("error = %v", err)
	}
	// The version directory itself may be a symlink (operators point at the version they chose).
	ok := airportdirtest.Write(t, small())
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(ok, link); err != nil {
		t.Fatal(err)
	}
	if _, err := airportdir.Load(link, 0); err != nil {
		t.Fatalf("symlinked directory: %v", err)
	}
}

func TestLoadBoundsWhatItReads(t *testing.T) {
	dir := airportdirtest.Write(t, small())
	if _, err := airportdir.Load(dir, 512); err == nil || !strings.Contains(err.Error(), "load limit") {
		t.Fatalf("error = %v", err)
	}
	if _, err := airportdir.Load(dir, 0); err != nil {
		t.Fatalf("default limit: %v", err)
	}
}

func TestSnapshotIdentityFollowsContent(t *testing.T) {
	a, err := airportdir.Load(airportdirtest.Write(t, small()), 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := airportdir.Load(airportdirtest.Write(t, small()), 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.Info().SnapshotID != b.Info().SnapshotID {
		t.Fatal("identical inputs must give the same snapshot id")
	}
	changed := small()
	changed[1].Name = "Beta renamed"
	c := load(t, changed)
	if c.Info().SnapshotID == a.Info().SnapshotID {
		t.Fatal("different content must give a different snapshot id")
	}
}

// A link in place of a data file is refused even when it points at the original bytes elsewhere.
func TestLoadRefusesSymlinkedFiles(t *testing.T) {
	for _, name := range []string{"report.json", "manifest.json", "airports.ndjson", "countries.ndjson", "regions.ndjson"} {
		t.Run(name, func(t *testing.T) {
			dir := airportdirtest.Write(t, small())
			elsewhere := filepath.Join(t.TempDir(), name)
			if err := os.Rename(filepath.Join(dir, name), elsewhere); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(elsewhere, filepath.Join(dir, name)); err != nil {
				t.Skipf("symlinks are not available: %v", err)
			}
			d, err := airportdir.Load(dir, 0)
			if err == nil || d != nil || !strings.Contains(err.Error(), "not a regular file") {
				t.Fatalf("Load = %v, %v", d, err)
			}
		})
	}
}

func TestLoadIsBoundedInTime(t *testing.T) {
	dir := airportdirtest.Write(t, small())
	release := make(chan struct{})
	defer close(release)
	defer airportdir.SetBeforeOpenHook(func(string) { <-release })()
	defer airportdir.SetOpenTimeout(50 * time.Millisecond)()
	start := time.Now()
	d, err := airportdir.Load(dir, 0)
	if err == nil || d != nil || !strings.Contains(err.Error(), "not readable within") || time.Since(start) > 5*time.Second {
		t.Fatalf("Load = %v, %v after %s", d, err, time.Since(start))
	}
}
