package artifacts_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kongken/mono/internal/filesrv/artifacts"
	"github.com/kongken/mono/internal/filesrv/files"
	"github.com/kongken/mono/internal/filesrv/testutil"
	"github.com/kongken/mono/internal/platform/blobstore"
)

const publisher = "release:platform-release"

// flaky wraps the in-memory object store so tests can take reads down as well as writes.
type flaky struct {
	*blobstore.Memory
	failGet bool
}

func (f *flaky) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if f.failGet {
		return nil, errors.New("S3 unavailable")
	}
	return f.Memory.Get(ctx, key)
}

type fixture struct {
	svc   *artifacts.Service
	blobs *flaky
	now   time.Time
	t     *testing.T
}

func newFixture(t *testing.T, cfg artifacts.Config) *fixture {
	t.Helper()
	db := testutil.DB(t)
	f := &fixture{blobs: &flaky{Memory: blobstore.NewMemory()}, now: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC), t: t}
	f.svc = artifacts.New(db, f.blobs, cfg)
	f.svc.SetClock(func() time.Time { return f.now })
	return f
}

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func pilot(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/airport_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// variant returns the catalog with another source version, so it is different bytes of a valid catalog.
func variant(t *testing.T, tag string) []byte {
	t.Helper()
	out := bytes.Replace(pilot(t), []byte(`"version": "fixture-1"`), []byte(`"version": "`+tag+`"`), 1)
	if bytes.Equal(out, pilot(t)) {
		t.Fatal("the fixture no longer carries the replaced version")
	}
	return out
}

func (f *fixture) publish(data []byte) (*artifacts.Version, bool) {
	f.t.Helper()
	v, created, err := f.svc.Publish(context.Background(), publisher, artifacts.TypeFlightAirportCatalog, int64(len(data)), sha(data), data)
	if err != nil {
		f.t.Fatalf("publish: %v", err)
	}
	return v, created
}

func (f *fixture) publishErr(data []byte, size int64, digest string) error {
	_, _, err := f.svc.Publish(context.Background(), publisher, artifacts.TypeFlightAirportCatalog, size, digest, data)
	return err
}

func (f *fixture) activate(id string) {
	f.t.Helper()
	if _, _, _, err := f.svc.Activate(context.Background(), publisher, artifacts.TypeFlightAirportCatalog, id, nil); err != nil {
		f.t.Fatalf("activate %s: %v", id, err)
	}
}

func (f *fixture) versions() ([]*artifacts.Version, artifacts.Pointer) {
	f.t.Helper()
	v, p, err := f.svc.List(context.Background(), artifacts.TypeFlightAirportCatalog, 50)
	if err != nil {
		f.t.Fatal(err)
	}
	return v, p
}

func TestPublishStoresAnImmutableVerifiedVersionWithItsMetadata(t *testing.T) {
	f := newFixture(t, artifacts.Config{})
	data := pilot(t)
	v, created := f.publish(data)
	if !created || v.Sequence != 1 || !artifacts.ValidVersionID(v.VersionID) || v.Active {
		t.Fatalf("version: %+v created=%v", v, created)
	}
	if v.SHA256 != sha(data) || v.SizeBytes != int64(len(data)) || v.Publisher != publisher {
		t.Fatalf("version facts: %+v", v)
	}
	if want := f.now.Add(artifacts.DefaultRetention); !v.RetainUntil.Equal(want) {
		t.Fatalf("retain_until %v, want %v", v.RetainUntil, want)
	}
	meta := v.FlightCatalog
	if meta == nil || meta.AirportCount != 6 || meta.SchemaVersion != 1 || meta.SourceName != "OurAirports" || meta.License != "Public Domain" {
		t.Fatalf("catalog metadata: %+v", meta)
	}
	if meta.SourceVersion == nil || *meta.SourceVersion != "fixture-1" || meta.SnapshotDate == nil || *meta.SnapshotDate != "2026-12-08" {
		t.Fatalf("source facts: %+v", meta)
	}
	// The JSON's own input hash is a different fact from the artifact's byte hash.
	if meta.InputSHA256 == v.SHA256 || meta.InputSHA256 != "41a8fccff1c976e973981846404c8df9ac1e4070a2d708d487960f6f1e3b8b2b" {
		t.Fatalf("input_sha256 %q vs artifact sha %q", meta.InputSHA256, v.SHA256)
	}
	// The object sits under the system prefix, apart from user files.
	keys := f.blobs.Keys()
	if len(keys) != 1 || !strings.HasPrefix(keys[0], artifacts.ObjectPrefix) {
		t.Fatalf("object keys: %v", keys)
	}
	// Publishing never activates.
	if _, p := f.versions(); p.ActiveVersionID != "" {
		t.Fatalf("pointer after publish: %+v", p)
	}
}

func TestUnknownProvenanceStaysNull(t *testing.T) {
	f := newFixture(t, artifacts.Config{})
	data := bytes.Replace(pilot(t), []byte(`"version": "fixture-1"`), []byte(`"version": null`), 1)
	data = bytes.Replace(data, []byte(`"retrieved_at": "2026-12-08"`), []byte(`"retrieved_at": null`), 1)
	v, _ := f.publish(data)
	if m := v.FlightCatalog; m.SourceVersion != nil || m.RetrievedAt != nil || m.SnapshotDate == nil {
		t.Fatalf("unknown facts must stay nil: %+v", m)
	}
}

func TestPublishingTheSameBytesAgainIsIdempotent(t *testing.T) {
	f := newFixture(t, artifacts.Config{})
	data := pilot(t)
	first, _ := f.publish(data)
	f.now = f.now.Add(10 * 24 * time.Hour)
	again, created := f.publish(data)
	if created || again.VersionID != first.VersionID || again.Sequence != first.Sequence {
		t.Fatalf("second publish: %+v created=%v", again, created)
	}
	// Retention is renewed from the new publication, never shortened.
	if want := f.now.Add(artifacts.DefaultRetention); !again.RetainUntil.Equal(want) {
		t.Fatalf("retention not renewed: %v want %v", again.RetainUntil, want)
	}
	if versions, _ := f.versions(); len(versions) != 1 || len(f.blobs.Keys()) != 1 {
		t.Fatalf("a repeat must not add a version or an object: %d versions, %v", len(versions), f.blobs.Keys())
	}
	other, created := f.publish(variant(t, "fixture-2"))
	if !created || other.Sequence != 2 {
		t.Fatalf("different bytes are a new version: %+v", other)
	}
}

func TestPublishRefusesBadBytesBeforeAnythingIsWritten(t *testing.T) {
	f := newFixture(t, artifacts.Config{MaxBytes: 1 << 20})
	good := pilot(t)
	flip := bytes.Clone(good)
	flip[len(flip)/2] ^= 0x01
	truncated := good[:len(good)/2]
	replace := func(old, new string) []byte {
		out := bytes.Replace(good, []byte(old), []byte(new), 1)
		if bytes.Equal(out, good) {
			t.Fatalf("fixture lacks %q", old)
		}
		return out
	}
	cases := []struct {
		name     string
		data     []byte
		size     int64
		digest   string
		content  bool
		checksum bool
	}{
		{"declared hash is wrong", good, int64(len(good)), sha([]byte("other")), false, true},
		{"declared size is wrong", good, int64(len(good)) - 1, sha(good), false, true},
		{"a flipped byte is not the declared content", flip, int64(len(good)), sha(good), false, true},
		{"truncated JSON", truncated, int64(len(truncated)), sha(truncated), true, false},
		{"not JSON", []byte("airport,iata\nHKG,Hong Kong\n"), 27, sha([]byte("airport,iata\nHKG,Hong Kong\n")), true, false},
		{"data after the document", append(bytes.Clone(good), []byte("\n{}")...), int64(len(good)) + 3, sha(append(bytes.Clone(good), []byte("\n{}")...)), true, false},
		{"another schema version", replace(`"schema_version": 1`, `"schema_version": 2`), 0, "", true, false},
		{"missing license", replace(`"license": "Public Domain"`, `"license": ""`), 0, "", true, false},
		{"missing source name", replace(`"name": "OurAirports"`, `"name": " "`), 0, "", true, false},
		{"bad input hash", replace(`"input_sha256": "41a8`, `"input_sha256": "ZZZZ`), 0, "", true, false},
		{"bad snapshot date", replace(`"snapshot_date": "2026-12-08"`, `"snapshot_date": "08/12/2026"`), 0, "", true, false},
		{"no airports", []byte(`{"schema_version":1,"source":{"name":"x","license":"y","input_sha256":"` + strings.Repeat("a", 64) + `"},"airports":[]}`), 0, "", true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			size, digest := c.size, c.digest
			if digest == "" {
				size, digest = int64(len(c.data)), sha(c.data)
			}
			err := f.publishErr(c.data, size, digest)
			var invalid *artifacts.InvalidContentError
			switch {
			case c.checksum && !errors.Is(err, artifacts.ErrChecksum):
				t.Fatalf("want a checksum refusal, got %v", err)
			case c.content && !errors.As(err, &invalid):
				t.Fatalf("want a content refusal, got %v", err)
			}
		})
	}
	// An oversized artifact is refused on its declared size.
	big := bytes.Repeat([]byte("x"), 2<<20)
	if err := f.publishErr(big, int64(len(big)), sha(big)); !errors.Is(err, artifacts.ErrInvalid) {
		t.Fatalf("oversized artifact: %v", err)
	}
	if err := f.publishErr(good, int64(len(good)), "not-a-hash"); !errors.Is(err, artifacts.ErrInvalid) {
		t.Fatalf("malformed digest: %v", err)
	}
	if _, _, err := f.svc.Publish(context.Background(), publisher, "user_photo", int64(len(good)), sha(good), good); !errors.Is(err, artifacts.ErrInvalid) {
		t.Fatalf("an unknown artifact type is refused: %v", err)
	}
	if versions, _ := f.versions(); len(versions) != 0 || len(f.blobs.Keys()) != 0 {
		t.Fatalf("nothing may be stored by a refused publication: %d versions, %v", len(versions), f.blobs.Keys())
	}
}

