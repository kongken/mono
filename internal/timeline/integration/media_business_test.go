// Attachment business rules against real PostgreSQL. Timeline holds no object storage any more: these scenarios
// cover what it still owns (who may attach, read and delete what, quotas, idempotency, receipts and the file
// claims a purge leaves to release). The file itself is filesrv's and has its own tests.
package integration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/timeline/accountcleanup"
	"github.com/kongken/mono/internal/timeline/application"
	"github.com/kongken/mono/internal/timeline/ent"
	"github.com/kongken/mono/internal/timeline/ent/mediaobject"
	"github.com/kongken/mono/internal/timeline/media"
	timelinev1 "github.com/kongken/mono/pkg/proto/timeline/v1"
)

type mediaFixture struct {
	ctx   context.Context
	db    *ent.Client
	store *media.Store
	user  string
}

func newMediaFixture(t *testing.T) *mediaFixture {
	t.Helper()
	m := newMigrationDB(t)
	db := newEntOnMigrationDB(t, m)
	return &mediaFixture{ctx: m.ctx, db: db, store: &media.Store{DB: db}, user: "media-user-" + uuid.NewString()[:8]}
}

func (f *mediaFixture) newEntry(t *testing.T, user string) *ent.Entry {
	t.Helper()
	e, err := f.db.Entry.Create().SetPublicRef("ent_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:26]).SetUserID(user).SetTitle("附件记录").
		SetOccurredDate("2026-11-10").SetTimezone("Asia/Shanghai").SetOccurredAt(time.Now().UTC()).Save(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func newFileRef() string { return "fil_" + strings.ReplaceAll(uuid.NewString(), "-", "") }

func (f *mediaFixture) reserve(t *testing.T, entryRef, mutationID, fileRef string) *media.Media {
	t.Helper()
	m, err := media.Reserve(f.ctx, f.store, f.user, media.Reservation{
		EntryRef: entryRef, Filename: "photo.jpg", ContentType: "image/jpeg", SizeBytes: 12,
		MutationID: mutationID, FileRef: fileRef, ExpiresAt: time.Now().UTC().Add(10 * time.Minute),
	})
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	return m
}

func (f *mediaFixture) confirm(t *testing.T, mediaRef, mutationID, fileRef string) *media.Media {
	t.Helper()
	m, err := media.Confirm(f.ctx, f.store, f.user, mediaRef, mutationID, media.Ready{FileRef: fileRef, ContentType: "image/jpeg", SizeBytes: 11, Width: 1, Height: 1})
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	return m
}

func TestAttachmentLifecycleIsOwnerScopedAndStopsAfterTrash(t *testing.T) {
	f := newMediaFixture(t)
	e := f.newEntry(t, f.user)
	file := newFileRef()

	m := f.reserve(t, e.PublicRef, "reserve-lifecycle-1", file)
	if m.Status != "pending" {
		t.Fatalf("status = %q, want pending", m.Status)
	}
	if list, err := media.List(f.ctx, f.store, f.user, e.PublicRef); err != nil || len(list) != 0 {
		t.Fatalf("a pending attachment is listed: %v %v", list, err)
	}
	if _, err := media.AuthorizeRead(f.ctx, f.store, f.user, m.Ref); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("a pending attachment is readable: %v", err)
	}
	if _, got, err := media.ForComplete(f.ctx, f.store, f.user, m.Ref, "reserve-lifecycle-1"); err != nil || got != file {
		t.Fatalf("for complete: %q %v", got, err)
	}
	if _, _, err := media.ForComplete(f.ctx, f.store, "someone-else", m.Ref, "reserve-lifecycle-1"); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("another account may complete: %v", err)
	}

	ready := f.confirm(t, m.Ref, "reserve-lifecycle-1", file)
	if ready.Status != "ready" || ready.Revision != m.Revision+1 {
		t.Fatalf("confirmed attachment = %+v", ready)
	}
	// Idempotent: a retried confirmation changes nothing.
	if again := f.confirm(t, m.Ref, "reserve-lifecycle-1", file); again.Revision != ready.Revision {
		t.Fatalf("a retried confirmation moved the revision: %d -> %d", ready.Revision, again.Revision)
	}
	if list, err := media.List(f.ctx, f.store, f.user, e.PublicRef); err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
	r, err := media.AuthorizeRead(f.ctx, f.store, f.user, m.Ref)
	if err != nil || r.FileRef != file || r.Filename != "photo.jpg" {
		t.Fatalf("authorize: %+v %v", r, err)
	}
	if _, err := media.AuthorizeRead(f.ctx, f.store, "someone-else", m.Ref); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("another account may read: %v", err)
	}
	if ok, err := media.IsReady(f.ctx, f.store, m.Ref); err != nil || !ok {
		t.Fatalf("is ready: %v %v", ok, err)
	}

	if _, err := f.db.Entry.UpdateOneID(e.ID).SetDeletedAt(time.Now().UTC()).Save(f.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := media.AuthorizeRead(f.ctx, f.store, f.user, m.Ref); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("a trashed entry still authorizes a read: %v", err)
	}
	if list, err := media.List(f.ctx, f.store, f.user, e.PublicRef); err != nil || len(list) != 0 {
		t.Fatalf("a trashed entry still lists media: %v %v", list, err)
	}
	if exists, err := media.HasClaim(f.ctx, f.store, m.Ref, file); err != nil || !exists {
		t.Fatalf("recoverable attachment lost its claim: %v %v", exists, err)
	}
	if _, err := f.db.Entry.UpdateOneID(e.ID).ClearDeletedAt().Save(f.ctx); err != nil {
		t.Fatal(err)
	}
	if restored, err := media.AuthorizeRead(f.ctx, f.store, f.user, m.Ref); err != nil || restored.FileRef != file {
		t.Fatalf("restored attachment: %+v %v", restored, err)
	}
}

