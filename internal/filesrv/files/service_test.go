package files_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kongken/mono/internal/filesrv/ent"
	"github.com/kongken/mono/internal/filesrv/ent/file"
	"github.com/kongken/mono/internal/filesrv/files"
	"github.com/kongken/mono/internal/filesrv/testutil"
	"github.com/kongken/mono/internal/platform/blobstore"
)

type fixture struct {
	t     *testing.T
	svc   *files.Service
	db    *ent.Client
	blobs *blobstore.Memory
	now   time.Time
}

func newFixture(t *testing.T, policies files.Policies) *fixture {
	t.Helper()
	f := &fixture{t: t, db: testutil.DB(t), blobs: blobstore.NewMemory(), now: time.Now().UTC().Truncate(time.Second)}
	f.svc = files.New(f.db, f.blobs, files.Config{Policies: policies, MaxConcurrent: 2})
	f.svc.SetClock(func() time.Time { return f.now })
	return f
}

func (f *fixture) advance(d time.Duration) { f.now = f.now.Add(d) }

func photo(t *testing.T, w, h int, trailer string) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	b.WriteString(trailer)
	return b.Bytes()
}

// upload runs Prepare and the browser's PUT, returning the reservation.
func (f *fixture) upload(owner, ns, key string, data []byte, mime string) *files.Upload {
	f.t.Helper()
	up, err := f.svc.PrepareUpload(context.Background(), files.UploadRequest{Owner: owner, Namespace: ns, Filename: "holiday.png", ContentType: mime, SizeBytes: int64(len(data)), IdempotencyKey: key})
	if err != nil {
		f.t.Fatalf("prepare: %v", err)
	}
	if err = f.blobs.PutURL(up.URL, data, mime); err != nil {
		f.t.Fatal(err)
	}
	return up
}