func TestAnUnavailableObjectStoreKeepsTheActiveVersionAndTheRetryCompletes(t *testing.T) {
	f := newFixture(t, artifacts.Config{})
	v1, _ := f.publish(pilot(t))
	f.activate(v1.VersionID)

	f.blobs.FailPut(true)
	next := variant(t, "fixture-2")
	if err := f.publishErr(next, int64(len(next)), sha(next)); !errors.Is(err, artifacts.ErrUnavailable) {
		t.Fatalf("publish during an outage: %v", err)
	}
	versions, ptr := f.versions()
	if len(versions) != 1 || ptr.ActiveVersionID != v1.VersionID {
		t.Fatalf("the outage changed what is visible: %d versions, %+v", len(versions), ptr)
	}
	// The active version still reads while writes fail, and while the store is down for reads too.
	if _, data, err := f.svc.Read(context.Background(), artifacts.TypeFlightAirportCatalog, ""); err != nil || !bytes.Equal(data, pilot(t)) {
		t.Fatalf("read of the active version: %v", err)
	}
	f.blobs.failGet = true
	if _, _, err := f.svc.Read(context.Background(), artifacts.TypeFlightAirportCatalog, ""); !errors.Is(err, artifacts.ErrUnavailable) {
		t.Fatalf("read during an outage: %v", err)
	}
	if _, p := f.versions(); p.ActiveVersionID != v1.VersionID {
		t.Fatal("a read outage must not move the pointer")
	}
	f.blobs.failGet = false

	f.blobs.FailPut(false)
	v2, created := f.publish(next)
	if !created || v2.Sequence != 2 {
		t.Fatalf("retry: %+v created=%v", v2, created)
	}
	if _, p := f.versions(); p.ActiveVersionID != v1.VersionID {
		t.Fatalf("the retry activated by itself: %+v", p)
	}
}

