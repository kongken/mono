package application_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/kongken/mono/internal/tripmap/application"
	"github.com/kongken/mono/internal/tripmap/ent/mediaobject"
	"github.com/kongken/mono/internal/tripmap/ent/user"
	tripmapv1 "github.com/kongken/mono/pkg/proto/tripmap/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Tripmap holds no object storage: the BFF reserves the file at filesrv and records the opaque file_ref here.
// These tests play the BFF's part by inventing the references filesrv would have issued.

func photo(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func newFileRef() string { return "fil_" + strings.ReplaceAll(uuid.NewString(), "-", "") }

func preparePhoto(data []byte) *tripmapv1.ReserveMediaRequest {
	return &tripmapv1.ReserveMediaRequest{RegionCode: "330100", EntryRef: "ent_00000000000000000000000000", Filename: "西湖.png", ContentType: "image/png", SizeBytes: int64(len(data)), UploadId: uuid.NewString(), FileRef: newFileRef()}
}

// confirmPhoto is what filesrv reports for a processed photo: a JPEG with the original dimensions.
func confirmPhoto(id, fileRef string) *tripmapv1.ConfirmMediaReadyRequest {
	return &tripmapv1.ConfirmMediaReadyRequest{Id: id, FileRef: fileRef, ContentType: "image/jpeg", Filename: "西湖.jpg", SizeBytes: 100, Width: 16, Height: 8}
}

func TestMediaOwnershipValidationReplayAndDeletion(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a, b := e.register("media_a"), e.register("media_b")
	data := photo(t)
	r := preparePhoto(data)
	_, err := e.media.ReserveMedia(ctx, bearer("", r))
	wantCode(t, err, connect.CodeUnauthenticated)
	bad := preparePhoto(data)
	bad.ContentType = "text/html"
	_, err = e.media.ReserveMedia(ctx, bearer(a, bad))
	wantCode(t, err, connect.CodeInvalidArgument)
	bad = preparePhoto(data)
	bad.SizeBytes = 11 * 1024 * 1024
	_, err = e.media.ReserveMedia(ctx, bearer(a, bad))
	wantCode(t, err, connect.CodeInvalidArgument)
	bad = preparePhoto(data)
	bad.FileRef = ""
	_, err = e.media.ReserveMedia(ctx, bearer(a, bad))
	wantCode(t, err, connect.CodeInvalidArgument)
	res, err := e.media.ReserveMedia(ctx, bearer(a, r))
	if err != nil {
		t.Fatal(err)
	}
	id := res.Msg.Media.Id
	if res.Msg.Media.Status != "pending" {
		t.Fatalf("reserved attachment is %q", res.Msg.Media.Status)
	}
	replay, err := e.media.ReserveMedia(ctx, bearer(a, r))
	if err != nil || replay.Msg.Media.Id != id {
		t.Fatalf("reservation replay %v %v", replay, err)
	}
	other := preparePhoto(data)
	other.UploadId = r.UploadId
	other.FileRef = r.FileRef
	other.Filename = "other.png"
	_, err = e.media.ReserveMedia(ctx, bearer(a, other))
	wantCode(t, err, connect.CodeAlreadyExists)
	// Another account cannot reach the attachment through any call.
	for _, operation := range []func() error{
		func() error {
			_, err := e.media.GetMediaForComplete(ctx, bearer(b, &tripmapv1.GetMediaForCompleteRequest{Id: id}))
			return err
		},
		func() error {
			_, err := e.media.ConfirmMediaReady(ctx, bearer(b, confirmPhoto(id, r.FileRef)))
			return err
		},
		func() error {
			_, err := e.media.AuthorizeMediaRead(ctx, bearer(b, &tripmapv1.AuthorizeMediaReadRequest{Id: id}))
			return err
		},
	} {
		wantCode(t, operation(), connect.CodeNotFound)
	}
	// A pending attachment cannot be read.
	_, err = e.media.AuthorizeMediaRead(ctx, bearer(a, &tripmapv1.AuthorizeMediaReadRequest{Id: id}))
	wantCode(t, err, connect.CodeNotFound)
	pending, err := e.media.GetMediaForComplete(ctx, bearer(a, &tripmapv1.GetMediaForCompleteRequest{Id: id}))
	if err != nil || pending.Msg.FileRef != r.FileRef || pending.Msg.ConsumerRef == "" {
		t.Fatalf("pending = %v, %v", pending, err)
	}
	// Confirming with another file than the reserved one is refused.
	_, err = e.media.ConfirmMediaReady(ctx, bearer(a, confirmPhoto(id, newFileRef())))
	wantCode(t, err, connect.CodeFailedPrecondition)
	ready, err := e.media.ConfirmMediaReady(ctx, bearer(a, confirmPhoto(id, r.FileRef)))
	if err != nil || ready.Msg.Media.Width != 16 || ready.Msg.Media.ContentType != "image/jpeg" || ready.Msg.Media.Status != "ready" {
		t.Fatalf("confirm %v %v", ready, err)
	}
	again, err := e.media.ConfirmMediaReady(ctx, bearer(a, confirmPhoto(id, r.FileRef)))
	if err != nil || again.Msg.Media.Id != id {
		t.Fatalf("confirm replay %v %v", again, err)
	}
	// The reservation replays to the ready attachment, never to a second one.
	replay, err = e.media.ReserveMedia(ctx, bearer(a, r))
	if err != nil || replay.Msg.Media.Id != id || replay.Msg.Media.Status != "ready" {
		t.Fatalf("reservation replay after ready %v %v", replay, err)
	}
	full, err := e.media.AuthorizeMediaRead(ctx, bearer(a, &tripmapv1.AuthorizeMediaReadRequest{Id: id}))
	if err != nil || full.Msg.FileRef != r.FileRef || full.Msg.ContentType != "image/jpeg" {
		t.Fatalf("read %v %v", full, err)
	}
	thumb, err := e.media.AuthorizeMediaRead(ctx, bearer(a, &tripmapv1.AuthorizeMediaReadRequest{Id: id, Thumbnail: true}))
	if err != nil || thumb.Msg.FileRef != r.FileRef || thumb.Msg.ContentType != "image/jpeg" {
		t.Fatalf("thumbnail read %v %v", thumb, err)
	}
	// Deleting the city mark keeps the media.
	if _, err = e.foot.DeleteVisit(ctx, bearer(a, &tripmapv1.DeleteVisitRequest{Code: "330100"})); err != nil {
		t.Fatal(err)
	}
	list, err := e.media.ListMedia(ctx, bearer(a, &tripmapv1.ListMediaRequest{RegionCode: "330100"}))
	if err != nil || len(list.Msg.Media) != 1 {
		t.Fatal("unmarked city lost media", list, err)
	}
	// Another account's delete is a no-op that releases nothing.
	foreign, err := e.media.DeleteMedia(ctx, bearer(b, &tripmapv1.DeleteMediaRequest{Id: id}))
	if err != nil || len(foreign.Msg.Releases) != 0 {
		t.Fatalf("foreign delete %v %v", foreign, err)
	}
	// The owner's delete removes the row and names the file claim to release.
	_, err = e.media.DeleteMedia(ctx, bearer(a, &tripmapv1.DeleteMediaRequest{MediaRef: "not-a-ref", MutationId: "mutation-delete-1"}))
	wantCode(t, err, connect.CodeInvalidArgument)
	del, err := e.media.DeleteMedia(ctx, bearer(a, &tripmapv1.DeleteMediaRequest{Id: id, MutationId: "mutation-delete-1"}))
	if err != nil || len(del.Msg.Releases) != 1 || del.Msg.Releases[0].FileRef != r.FileRef || del.Msg.Releases[0].ConsumerRef != pending.Msg.ConsumerRef {
		t.Fatalf("delete %v %v", del, err)
	}
	if del.Msg.Receipt.FileRef != "" {
		t.Fatalf("the receipt leaks the file reference: %v", del.Msg.Receipt)
	}
	if e.store.DB.MediaObject.Query().Where(mediaobject.ID(id)).ExistX(ctx) {
		t.Fatal("deleted attachment row still exists")
	}
	_, err = e.media.AuthorizeMediaRead(ctx, bearer(a, &tripmapv1.AuthorizeMediaReadRequest{Id: id}))
	wantCode(t, err, connect.CodeNotFound)
	// A replay returns the same release again (the BFF may have crashed before recording it) and a clean receipt.
	replayed, err := e.media.DeleteMedia(ctx, bearer(a, &tripmapv1.DeleteMediaRequest{Id: id, MutationId: "mutation-delete-1"}))
	if err != nil || !replayed.Msg.Receipt.Replayed || len(replayed.Msg.Releases) != 1 || replayed.Msg.Releases[0].FileRef != r.FileRef || replayed.Msg.Receipt.FileRef != "" {
		t.Fatalf("delete replay %v %v", replayed, err)
	}
	// Completing a deleted attachment is refused so the BFF gives its claim back.
	_, err = e.media.GetMediaForComplete(ctx, bearer(a, &tripmapv1.GetMediaForCompleteRequest{Id: id}))
	wantCode(t, err, connect.CodeNotFound)
}

func TestMediaConfirmRefusedAfterDelete(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	a := e.register("media_confirm_deleted")
	r := preparePhoto(photo(t))
	res, err := e.media.ReserveMedia(ctx, bearer(a, r))
	if err != nil {
		t.Fatal(err)
	}
	id := res.Msg.Media.Id
	// The user deletes the attachment while the BFF is still completing it at filesrv.
	if _, err = e.media.DeleteMedia(ctx, bearer(a, &tripmapv1.DeleteMediaRequest{Id: id})); err != nil {
		t.Fatal(err)
	}
	_, err = e.media.ConfirmMediaReady(ctx, bearer(a, confirmPhoto(id, r.FileRef)))
	wantCode(t, err, connect.CodeNotFound)
}

func TestMediaQuotaAtomicReservations(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	token := e.register("media_quota")
	data := photo(t)
	uid := e.store.DB.User.Query().Where(user.UsernameEQ("media_quota")).OnlyX(ctx).ID
	for i := 0; i < 19; i++ {
		e.store.DB.MediaObject.Create().SetUserID(uid).SetPublicRef("med_" + uuid.NewString()).SetEntryPublicRef("ent_" + uuid.NewString()).SetRevision(1).SetRegionCode("330100").SetFileRef(newFileRef()).SetContentType("image/png").SetSizeBytes(1).SaveX(ctx)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Go(func() { _, err := e.media.ReserveMedia(ctx, bearer(token, preparePhoto(data))); results <- err })
	}
	wg.Wait()
	close(results)
	success, limited := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if codeOf(err) == connect.CodeResourceExhausted {
			limited++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || limited != 1 {
		t.Fatalf("quota race %d %d", success, limited)
	}
	// Account deletion removes every row; the files are filesrv's to remove.
	e.mustCleanupAccount(ctx, token)
	if e.store.DB.MediaObject.Query().Where(mediaobject.UserID(uid)).ExistX(ctx) {
		t.Fatal("attachments survived account deletion")
	}
}

func TestMediaMaintenanceReapsAbandonedReservations(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	token := e.register("media_reap")
	fresh, err := e.media.ReserveMedia(ctx, bearer(token, preparePhoto(photo(t))))
	if err != nil {
		t.Fatal(err)
	}
	ready := preparePhoto(photo(t))
	readyRes, err := e.media.ReserveMedia(ctx, bearer(token, ready))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.media.ConfirmMediaReady(ctx, bearer(token, confirmPhoto(readyRes.Msg.Media.Id, ready.FileRef))); err != nil {
		t.Fatal(err)
	}
	if err = application.RunMediaMaintenance(ctx, e.store, time.Now()); err != nil {
		t.Fatal(err)
	}
	if e.store.DB.MediaObject.Query().CountX(ctx) != 2 {
		t.Fatal("maintenance removed attachments that are still within their window")
	}
	if err = application.RunMediaMaintenance(ctx, e.store, time.Now().Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	left := e.store.DB.MediaObject.Query().AllX(ctx)
	if len(left) != 1 || left[0].ID != readyRes.Msg.Media.Id || left[0].ID == fresh.Msg.Media.Id {
		t.Fatalf("maintenance kept %v", left)
	}
}

func TestMediaReserveHonoursFilesrvExpiry(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	token := e.register("media_expiry")
	r := preparePhoto(photo(t))
	r.UploadExpiresAt = timestamppb.New(time.Now().Add(30 * time.Minute))
	res, err := e.media.ReserveMedia(ctx, bearer(token, r))
	if err != nil {
		t.Fatal(err)
	}
	m := e.store.DB.MediaObject.GetX(ctx, res.Msg.Media.Id)
	if m.UploadExpiresAt == nil || time.Until(*m.UploadExpiresAt) < 25*time.Minute || m.FileRef != r.FileRef {
		t.Fatalf("reservation %+v", m)
	}
	// A different file under the same upload id after the first was reserved is a changed reservation.
	again := preparePhoto(photo(t))
	again.UploadId, again.Filename, again.ContentType = r.UploadId, r.Filename, r.ContentType
	again.SizeBytes, again.FileRef = r.SizeBytes, newFileRef()
	_, err = e.media.ReserveMedia(ctx, bearer(token, again))
	wantCode(t, err, connect.CodeFailedPrecondition)
}