func TestReserveIsIdempotentAndRejectsMutationReuse(t *testing.T) {
	f := newMediaFixture(t)
	e := f.newEntry(t, f.user)
	file := newFileRef()
	first := f.reserve(t, e.PublicRef, "reserve-idem-0001", file)
	if again := f.reserve(t, e.PublicRef, "reserve-idem-0001", file); again.Ref != first.Ref {
		t.Fatalf("a retried reservation created a second attachment: %s vs %s", again.Ref, first.Ref)
	}
	if n, _ := f.db.MediaObject.Query().Count(f.ctx); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	other := media.Reservation{EntryRef: e.PublicRef, Filename: "other.jpg", ContentType: "image/jpeg", SizeBytes: 12, MutationID: "reserve-idem-0001", FileRef: file, ExpiresAt: time.Now().Add(time.Minute)}
	if _, err := media.Reserve(f.ctx, f.store, f.user, other); !errors.Is(err, media.ErrConflict) {
		t.Fatalf("different request under the same mutation id: %v", err)
	}
	other.Filename, other.FileRef = "photo.jpg", newFileRef()
	if _, err := media.Reserve(f.ctx, f.store, f.user, other); !errors.Is(err, media.ErrConflict) {
		t.Fatalf("different file under the same mutation id: %v", err)
	}
	if _, err := media.Reserve(f.ctx, f.store, "someone-else", media.Reservation{EntryRef: e.PublicRef, Filename: "a.jpg", ContentType: "image/jpeg", SizeBytes: 1, MutationID: "reserve-idem-0002", FileRef: newFileRef(), ExpiresAt: time.Now().Add(time.Minute)}); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("another account's entry: %v", err)
	}
}