func TestActivateIsIdempotentGuardedAndRecorded(t *testing.T) {
	f := newFixture(t, artifacts.Config{})
	ctx := context.Background()
	v1, _ := f.publish(pilot(t))
	v2, _ := f.publish(variant(t, "fixture-2"))
	typ := artifacts.TypeFlightAirportCatalog

	empty := ""
	if _, _, _, err := f.svc.Activate(ctx, publisher, typ, v1.VersionID, &v2.VersionID); !errors.Is(err, artifacts.ErrPrecondition) {
		t.Fatalf("a stale expectation must be refused: %v", err)
	}
	got, prev, changed, err := f.svc.Activate(ctx, publisher, typ, v1.VersionID, &empty)
	if err != nil || !changed || prev != "" || !got.Active {
		t.Fatalf("first activation: %+v %q %v %v", got, prev, changed, err)
	}
	if _, _, changed, err = f.svc.Activate(ctx, publisher, typ, v1.VersionID, nil); err != nil || changed {
		t.Fatalf("repeating an activation must be a no-op: %v %v", changed, err)
	}
	got, prev, changed, err = f.svc.Activate(ctx, publisher, typ, v2.VersionID, &v1.VersionID)
	if err != nil || !changed || prev != v1.VersionID || !got.Active {
		t.Fatalf("second activation: %+v %q %v %v", got, prev, changed, err)
	}
	if _, _, _, err = f.svc.Activate(ctx, publisher, typ, "sav_00000000000000000000000000", nil); !errors.Is(err, artifacts.ErrNotFound) {
		t.Fatalf("unknown version: %v", err)
	}
	if _, _, _, err = f.svc.Activate(ctx, publisher, typ, "", nil); !errors.Is(err, artifacts.ErrInvalid) {
		t.Fatalf("empty version: %v", err)
	}
	events, err := f.svc.Events(ctx, typ)
	if err != nil {
		t.Fatal(err)
	}
	var seq []string
	for _, e := range events {
		seq = append(seq, e.Action+":"+e.Actor)
	}
	// 2 publications, 2 real activations; the no-op and the refusals are not history.
	if got := strings.Join(seq, ","); got != "publish:"+publisher+",publish:"+publisher+",activate:"+publisher+",activate:"+publisher {
		t.Fatalf("history: %s", got)
	}
}

