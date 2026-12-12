package release_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scripts/flight-preview-catalog.sh publishes one snapshot directory holding the CSV, the catalogue and the
// provenance record, and never overwrites a snapshot. These tests run the real script (the real importer) on the
// importer's synthetic sample, offline, and fail if any failed or refused run changes a byte of an earlier snapshot
// or leaves a half-written one behind.

const headerOnlyCSV = "\"id\",\"ident\",\"type\",\"name\",\"latitude_deg\",\"longitude_deg\",\"elevation_ft\",\"continent\",\"iso_country\",\"iso_region\",\"municipality\",\"scheduled_service\",\"icao_code\",\"iata_code\",\"gps_code\",\"local_code\",\"home_link\",\"wikipedia_link\",\"keywords\"\n"

var snapshotFiles = []string{"airports.csv", "airports.pilot.json", "airports.pilot.provenance.txt"}

func runCatalogScript(t *testing.T, csv, out string) (string, error) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not available")
	}
	cmd := exec.Command(bash, "scripts/flight-preview-catalog.sh", out)
	cmd.Dir = moduleRoot(t)
	cmd.Env = append(os.Environ(), "FLIGHT_AIRPORTS_CSV="+csv, "FLIGHT_RETRIEVED_AT=2026-12-11")
	b, err := cmd.CombinedOutput()
	return string(b), err
}

func readSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got[e.Name()] = string(b)
	}
	return got
}

func requireSame(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("%s: the snapshot's files changed: %v -> %v", what, keys(before), keys(after))
	}
	for name, content := range before {
		if after[name] != content {
			t.Fatalf("%s: %s changed", what, name)
		}
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestFlightPreviewCatalogScriptNeverBreaksASnapshot(t *testing.T) {
	root := moduleRoot(t)
	work := t.TempDir()
	good := filepath.Join(root, "internal/flight/catalog/testdata/airports_sample.csv")
	bad := filepath.Join(work, "header-only.csv")
	if err := os.WriteFile(bad, []byte(headerOnlyCSV), 0o644); err != nil {
		t.Fatal(err)
	}

	first := filepath.Join(work, "data", "snap-1")
	if out, err := runCatalogScript(t, good, first); err != nil {
		t.Fatalf("first run: %v\n%s", err, out)
	}
	before := readSnapshot(t, first)
	for _, name := range snapshotFiles {
		if before[name] == "" {
			t.Fatalf("the snapshot has no %s: %v", name, keys(before))
		}
	}
	if len(before) != len(snapshotFiles) {
		t.Fatalf("the snapshot holds more than its three files: %v", keys(before))
	}
	if !strings.Contains(before["airports.pilot.provenance.txt"], "airports.csv sha256:") {
		t.Fatal("the provenance record does not carry the CSV digest")
	}

	t.Run("a failing rerun on the same directory is refused and changes nothing", func(t *testing.T) {
		if out, err := runCatalogScript(t, bad, first); err == nil {
			t.Fatalf("a rerun into an existing snapshot must fail\n%s", out)
		}
		requireSame(t, "failed rerun", before, readSnapshot(t, first))
	})
	t.Run("a good rerun on the same directory is refused too: snapshots are never overwritten", func(t *testing.T) {
		if out, err := runCatalogScript(t, good, first); err == nil {
			t.Fatalf("overwriting a snapshot must be refused\n%s", out)
		}
		requireSame(t, "refused rerun", before, readSnapshot(t, first))
	})
	t.Run("a failing run into a new directory leaves nothing, and the earlier snapshot is untouched", func(t *testing.T) {
		second := filepath.Join(work, "data", "snap-2")
		if out, err := runCatalogScript(t, bad, second); err == nil {
			t.Fatalf("an input without the pilot airports must fail\n%s", out)
		}
		if _, err := os.Stat(second); !os.IsNotExist(err) {
			t.Fatalf("a failed run left %s behind (%v)", second, err)
		}
		left, _ := filepath.Glob(filepath.Join(work, "data", "*"))
		if len(left) != 1 || left[0] != first {
			t.Fatalf("a failed run left staging files: %v", left)
		}
		requireSame(t, "failed new-directory run", before, readSnapshot(t, first))
	})
	t.Run("an empty directory may be used, and the same input gives the same catalogue", func(t *testing.T) {
		third := filepath.Join(work, "data", "snap-3")
		if err := os.Mkdir(third, 0o755); err != nil {
			t.Fatal(err)
		}
		if out, err := runCatalogScript(t, good, third); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		again := readSnapshot(t, third)
		if again["airports.csv"] != before["airports.csv"] || again["airports.pilot.json"] != before["airports.pilot.json"] {
			t.Fatal("the same input and dates must give byte-identical CSV and catalogue")
		}
	})
}