func TestReserveRefusesTheTwentyFirstAttachmentButNotAbandonedOnes(t *testing.T) {
	f := newMediaFixture(t)
	e := f.newEntry(t, f.user)
	for i := 0; i < media.MaxPerEntry; i++ {
		f.reserve(t, e.PublicRef, "reserve-quota-"+uuid.NewString()[:8], newFileRef())
	}
	_, err := media.Reserve(f.ctx, f.store, f.user, media.Reservation{EntryRef: e.PublicRef, Filename: "x.jpg", ContentType: "image/jpeg", SizeBytes: 1, MutationID: "reserve-quota-over", FileRef: newFileRef(), ExpiresAt: time.Now().Add(time.Minute)})
	if !errors.Is(err, media.ErrQuota) {
		t.Fatalf("21st attachment: %v", err)
	}
	// An upload window that closed frees its slot.
	if _, err := f.db.MediaObject.Update().SetUploadExpiresAt(time.Now().Add(-time.Hour)).Where(mediaobject.UserID(f.user)).Save(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.reserve(t, e.PublicRef, "reserve-quota-after", newFileRef())
}

func TestConfirmIsRefusedWhenTheEntryOrTheAttachmentIsGone(t *testing.T) {
	f := newMediaFixture(t)
	e := f.newEntry(t, f.user)
	file := newFileRef()
	m := f.reserve(t, e.PublicRef, "reserve-gone-0001", file)
	if _, err := media.Confirm(f.ctx, f.store, f.user, m.Ref, "reserve-gone-0001", media.Ready{FileRef: newFileRef(), ContentType: "image/jpeg", SizeBytes: 1}); !errors.Is(err, media.ErrConflict) {
		t.Fatalf("confirming another file: %v", err)
	}
	if _, err := f.db.Entry.UpdateOneID(e.ID).SetDeletedAt(time.Now().UTC()).Save(f.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := media.Confirm(f.ctx, f.store, f.user, m.Ref, "reserve-gone-0001", media.Ready{FileRef: file, ContentType: "image/jpeg", SizeBytes: 1}); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("confirming on a trashed entry: %v", err)
	}
	if _, _, err := media.ForComplete(f.ctx, f.store, f.user, m.Ref, "reserve-gone-0001"); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("completing on a trashed entry: %v", err)
	}
}

func TestDeleteReturnsTheFileToReleaseAndReplaysIt(t *testing.T) {
	f := newMediaFixture(t)
	e := f.newEntry(t, f.user)
	file := newFileRef()
	m := f.reserve(t, e.PublicRef, "reserve-delete-01", file)
	ready := f.confirm(t, m.Ref, "reserve-delete-01", file)

	if _, err := media.Delete(f.ctx, f.store, f.user, m.Ref, "delete-0000001", ready.Revision+5); !errors.Is(err, media.ErrInvalid) {
		t.Fatalf("stale revision: %v", err)
	}
	if _, err := media.Delete(f.ctx, f.store, "someone-else", m.Ref, "delete-0000001", ready.Revision); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("another account deletes: %v", err)
	}
	d, err := media.Delete(f.ctx, f.store, f.user, m.Ref, "delete-0000001", ready.Revision)
	if err != nil || d.FileRef != file || d.Receipt.ResultState != "deleting" {
		t.Fatalf("delete: %+v %v", d, err)
	}
	replay, err := media.Delete(f.ctx, f.store, f.user, m.Ref, "delete-0000001", ready.Revision)
	if err != nil || replay.FileRef != file || replay.Receipt.ID != d.Receipt.ID {
		t.Fatalf("a replayed delete must return the first receipt and the same file: %+v %v", replay, err)
	}
	if _, err := media.AuthorizeRead(f.ctx, f.store, f.user, m.Ref); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("a deleted attachment is still readable: %v", err)
	}
	if _, err := media.Delete(f.ctx, f.store, f.user, m.Ref, "delete-0000001", ready.Revision+9); !errors.Is(err, media.ErrConflict) {
		t.Fatalf("mutation reuse for another request: %v", err)
	}
	// The replay survives the row.
	if err := f.db.MediaObject.DeleteOneID(f.mustMediaID(t, m.Ref)).Exec(f.ctx); err != nil {
		t.Fatal(err)
	}
	if replay, err = media.Delete(f.ctx, f.store, f.user, m.Ref, "delete-0000001", ready.Revision); err != nil || replay.FileRef != file {
		t.Fatalf("the receipt must outlive the row: %+v %v", replay, err)
	}
}