func TestRollbackMovesThePointerWithoutTouchingObjects(t *testing.T) {
	f := newFixture(t, artifacts.Config{})
	ctx := context.Background()
	typ := artifacts.TypeFlightAirportCatalog
	v1, _ := f.publish(pilot(t))
	v2, _ := f.publish(variant(t, "fixture-2"))
	if _, _, _, err := f.svc.Rollback(ctx, publisher, typ, "", nil); !errors.Is(err, artifacts.ErrPrecondition) {
		t.Fatalf("rollback with nothing active: %v", err)
	}
	f.activate(v1.VersionID)
	f.activate(v2.VersionID)
	keys := f.blobs.Keys()

	got, prev, changed, err := f.svc.Rollback(ctx, publisher, typ, "", nil)
	if err != nil || !changed || got.VersionID != v1.VersionID || prev != v2.VersionID {
		t.Fatalf("rollback to the previous version: %+v %q %v %v", got, prev, changed, err)
	}
	if _, data, err := f.svc.Read(ctx, typ, ""); err != nil || !bytes.Equal(data, pilot(t)) {
		t.Fatalf("the active bytes after a rollback: %v", err)
	}
	if after := f.blobs.Keys(); strings.Join(after, ",") != strings.Join(keys, ",") || len(f.blobs.Deleted()) != 0 {
		t.Fatalf("a rollback must not delete or re-create objects: %v deleted %v", after, f.blobs.Deleted())
	}
	// Rolling back again goes forward to where it came from; an explicit target works too.
	got, _, changed, err = f.svc.Rollback(ctx, publisher, typ, "", nil)
	if err != nil || !changed || got.VersionID != v2.VersionID {
		t.Fatalf("second rollback: %+v %v %v", got, changed, err)
	}
	got, _, changed, err = f.svc.Rollback(ctx, publisher, typ, v1.VersionID, &v2.VersionID)
	if err != nil || !changed || got.VersionID != v1.VersionID {
		t.Fatalf("explicit rollback: %+v %v %v", got, changed, err)
	}
	events, _ := f.svc.Events(ctx, typ)
	if last := events[len(events)-1]; last.Action != "rollback" || last.VersionID != v1.VersionID || last.FromVersionID != v2.VersionID {
		t.Fatalf("rollback history: %+v", last)
	}
}