func (f *fixture) row(ref string) *ent.File {
	f.t.Helper()
	row, err := f.db.File.Query().Where(file.FileRef(ref)).Only(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return row
}

func (f *fixture) queued() map[string]time.Time {
	f.t.Helper()
	rows, err := f.db.FileCleanupObject.Query().All(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[string]time.Time{}
	for _, r := range rows {
		out[r.ObjectKey] = r.DeleteAfter
	}
	return out
}

func TestPrepareIsIdempotentAndRejectsReusedKeys(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	req := files.UploadRequest{Owner: "u1", Namespace: "tripmap", Filename: "a.png", ContentType: "image/png", SizeBytes: 100, IdempotencyKey: "upload-0001"}
	first, err := f.svc.PrepareUpload(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !files.ValidRef(first.File.Ref) || first.URL == "" || !strings.HasPrefix(strings.TrimPrefix(first.URL, "mem://put/"), files.StagingPrefix) || first.File.State != "pending" {
		t.Fatalf("unexpected reservation %+v", first)
	}
	again, err := f.svc.PrepareUpload(ctx, req)
	if err != nil || again.File.Ref != first.File.Ref || again.URL != first.URL {
		t.Fatalf("retry must return the same reservation: %+v %v", again, err)
	}
	other := req
	other.SizeBytes = 101
	if _, err = f.svc.PrepareUpload(ctx, other); !errors.Is(err, files.ErrConflict) {
		t.Fatalf("a reused key with other content must conflict, got %v", err)
	}
	// The same key belongs to another owner and namespace independently.
	req.Owner = "u2"
	if second, err := f.svc.PrepareUpload(ctx, req); err != nil || second.File.Ref == first.File.Ref {
		t.Fatalf("keys are scoped per owner: %+v %v", second, err)
	}
	f.advance(11 * time.Minute)
	req.Owner = "u1"
	if _, err = f.svc.PrepareUpload(ctx, req); !errors.Is(err, files.ErrExpired) {
		t.Fatalf("an expired reservation must not be re-signed, got %v", err)
	}
}

func TestPrepareValidatesAgainstNamespacePolicy(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	ok := files.UploadRequest{Owner: "u1", Namespace: "timeline", Filename: "a.pdf", ContentType: "application/pdf", SizeBytes: 10, IdempotencyKey: "valid-key-1"}
	if _, err := f.svc.PrepareUpload(ctx, ok); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*files.UploadRequest){
		"unknown namespace": func(r *files.UploadRequest) { r.Namespace = "unknown" },
		"gif":               func(r *files.UploadRequest) { r.ContentType = "image/gif" },
		"zero size":         func(r *files.UploadRequest) { r.SizeBytes = 0 },
		"over the limit":    func(r *files.UploadRequest) { r.SizeBytes = 10<<20 + 1 },
		"path in filename":  func(r *files.UploadRequest) { r.Filename = "../a.pdf" },
		"empty filename":    func(r *files.UploadRequest) { r.Filename = "" },
		"short key":         func(r *files.UploadRequest) { r.IdempotencyKey = "k" },
		"no owner":          func(r *files.UploadRequest) { r.Owner = "" },
	}
	for name, mutate := range cases {
		r := ok
		r.IdempotencyKey = "valid-key-2"
		mutate(&r)
		if _, err := f.svc.PrepareUpload(ctx, r); !errors.Is(err, files.ErrInvalid) {
			t.Fatalf("%s accepted: %v", name, err)
		}
	}
}

func TestPrepareRateLimitIsPerUserAndNamespace(t *testing.T) {
	policies, err := files.DefaultPolicies().WithOverrides(map[string]files.Override{"tripmap": {IssueLimitPerHour: 2}})
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, policies)
	ctx := context.Background()
	prepare := func(owner, ns, key string) error {
		_, err := f.svc.PrepareUpload(ctx, files.UploadRequest{Owner: owner, Namespace: ns, Filename: "a.png", ContentType: "image/png", SizeBytes: 5, IdempotencyKey: key})
		return err
	}
	for _, key := range []string{"limit-key-1", "limit-key-2"} {
		if err := prepare("u1", "tripmap", key); err != nil {
			t.Fatal(err)
		}
	}
	if err := prepare("u1", "tripmap", "limit-key-1"); err != nil {
		t.Fatalf("a retry is not a new reservation: %v", err)
	}
	if err := prepare("u1", "tripmap", "limit-key-3"); !errors.Is(err, files.ErrRateLimited) {
		t.Fatalf("third reservation within the hour must be limited, got %v", err)
	}
	if err := prepare("u2", "tripmap", "limit-key-3"); err != nil {
		t.Fatalf("another user is unaffected: %v", err)
	}
	if err := prepare("u1", "timeline", "limit-key-3"); err != nil {
		t.Fatalf("another namespace is unaffected: %v", err)
	}
	f.advance(61 * time.Minute)
	if err := prepare("u1", "tripmap", "limit-key-4"); err != nil {
		t.Fatalf("the window slides: %v", err)
	}
}

func TestCompleteWritesCanonicalObjectsAndClaimsAtomically(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	data := photo(t, 600, 300, "private GPS metadata")
	up := f.upload("u1", "tripmap", "complete-key-1", data, "image/png")
	staging := f.row(up.File.Ref)

	info, err := f.svc.CompleteUpload(ctx, "u1", up.File.Ref, "tripmap", "med_a")
	if err != nil {
		t.Fatal(err)
	}
	if info.State != "ready" || info.ContentType != "image/jpeg" || info.Filename != "holiday.jpg" || info.Width != 600 || info.Height != 300 || !info.HasThumbnail || len(info.SHA256) != 64 {
		t.Fatalf("unexpected canonical file %+v", info)
	}
	row := f.row(up.File.Ref)
	full, ctype, ok := f.blobs.Object(row.ObjectKey)
	if !ok || ctype != "image/jpeg" || bytes.Contains(full, []byte("private GPS")) || int64(len(full)) != info.SizeBytes {
		t.Fatalf("canonical object wrong: ok=%v type=%s", ok, ctype)
	}
	if _, _, ok = f.blobs.Object(row.ThumbnailKey); !ok {
		t.Fatal("thumbnail missing")
	}
	if staging.ObjectKey == staging.UploadKey || !strings.HasPrefix(row.ObjectKey, files.FilesPrefix) || !strings.HasPrefix(row.ThumbnailKey, files.ThumbnailPrefix) {
		t.Fatal("canonical keys must be separate random keys")
	}
	if n := f.db.FileClaim.Query().CountX(ctx); n != 1 {
		t.Fatalf("claim count %d", n)
	}
	// The signed upload URL must not be able to rewrite what was confirmed.
	_ = f.blobs.PutURL("mem://put/"+row.UploadKey, []byte("tampered"), "image/png")
	if got, _, _ := f.blobs.Object(row.ObjectKey); !bytes.Equal(got, full) {
		t.Fatal("replaying the upload URL changed the canonical object")
	}
	// The staging key is queued for deletion once its signed URL has expired.
	due, queued := f.queued()[row.UploadKey]
	if !queued || !due.After(f.now) {
		t.Fatalf("staging key must be queued for after the upload window, got %v %v", queued, due)
	}

	// Repeating is safe and does not decode again: the stored object is untouched.
	again, err := f.svc.CompleteUpload(ctx, "u1", up.File.Ref, "tripmap", "med_a")
	if err != nil || again.SHA256 != info.SHA256 {
		t.Fatalf("repeat: %+v %v", again, err)
	}
	if n := f.db.FileClaim.Query().CountX(ctx); n != 1 {
		t.Fatalf("a repeat must not add a claim, have %d", n)
	}
	// A second consumer adds its own claim to the same file.
	if _, err = f.svc.CompleteUpload(ctx, "u1", up.File.Ref, "tripmap", "med_b"); err != nil {
		t.Fatal(err)
	}
	if n := f.db.FileClaim.Query().CountX(ctx); n != 2 {
		t.Fatalf("claim count %d", n)
	}
	// Only the owner may confirm.
	if _, err = f.svc.CompleteUpload(ctx, "u2", up.File.Ref, "tripmap", "med_x"); !errors.Is(err, files.ErrNotFound) {
		t.Fatalf("foreign owner got %v", err)
	}
}

func TestCompleteRejectsBadContentAndLeavesNoReadyFile(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	prepare := func(key string, size int, mime string) *files.Upload {
		up, err := f.svc.PrepareUpload(ctx, files.UploadRequest{Owner: "u1", Namespace: "timeline", Filename: "x.png", ContentType: mime, SizeBytes: int64(size), IdempotencyKey: key})
		if err != nil {
			t.Fatal(err)
		}
		return up
	}
	good := photo(t, 8, 8, "")

	missing := prepare("never-uploaded-1", len(good), "image/png")
	if _, err := f.svc.CompleteUpload(ctx, "u1", missing.File.Ref, "timeline", "med_1"); !errors.Is(err, files.ErrNotUploaded) {
		t.Fatalf("missing upload got %v", err)
	}
	short := prepare("short-upload-01", len(good)+5, "image/png")
	_ = f.blobs.PutURL(short.URL, good, "image/png")
	if _, err := f.svc.CompleteUpload(ctx, "u1", short.File.Ref, "timeline", "med_2"); !errors.Is(err, files.ErrInvalid) {
		t.Fatalf("size mismatch got %v", err)
	}
	spoof := prepare("spoofed-upload1", len(good), "image/jpeg")
	_ = f.blobs.PutURL(spoof.URL, good, "image/jpeg")
	if _, err := f.svc.CompleteUpload(ctx, "u1", spoof.File.Ref, "timeline", "med_3"); !errors.Is(err, files.ErrInvalid) {
		t.Fatalf("a PNG declared as JPEG got %v", err)
	}
	html := []byte("<script>alert(1)</script>")
	script := prepare("html-upload-001", len(html), "image/png")
	_ = f.blobs.PutURL(script.URL, html, "image/png")
	if _, err := f.svc.CompleteUpload(ctx, "u1", script.File.Ref, "timeline", "med_4"); !errors.Is(err, files.ErrInvalid) {
		t.Fatalf("html accepted: %v", err)
	}
	big := photo(t, 9000, 4, "") // beyond the 8000 px side limit
	wide := prepare("too-wide-image1", len(big), "image/png")
	_ = f.blobs.PutURL(wide.URL, big, "image/png")
	if _, err := f.svc.CompleteUpload(ctx, "u1", wide.File.Ref, "timeline", "med_5"); !errors.Is(err, files.ErrInvalid) {
		t.Fatalf("oversized dimensions accepted: %v", err)
	}
	if n := f.db.File.Query().Where(file.StateEQ(file.StateReady)).CountX(ctx); n != 0 {
		t.Fatalf("%d files became ready", n)
	}
	if n := f.db.FileClaim.Query().CountX(ctx); n != 0 {
		t.Fatalf("%d claims created for rejected uploads", n)
	}
	f.advance(11 * time.Minute)
	late := prepare("late-confirm-001", len(good), "image/png")
	_ = f.blobs.PutURL(late.URL, good, "image/png")
	f.advance(11 * time.Minute)
	if _, err := f.svc.CompleteUpload(ctx, "u1", late.File.Ref, "timeline", "med_6"); !errors.Is(err, files.ErrExpired) {
		t.Fatalf("a confirmation after the window got %v", err)
	}
}

func TestPDFIsStoredWithoutThumbnail(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	pdf := []byte("%PDF-1.4\n1 0 obj<<>>endobj\n%%EOF")
	up, err := f.svc.PrepareUpload(ctx, files.UploadRequest{Owner: "u1", Namespace: "timeline", Filename: "ticket.pdf", ContentType: "application/pdf", SizeBytes: int64(len(pdf)), IdempotencyKey: "pdf-upload-001"})
	if err != nil {
		t.Fatal(err)
	}
	_ = f.blobs.PutURL(up.URL, pdf, "application/pdf")
	info, err := f.svc.CompleteUpload(ctx, "u1", up.File.Ref, "timeline", "med_pdf")
	if err != nil || info.HasThumbnail || info.ContentType != "application/pdf" || info.Filename != "ticket.pdf" {
		t.Fatalf("%+v %v", info, err)
	}
	if _, err = f.svc.IssueDownload(ctx, "u1", up.File.Ref, files.VariantThumbnail); !errors.Is(err, files.ErrInvalid) {
		t.Fatalf("a PDF has no thumbnail: %v", err)
	}
}

func TestDownloadChecksOwnershipAndReadiness(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	up := f.upload("u1", "tripmap", "download-key-1", photo(t, 100, 100, ""), "image/png")
	if _, err := f.svc.IssueDownload(ctx, "u1", up.File.Ref, files.VariantOriginal); !errors.Is(err, files.ErrNotFound) {
		t.Fatalf("a pending file must not download: %v", err)
	}
	if _, err := f.svc.CompleteUpload(ctx, "u1", up.File.Ref, "tripmap", "med_dl"); err != nil {
		t.Fatal(err)
	}
	row := f.row(up.File.Ref)
	d, err := f.svc.IssueDownload(ctx, "u1", up.File.Ref, files.VariantOriginal)
	if err != nil || d.URL != "mem://get/"+row.ObjectKey || d.ContentType != "image/jpeg" || d.Filename != "holiday.jpg" || !d.ExpiresAt.Equal(f.now.Add(5*time.Minute)) {
		t.Fatalf("%+v %v", d, err)
	}
	thumb, err := f.svc.IssueDownload(ctx, "u1", up.File.Ref, files.VariantThumbnail)
	if err != nil || thumb.URL != "mem://get/"+row.ThumbnailKey {
		t.Fatalf("%+v %v", thumb, err)
	}
	if _, err = f.svc.IssueDownload(ctx, "u2", up.File.Ref, files.VariantOriginal); !errors.Is(err, files.ErrNotFound) {
		t.Fatalf("another user must not download: %v", err)
	}
	// The authorized path (owner "") is for the BFF after a business check.
	if _, err = f.svc.IssueDownload(ctx, "", up.File.Ref, files.VariantOriginal); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.IssueDownload(ctx, "", "fil_00000000000000000000000000", files.VariantOriginal); !errors.Is(err, files.ErrNotFound) {
		t.Fatalf("unknown ref: %v", err)
	}
}

func TestLastClaimReleaseDeletesFileAndQueuesEveryKey(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	up := f.upload("u1", "tripmap", "release-key-01", photo(t, 100, 100, ""), "image/png")
	ref := up.File.Ref
	for _, c := range []string{"med_a", "med_b"} {
		if _, err := f.svc.CompleteUpload(ctx, "u1", ref, "tripmap", c); err != nil {
			t.Fatal(err)
		}
	}
	row := f.row(ref)
	gone, err := f.svc.ReleaseClaim(ctx, files.Claim{FileRef: ref, Consumer: "tripmap", ConsumerRef: "med_a"})
	if err != nil || gone {
		t.Fatalf("one claim left: gone=%v err=%v", gone, err)
	}
	if f.row(ref).State != file.StateReady {
		t.Fatal("the file must survive while a claim remains")
	}
	if _, err = f.svc.IssueDownload(ctx, "u1", ref, files.VariantOriginal); err != nil {
		t.Fatalf("still downloadable: %v", err)
	}
	gone, err = f.svc.ReleaseClaim(ctx, files.Claim{FileRef: ref, Consumer: "tripmap", ConsumerRef: "med_b"})
	if err != nil || !gone {
		t.Fatalf("last release must delete: gone=%v err=%v", gone, err)
	}
	if f.row(ref).State != file.StateDeleting {
		t.Fatal("file not marked deleting")
	}
	q := f.queued()
	for _, key := range []string{row.ObjectKey, row.ThumbnailKey, row.UploadKey} {
		if _, ok := q[key]; !ok {
			t.Fatalf("key %s not queued", key)
		}
	}
	if _, err = f.svc.IssueDownload(ctx, "u1", ref, files.VariantOriginal); !errors.Is(err, files.ErrNotFound) {
		t.Fatalf("a deleting file must not download: %v", err)
	}
	// Releasing again, or an unknown file or claim, is a successful no-op.
	for _, c := range []files.Claim{
		{FileRef: ref, Consumer: "tripmap", ConsumerRef: "med_b"},
		{FileRef: "fil_00000000000000000000000000", Consumer: "tripmap", ConsumerRef: "med_z"},
	} {
		if gone, err = f.svc.ReleaseClaim(ctx, c); err != nil || gone {
			t.Fatalf("idempotent release: gone=%v err=%v", gone, err)
		}
	}
	if err = f.svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	// The signed PUT is valid for a few more minutes: its staging key is deleted
	// only after it has expired.
	if keys := f.blobs.Keys(); len(keys) != 1 || keys[0] != row.UploadKey {
		t.Fatalf("only the staging object may remain until its URL expired: %v", keys)
	}
	f.advance(11 * time.Minute)
	if err = f.svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if keys := f.blobs.Keys(); len(keys) != 0 {
		t.Fatalf("objects left in the store: %v", keys)
	}
	if n := f.db.FileCleanupObject.Query().CountX(ctx); n != 0 {
		t.Fatalf("%d queue rows left after a successful drain", n)
	}
}

func TestBatchReleaseOnlyDeletesFilesWithoutClaims(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	a := f.upload("u1", "timeline", "batch-key-aaa1", photo(t, 20, 20, ""), "image/png")
	b := f.upload("u1", "timeline", "batch-key-bbb1", photo(t, 20, 20, "x"), "image/png")
	for _, c := range []struct{ ref, consumer string }{{a.File.Ref, "med_a"}, {b.File.Ref, "med_b"}, {b.File.Ref, "med_b2"}} {
		if _, err := f.svc.CompleteUpload(ctx, "u1", c.ref, "timeline", c.consumer); err != nil {
			t.Fatal(err)
		}
	}
	n, err := f.svc.BatchReleaseClaims(ctx, []files.Claim{
		{FileRef: a.File.Ref, Consumer: "timeline", ConsumerRef: "med_a"},
		{FileRef: b.File.Ref, Consumer: "timeline", ConsumerRef: "med_b"},
	})
	if err != nil || n != 1 {
		t.Fatalf("deleted %d, err %v", n, err)
	}
	if f.row(a.File.Ref).State != file.StateDeleting || f.row(b.File.Ref).State != file.StateReady {
		t.Fatal("wrong files deleted")
	}
}

func TestAbortRemovesOnlyUnconfirmedReservations(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	pending := f.upload("u1", "tripmap", "abort-pending-1", photo(t, 20, 20, ""), "image/png")
	ready := f.upload("u1", "tripmap", "abort-ready-001", photo(t, 20, 20, "y"), "image/png")
	if _, err := f.svc.CompleteUpload(ctx, "u1", ready.File.Ref, "tripmap", "med_r"); err != nil {
		t.Fatal(err)
	}
	pendingRow := f.row(pending.File.Ref)
	if err := f.svc.AbortUpload(ctx, "u2", pending.File.Ref); err != nil {
		t.Fatal(err)
	}
	if f.db.File.Query().Where(file.FileRef(pending.File.Ref)).ExistX(ctx) == false {
		t.Fatal("another user aborted a reservation")
	}
	if err := f.svc.AbortUpload(ctx, "u1", pending.File.Ref); err != nil {
		t.Fatal(err)
	}
	if f.db.File.Query().Where(file.FileRef(pending.File.Ref)).ExistX(ctx) {
		t.Fatal("pending reservation kept")
	}
	if f.blobs.Has(pendingRow.UploadKey) {
		t.Fatal("the staging upload must be deleted right away")
	}
	if due := f.queued()[pendingRow.UploadKey]; !due.After(f.now.Add(23 * time.Hour)) {
		t.Fatalf("a still-valid staging key is deleted again about a day later, due %v", due)
	}
	if err := f.svc.AbortUpload(ctx, "u1", ready.File.Ref); err != nil {
		t.Fatal(err)
	}
	if f.row(ready.File.Ref).State != file.StateReady {
		t.Fatal("abort removed a confirmed file")
	}
	// The same key can be reserved again after an abort.
	if _, err := f.svc.PrepareUpload(ctx, files.UploadRequest{Owner: "u1", Namespace: "tripmap", Filename: "holiday.png", ContentType: "image/png", SizeBytes: pendingRow.SizeBytes, IdempotencyKey: "abort-pending-1"}); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteAccountDataRemovesOnlyThatOwnersFiles(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	mine := f.upload("u1", "tripmap", "account-mine-01", photo(t, 30, 30, ""), "image/png")
	minePending := f.upload("u1", "timeline", "account-mine-02", photo(t, 30, 30, "z"), "image/png")
	theirs := f.upload("u2", "tripmap", "account-their-1", photo(t, 30, 30, "t"), "image/png")
	for _, c := range []struct{ owner, ref string }{{"u1", mine.File.Ref}, {"u2", theirs.File.Ref}} {
		if _, err := f.svc.CompleteUpload(ctx, c.owner, c.ref, "tripmap", "med_"+c.owner); err != nil {
			t.Fatal(err)
		}
	}
	mineRow, pendingRow, theirRow := f.row(mine.File.Ref), f.row(minePending.File.Ref), f.row(theirs.File.Ref)

	n, err := f.svc.DeleteAccountData(ctx, "u1")
	if err != nil || n != 2 {
		t.Fatalf("deleted %d, err %v", n, err)
	}
	if f.db.File.Query().Where(file.OwnerID("u1")).ExistX(ctx) {
		t.Fatal("u1 still has files")
	}
	if !f.db.File.Query().Where(file.OwnerID("u2")).ExistX(ctx) {
		t.Fatal("another account's file was removed")
	}
	if f.blobs.Has(pendingRow.UploadKey) {
		t.Fatal("an unfinished upload's staging object must be deleted at once")
	}
	q := f.queued()
	for _, key := range []string{mineRow.ObjectKey, mineRow.ThumbnailKey, pendingRow.ObjectKey, pendingRow.ThumbnailKey, pendingRow.UploadKey} {
		if _, ok := q[key]; !ok {
			t.Fatalf("key %s not queued", key)
		}
	}
	if _, ok := q[theirRow.ObjectKey]; ok {
		t.Fatal("another account's object was queued")
	}
	if due := q[pendingRow.UploadKey]; !due.After(f.now.Add(23 * time.Hour)) {
		t.Fatalf("a still-valid staging key must be deleted again later, due %v", due)
	}
	// A replayed signed PUT after deletion recreates the staging object; the
	// delayed queue entry removes it.
	_ = f.blobs.PutURL("mem://put/"+pendingRow.UploadKey, []byte("replayed"), "image/png")
	if err = f.svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if !f.blobs.Has(pendingRow.UploadKey) {
		t.Fatal("the replayed object is only removed when its delayed deletion is due")
	}
	f.advance(25 * time.Hour)
	if err = f.svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if f.blobs.Has(pendingRow.UploadKey) || f.blobs.Has(mineRow.ObjectKey) {
		t.Fatal("objects left after the delayed drain")
	}
	if !f.blobs.Has(theirRow.ObjectKey) {
		t.Fatal("another account's object was deleted")
	}
	// Idempotent.
	if n, err = f.svc.DeleteAccountData(ctx, "u1"); err != nil || n != 0 {
		t.Fatalf("repeat: %d %v", n, err)
	}
}

func TestCleanupQueueHoldsNoIdentityAndRetriesFailures(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	up := f.upload("owner-secret-id", "tripmap", "identity-key-01", photo(t, 30, 30, ""), "image/png")
	if _, err := f.svc.CompleteUpload(ctx, "owner-secret-id", up.File.Ref, "tripmap", "med_i"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReleaseClaim(ctx, files.Claim{FileRef: up.File.Ref, Consumer: "tripmap", ConsumerRef: "med_i"}); err != nil {
		t.Fatal(err)
	}
	for key := range f.queued() {
		if strings.Contains(key, "owner-secret-id") || strings.Contains(key, "holiday") || strings.Contains(key, "tripmap") || strings.Contains(key, "med_i") {
			t.Fatalf("queued key %q carries identity", key)
		}
	}
	f.advance(11 * time.Minute) // every queued key is due, the staging key included
	f.blobs.FailDelete(true)
	if err := f.svc.Drain(ctx); err == nil {
		t.Fatal("an object-store outage must surface")
	}
	rows := f.db.FileCleanupObject.Query().AllX(ctx)
	if len(rows) == 0 {
		t.Fatal("rows must stay queued while the store is down")
	}
	for _, r := range rows {
		if r.Attempts != 1 || !r.DeleteAfter.After(f.now) {
			t.Fatalf("a failed row records the attempt and backs off: %+v", r)
		}
	}
	f.blobs.FailDelete(false)
	if err := f.svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.db.FileCleanupObject.Query().AllX(ctx)) == 0 {
		t.Fatal("backed-off rows are not due yet")
	}
	f.advance(2 * time.Minute)
	if err := f.svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.db.FileCleanupObject.Query().CountX(ctx); n != 0 || len(f.blobs.Keys()) != 0 {
		t.Fatalf("queue %d, store %v", n, f.blobs.Keys())
	}
}

func TestReapReclaimsAbandonedReservations(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	abandoned := f.upload("u1", "tripmap", "reap-abandoned1", photo(t, 20, 20, ""), "image/png")
	fresh := f.upload("u1", "tripmap", "reap-fresh-0001", photo(t, 20, 20, "f"), "image/png")
	_ = fresh
	row := f.row(abandoned.File.Ref)
	f.advance(10*time.Minute + files.PendingGrace/2)
	if err := f.svc.Reap(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.db.File.Query().CountX(ctx); n != 2 {
		t.Fatalf("a reservation inside the grace period was reclaimed, %d left", n)
	}
	f.advance(files.PendingGrace)
	if err := f.svc.Reap(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.db.File.Query().CountX(ctx); n != 0 {
		t.Fatalf("%d reservations left", n)
	}
	if err := f.svc.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if f.blobs.Has(row.UploadKey) {
		t.Fatal("the abandoned upload was not deleted from the store")
	}
}

func TestDeletedFilesKeepTheirKeyReservedUntilRetentionEnds(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	data := photo(t, 20, 20, "")
	up := f.upload("u1", "tripmap", "retention-key-1", data, "image/png")
	if _, err := f.svc.CompleteUpload(ctx, "u1", up.File.Ref, "tripmap", "med_ret"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReleaseClaim(ctx, files.Claim{FileRef: up.File.Ref, Consumer: "tripmap", ConsumerRef: "med_ret"}); err != nil {
		t.Fatal(err)
	}
	req := files.UploadRequest{Owner: "u1", Namespace: "tripmap", Filename: "holiday.png", ContentType: "image/png", SizeBytes: int64(len(data)), IdempotencyKey: "retention-key-1"}
	if _, err := f.svc.PrepareUpload(ctx, req); !errors.Is(err, files.ErrDeleted) {
		t.Fatalf("a retried reservation of a deleted file must be refused, got %v", err)
	}
	f.advance(files.DeletedRetention + time.Hour)
	if err := f.svc.Reap(ctx); err != nil {
		t.Fatal(err)
	}
	if f.db.File.Query().Where(file.FileRef(up.File.Ref)).ExistX(ctx) {
		t.Fatal("deleted row kept past retention")
	}
}

type countedWrites struct {
	*blobstore.Memory
	writes atomic.Int32
}

func (s *countedWrites) Put(ctx context.Context, key string, data io.ReadSeeker, size int64, contentType string) error {
	s.writes.Add(1)
	return s.Memory.Put(ctx, key, data, size, contentType)
}

func TestConcurrentCompleteIsSafe(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	up := f.upload("u1", "tripmap", "concurrent-key1", photo(t, 200, 100, ""), "image/png")
	store := &countedWrites{Memory: f.blobs}
	f.svc.Blobs = store
	start := make(chan struct{})
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() {
			<-start
			_, err := f.svc.CompleteUpload(ctx, "u1", up.File.Ref, "tripmap", "med_c")
			errs <- err
		}()
	}
	close(start)
	for i := 0; i < 4; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if n := f.db.FileClaim.Query().CountX(ctx); n != 1 {
		t.Fatalf("%d claims", n)
	}
	if f.row(up.File.Ref).State != file.StateReady {
		t.Fatal("not ready")
	}
	if writes := store.writes.Load(); writes != 2 {
		t.Fatalf("%d canonical writes, want one original and one thumbnail", writes)
	}
}
