package snapshot_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kongken/mono/internal/flight/snapshot"
)

const fixture = "../catalog/testdata/pilot.golden.json"

func pilot(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func variant(t *testing.T, tag string) []byte {
	t.Helper()
	out := bytes.Replace(pilot(t), []byte(`"version": "fixture-1"`), []byte(`"version": "`+tag+`"`), 1)
	if bytes.Equal(out, pilot(t)) {
		t.Fatal("fixture lost its version")
	}
	return out
}

func header(data []byte, id string, seq int64) snapshot.Header {
	h := sha256.Sum256(data)
	return snapshot.Header{VersionID: id, Sequence: seq, SizeBytes: int64(len(data)), SHA256: hex.EncodeToString(h[:])}
}

func newManager(t *testing.T) (*snapshot.Manager, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "airports.json")
	return snapshot.NewManager(path, 0), path
}

func files(t *testing.T, path string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestApplyWritesTheLastKnownGoodFileAndSwitchesTheIndex(t *testing.T) {
	m, path := newManager(t)
	if m.Index() != nil || m.State() != nil || m.LastRefresh().Status != snapshot.RefreshNone {
		t.Fatal("a new manager serves nothing")
	}
	data := pilot(t)
	active, previous, changed, err := m.Apply(header(data, "sav_a", 1), data)
	if err != nil || !changed || previous != nil || active.AirportCount != 6 || active.VersionID != "sav_a" || active.Origin != snapshot.OriginRPC {
		t.Fatalf("apply: %+v %+v %v %v", active, previous, changed, err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, data) {
		t.Fatal("the last-known-good file is not the applied snapshot")
	}
	if _, ok := m.Index().ByIATA("HKG"); !ok || m.LastRefresh().Status != snapshot.RefreshOK {
		t.Fatalf("index or refresh status wrong: %+v", m.LastRefresh())
	}
	// No temporary files are left behind.
	if names := files(t, path); len(names) != 2 || names[0] != "airports.json" || names[1] != "airports.json.meta.json" {
		t.Fatalf("directory: %v", names)
	}

	// A replacement reports the previous state and swaps the index.
	next := variant(t, "fixture-2")
	active, previous, changed, err = m.Apply(header(next, "sav_b", 2), next)
	if err != nil || !changed || previous == nil || previous.VersionID != "sav_a" || active.VersionID != "sav_b" {
		t.Fatalf("replace: %+v %+v %v %v", active, previous, changed, err)
	}
	if got := m.Index().Info().Source.Version; got == nil || *got != "fixture-2" {
		t.Fatalf("index still serves the old snapshot: %v", got)
	}
}

func TestApplyingTheActiveBytesAgainIsANoOp(t *testing.T) {
	m, path := newManager(t)
	data := pilot(t)
	if _, _, _, err := m.Apply(header(data, "sav_a", 1), data); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(path)
	ix := m.Index()
	active, _, changed, err := m.Apply(header(data, "sav_a", 1), data)
	if err != nil || changed || m.Index() != ix || active.VersionID != "sav_a" {
		t.Fatalf("repeat: %+v %v %v", active, changed, err)
	}
	if after, _ := os.Stat(path); !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("a no-op rewrote the file")
	}
}

func TestAFailedRefreshLeavesTheServedSnapshotAndFileUntouched(t *testing.T) {
	m, path := newManager(t)
	good := pilot(t)
	if _, _, _, err := m.Apply(header(good, "sav_a", 1), good); err != nil {
		t.Fatal(err)
	}
	ix, st := m.Index(), m.State()

	duplicate := bytes.Replace(good, []byte(`"iata_code": "SZX"`), []byte(`"iata_code": "HKG"`), 1)
	badZone := bytes.Replace(good, []byte(`"timezone": "Asia/Hong_Kong"`), []byte(`"timezone": "Mars/Base"`), 1)
	flipped := bytes.Clone(good)
	flipped[len(flipped)/2] ^= 0x01
	cases := []struct {
		name   string
		data   []byte
		h      snapshot.Header
		target error
	}{
		{"truncated JSON", good[:len(good)/2], header(good[:len(good)/2], "x", 2), nil},
		{"duplicate IATA code", duplicate, header(duplicate, "x", 2), nil},
		{"unknown timezone", badZone, header(badZone, "x", 2), nil},
		{"size differs from the header", good, snapshot.Header{VersionID: "x", SizeBytes: int64(len(good)) - 1, SHA256: header(good, "", 0).SHA256}, snapshot.ErrInvalid},
		{"hash differs from the header", flipped, header(good, "x", 2), snapshot.ErrInvalid},
		{"not JSON", []byte("airports"), header([]byte("airports"), "x", 2), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, changed, err := m.Apply(c.h, c.data)
			if err == nil || changed {
				t.Fatalf("expected a refusal, got changed=%v err=%v", changed, err)
			}
			if c.target != nil && !errors.Is(err, c.target) {
				t.Fatalf("want %v, got %v", c.target, err)
			}
			if m.Index() != ix || m.State() != st {
				t.Fatal("a refused snapshot replaced the index or the state")
			}
			if got, _ := os.ReadFile(path); !bytes.Equal(got, good) {
				t.Fatal("a refused snapshot touched the last-known-good file")
			}
			if names := files(t, path); len(names) != 2 {
				t.Fatalf("temporary files left behind: %v", names)
			}
			if r := m.LastRefresh(); r.Status != snapshot.RefreshFailed || r.Error == "" {
				t.Fatalf("refresh status: %+v", r)
			}
		})
	}
	// The next good snapshot is accepted and clears the failed status.
	next := variant(t, "fixture-3")
	if _, _, changed, err := m.Apply(header(next, "sav_c", 3), next); err != nil || !changed {
		t.Fatal(err)
	}
	if m.LastRefresh().Status != snapshot.RefreshOK || m.LastRefresh().Error != "" {
		t.Fatalf("refresh status after success: %+v", m.LastRefresh())
	}
}

func TestOversizedSnapshotIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "airports.json")
	m := snapshot.NewManager(path, 100)
	data := pilot(t)
	if _, _, _, err := m.Apply(header(data, "x", 1), data); !errors.Is(err, snapshot.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("an oversized snapshot reached the disk")
	}
}

func TestAnUnwritableDirectoryKeepsThePreviousSnapshotInService(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state", "airports.json")
	if err := os.Mkdir(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	m := snapshot.NewManager(path, 0)
	good := pilot(t)
	if _, _, _, err := m.Apply(header(good, "sav_a", 1), good); err != nil {
		t.Fatal(err)
	}
	ix := m.Index()
	if err := os.RemoveAll(filepath.Dir(path)); err != nil { // the disk disappears underneath the service
		t.Fatal(err)
	}
	next := variant(t, "fixture-2")
	if _, _, _, err := m.Apply(header(next, "sav_b", 2), next); !errors.Is(err, snapshot.ErrPersist) {
		t.Fatalf("got %v", err)
	}
	if m.Index() != ix || m.State().VersionID != "sav_a" {
		t.Fatal("the memory index was switched although the file could not be written")
	}
}

func TestLoadLocalRestoresIdentityAndRefusesDamagedOrExpiredFiles(t *testing.T) {
	m, path := newManager(t)
	data := pilot(t)
	if _, _, _, err := m.Apply(header(data, "sav_a", 7), data); err != nil {
		t.Fatal(err)
	}

	restarted := snapshot.NewManager(path, 0)
	if err := restarted.LoadLocal(0); err != nil {
		t.Fatal(err)
	}
	st := restarted.State()
	if st.VersionID != "sav_a" || st.Sequence != 7 || st.Origin != snapshot.OriginLocalFile || st.AirportCount != 6 {
		t.Fatalf("restored state: %+v", st)
	}

	// A catalog placed by hand has no identity; a stale sidecar for other bytes is ignored.
	other := variant(t, "fixture-2")
	if err := os.WriteFile(path, other, 0o644); err != nil {
		t.Fatal(err)
	}
	byHand := snapshot.NewManager(path, 0)
	if err := byHand.LoadLocal(0); err != nil || byHand.State().VersionID != "" || byHand.State().SHA256 == st.SHA256 {
		t.Fatalf("hand-placed catalog: %+v %v", byHand.State(), err)
	}

	// Damage is refused and nothing is installed.
	if err := os.WriteFile(path, data[:len(data)/2], 0o644); err != nil {
		t.Fatal(err)
	}
	damaged := snapshot.NewManager(path, 0)
	if err := damaged.LoadLocal(0); err == nil || damaged.Index() != nil || damaged.State() != nil {
		t.Fatalf("a damaged file was loaded: %v", err)
	}
	missing := snapshot.NewManager(filepath.Join(t.TempDir(), "none.json"), 0)
	if err := missing.LoadLocal(0); err == nil || missing.Index() != nil {
		t.Fatalf("a missing file was loaded: %v", err)
	}

	// Expiry is measured from the file's modification time.
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	expired := snapshot.NewManager(path, 0)
	if err := expired.LoadLocal(48 * time.Hour); !errors.Is(err, snapshot.ErrExpired) || expired.Index() != nil {
		t.Fatalf("an expired file was loaded: %v", err)
	}
	if err := expired.LoadLocal(96 * time.Hour); err != nil {
		t.Fatalf("within the limit: %v", err)
	}
	if err := snapshot.NewManager(path, 0).LoadLocal(0); err != nil {
		t.Fatalf("no limit: %v", err)
	}
}

func TestReadersNeverSeeAHalfReplacedSnapshot(t *testing.T) {
	m, _ := newManager(t)
	a, b := pilot(t), variant(t, "fixture-2")
	if _, _, _, err := m.Apply(header(a, "sav_a", 1), a); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				ix := m.Index()
				if ix == nil || ix.Len() != 6 {
					t.Error("a reader saw an incomplete index")
					return
				}
				if _, ok := ix.ByICAO("VHHH"); !ok {
					t.Error("a reader saw an index without HKG")
					return
				}
			}
		}()
	}
	for i := range 30 {
		data := a
		if i%2 == 0 {
			data = b
		}
		if _, _, _, err := m.Apply(header(data, "sav", int64(i)), data); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
	if strings.TrimSpace(m.State().SHA256) == "" {
		t.Fatal("no state")
	}
}