func TestRetentionKeepsActiveAndTheNewestVersionsAndRefusesExpiredTargets(t *testing.T) {
	f := newFixture(t, artifacts.Config{Retention: 24 * time.Hour, KeepVersions: 2})
	ctx := context.Background()
	typ := artifacts.TypeFlightAirportCatalog
	var ids []string
	for i, tag := range []string{"va", "vb", "vc", "vd"} {
		v, _ := f.publish(variant(t, tag))
		ids = append(ids, v.VersionID)
		f.now = f.now.Add(time.Hour)
		_ = i
	}
	f.activate(ids[0]) // the oldest version is the active one

	// Inside the retention nothing is purged.
	if err := f.svc.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.versions(); len(v) != 4 {
		t.Fatalf("nothing is expired yet: %d versions", len(v))
	}

	f.now = f.now.Add(48 * time.Hour) // every version is past its retention
	// The two newest verified versions are kept regardless of age, so they remain valid rollback targets.
	if _, _, err := f.svc.Read(ctx, typ, ids[3]); err != nil {
		t.Fatalf("a newest version is retained regardless of age: %v", err)
	}
	// ids[1] is expired and not among the newest two: it cannot be a rollback target any more.
	if _, _, _, err := f.svc.Rollback(ctx, publisher, typ, ids[1], nil); !errors.Is(err, artifacts.ErrPrecondition) {
		t.Fatalf("an expired version as rollback target: %v", err)
	}
	if _, _, err := f.svc.Read(ctx, typ, ids[1]); !errors.Is(err, artifacts.ErrPrecondition) {
		t.Fatalf("an expired version is not served: %v", err)
	}

	// S3 cannot delete: every row and object stays, and the next pass retries.
	f.blobs.FailDelete(true)
	if err := f.svc.Maintain(ctx); err == nil {
		t.Fatal("a failed object delete must be reported")
	}
	f.blobs.FailDelete(false)
	if keys := f.blobs.Keys(); len(keys) != 4 {
		t.Fatalf("a failed purge must not lose an object: %v", keys)
	}
	if err := f.svc.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	versions, ptr := f.versions()
	var left []string
	for _, v := range versions {
		left = append(left, v.VersionID)
	}
	// Active (ids[0]) and the newest two (ids[3], ids[2]) survive; only ids[1] is gone.
	if strings.Join(left, ",") != ids[3]+","+ids[2]+","+ids[0] || ptr.ActiveVersionID != ids[0] {
		t.Fatalf("after the purge: %v pointer %+v", left, ptr)
	}
	if keys := f.blobs.Keys(); len(keys) != 3 {
		t.Fatalf("objects after the purge: %v", keys)
	}
	// The active version is never purged, however old.
	f.now = f.now.Add(365 * 24 * time.Hour)
	if err := f.svc.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if _, data, err := f.svc.Read(ctx, typ, ""); err != nil || !bytes.Equal(data, variant(t, "va")) {
		t.Fatalf("the active version must survive: %v", err)
	}
}