func (f *mediaFixture) mustMediaID(t *testing.T, ref string) string {
	t.Helper()
	row, err := f.db.MediaObject.Query().Where(mediaobject.PublicRefEQ(ref)).Only(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return row.ID
}

func TestPurgeEntryHandsBackEveryAttachmentClaimAndReplaysThem(t *testing.T) {
	f := newMediaFixture(t)
	svc := application.NewTimelineService(f.db)
	ctx := rpcauth.WithCall(f.ctx, rpcauth.Call{UserID: f.user})
	e := f.newEntry(t, f.user)
	files := map[string]string{}
	for i, mutation := range []string{"reserve-purge-0001", "reserve-purge-0002"} {
		file := newFileRef()
		m := f.reserve(t, e.PublicRef, mutation, file)
		if i == 0 { // the second one stays pending: its claim may exist too (a confirm that lost the race)
			f.confirm(t, m.Ref, mutation, file)
		}
		files[m.Ref] = file
	}
	req := &timelinev1.PurgeEntryRequest{EntryRef: e.PublicRef, ExpectedRevision: int64(e.Revision), MutationId: "purge-0000001"}
	purged, err := svc.PurgeEntry(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	check := func(label string, got []*timelinev1.FileRelease) {
		t.Helper()
		if len(got) != len(files) {
			t.Fatalf("%s: %d releases, want %d", label, len(got), len(files))
		}
		for _, r := range got {
			if files[r.ConsumerRef] != r.FileRef {
				t.Fatalf("%s: release %+v does not match an attachment", label, r)
			}
		}
	}
	check("purge", purged.Releases)
	if strings.Contains(string(purged.Receipt.ResultSnapshot), "fil_") {
		t.Fatalf("the receipt shown to the client carries a file reference: %s", purged.Receipt.ResultSnapshot)
	}
	replay, err := svc.PurgeEntry(ctx, req)
	if err != nil || !replay.Receipt.Replayed {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	check("replay", replay.Releases)
	if n, _ := f.db.MediaObject.Query().Count(f.ctx); n != 0 {
		t.Fatalf("attachment rows left after the purge: %d", n)
	}
}

func TestReapPendingForgetsOnlyAbandonedReservations(t *testing.T) {
	f := newMediaFixture(t)
	e := f.newEntry(t, f.user)
	fresh := f.reserve(t, e.PublicRef, "reserve-reap-00001", newFileRef())
	old := f.reserve(t, e.PublicRef, "reserve-reap-00002", newFileRef())
	kept := f.reserve(t, e.PublicRef, "reserve-reap-00003", newFileRef())
	f.confirm(t, kept.Ref, "reserve-reap-00003", f.fileOf(t, kept.Ref))
	long := time.Now().Add(-media.PendingRetention - time.Minute)
	if _, err := f.db.MediaObject.Update().SetUploadExpiresAt(long).Where(mediaobject.PublicRefIn(old.Ref, kept.Ref)).Save(f.ctx); err != nil {
		t.Fatal(err)
	}
	n, err := media.ReapPending(f.ctx, f.store)
	if err != nil || n != 1 {
		t.Fatalf("reaped %d (%v), want exactly the abandoned one", n, err)
	}
	left, _ := f.db.MediaObject.Query().Where(mediaobject.PublicRefIn(fresh.Ref, old.Ref, kept.Ref)).Count(f.ctx)
	if left != 2 {
		t.Fatalf("rows left = %d, want the fresh reservation and the ready attachment", left)
	}
}

func (f *mediaFixture) fileOf(t *testing.T, ref string) string {
	t.Helper()
	row, err := f.db.MediaObject.Query().Where(mediaobject.PublicRefEQ(ref)).Only(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return row.FileRef
}

func TestAccountCleanupRemovesTheRowsAndQueuesNothing(t *testing.T) {
	f := newMediaFixture(t)
	e := f.newEntry(t, f.user)
	file := newFileRef()
	m := f.reserve(t, e.PublicRef, "reserve-acct-00001", file)
	f.confirm(t, m.Ref, "reserve-acct-00001", file)
	bystander := f.newEntry(t, "bystander-"+uuid.NewString()[:8])
	if err := accountcleanup.Run(f.ctx, &accountcleanup.Store{DB: f.db}, f.user); err != nil {
		t.Fatal(err)
	}
	if err := accountcleanup.Run(f.ctx, &accountcleanup.Store{DB: f.db}, f.user); err != nil {
		t.Fatalf("a retried cleanup failed: %v", err)
	}
	if n, _ := f.db.MediaObject.Query().Count(f.ctx); n != 0 {
		t.Fatalf("media rows left: %d", n)
	}
	if ok, _ := f.db.Entry.Query().Exist(f.ctx); !ok {
		t.Fatal("another account's entry was removed")
	}
	_ = bystander
}