func TestStoredBytesAreCheckedAgainstTheRecordedHashBeforeTheyAreServed(t *testing.T) {
	f := newFixture(t, artifacts.Config{})
	ctx := context.Background()
	v, _ := f.publish(pilot(t))
	f.activate(v.VersionID)
	key := f.blobs.Keys()[0]

	// A flipped byte of the same length.
	bad := pilot(t)
	bad[len(bad)/3] ^= 0x01
	_ = f.blobs.Put(ctx, key, bytes.NewReader(bad), int64(len(bad)), "application/json")
	if _, _, err := f.svc.Read(ctx, artifacts.TypeFlightAirportCatalog, ""); !errors.Is(err, artifacts.ErrCorrupt) {
		t.Fatalf("corrupted bytes were served: %v", err)
	}
	// A truncated object.
	short := pilot(t)[:100]
	_ = f.blobs.Put(ctx, key, bytes.NewReader(short), int64(len(short)), "application/json")
	if _, _, err := f.svc.Read(ctx, artifacts.TypeFlightAirportCatalog, ""); !errors.Is(err, artifacts.ErrCorrupt) {
		t.Fatalf("a truncated object was served: %v", err)
	}
	// A missing object.
	_ = f.blobs.Delete(ctx, key)
	if _, _, err := f.svc.Read(ctx, artifacts.TypeFlightAirportCatalog, ""); !errors.Is(err, artifacts.ErrCorrupt) {
		t.Fatalf("a missing object: %v", err)
	}
}

func TestSystemArtifactsAreInvisibleToTheUserAttachmentModel(t *testing.T) {
	db := testutil.DB(t)
	blobs := blobstore.NewMemory()
	svc := artifacts.New(db, blobs, artifacts.Config{})
	cfg := files.Config{}
	userFiles := files.New(db, blobs, cfg)
	ctx := context.Background()
	data := pilot(t)
	v, _, err := svc.Publish(ctx, publisher, artifacts.TypeFlightAirportCatalog, int64(len(data)), sha(data), data)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = svc.Activate(ctx, publisher, artifacts.TypeFlightAirportCatalog, v.VersionID, nil); err != nil {
		t.Fatal(err)
	}
	// No file row, claim or cleanup-queue row exists for it, so nothing keyed on an owner or a claim can reach it.
	if n, _ := db.File.Query().Count(ctx); n != 0 {
		t.Fatalf("a system artifact created %d file rows", n)
	}
	if n, _ := db.FileClaim.Query().Count(ctx); n != 0 {
		t.Fatalf("a system artifact created %d claims", n)
	}
	if n, _ := db.FileCleanupObject.Query().Count(ctx); n != 0 {
		t.Fatalf("a system artifact queued %d cleanup objects", n)
	}
	// Account deletion, the claim reaper and the cleanup queue run over user files only.
	for _, user := range []string{"u1", "release:platform-release", ""} {
		if n, err := userFiles.DeleteAccountData(ctx, user); user != "" && (err != nil || n != 0) {
			t.Fatalf("account deletion of %q: %d %v", user, n, err)
		}
	}
	if err := userFiles.Reap(ctx); err != nil {
		t.Fatal(err)
	}
	if err := userFiles.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if _, got, err := svc.Read(ctx, artifacts.TypeFlightAirportCatalog, ""); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("the system artifact did not survive the user-file maintenance: %v", err)
	}
	if len(blobs.Deleted()) != 0 {
		t.Fatalf("user-file maintenance deleted objects: %v", blobs.Deleted())
	}
}
