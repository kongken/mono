package e2e_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	bfffilesrv "github.com/kongken/mono/internal/bff/filesrv"
	"github.com/kongken/mono/internal/bff/upstream"
	"github.com/kongken/mono/internal/platform/rpcauth"
	bfftripmapv1 "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	tripmapv1 "github.com/kongken/mono/pkg/proto/tripmap/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// seedCity makes the browser's account visit region, which a photo of it needs.
func seedCity(t *testing.T, b *Browser, region, name string) {
	t.Helper()
	ctx := context.Background()
	if _, err := b.Foot.SyncChanges(ctx, newSyncCity(b, b.refreshCSRF(ctx), region, name, "m-"+uuid.NewString()[:8])); err != nil {
		t.Fatal(err)
	}
}

// A photo's whole life through the chain: the browser uploads to a signed address, Tripmap keeps only
// the opaque reference, reads are short-lived signed addresses (never the BFF's bytes), another account
// sees nothing, and deleting releases the file claim so filesrv removes every object.
func TestChainMediaLifecycleAndIsolation(t *testing.T) {
	h := NewChainHarness(t)
	ctx := context.Background()

	a := h.FreshBrowser()
	if _, err := a.Register(ctx, "media_a", "password1", "A"); err != nil {
		t.Fatal(err)
	}
	seedCity(t, a, "330100", "杭州市")

	data := photoPNG(t)
	uploadID := uuid.NewString()
	prepare := func() *bfftripmapv1.PrepareUploadResponse {
		t.Helper()
		prep, err := a.PrepareUpload(ctx, &bfftripmapv1.PrepareUploadRequest{
			RegionCode: "330100", Filename: "西湖.png", ContentType: "image/png",
			SizeBytes: int64(len(data)), UploadId: uploadID,
		})
		if err != nil || prep.GetMedia().GetId() == "" || prep.GetUploadUrl() == "" {
			t.Fatalf("prepare: %+v err=%v", prep, err)
		}
		return prep
	}
	prep := prepare()
	id := prep.GetMedia().GetId()
	// A lost response is retried with the same upload ID and finds the same reservation.
	if again := prepare(); again.GetMedia().GetId() != id {
		t.Fatalf("a retried prepare made another media: %q vs %q", again.GetMedia().GetId(), id)
	}
	if _, err := a.PrepareUpload(ctx, &bfftripmapv1.PrepareUploadRequest{
		RegionCode: "330200", Filename: "西湖.png", ContentType: "image/png",
		SizeBytes: int64(len(data)), UploadId: uploadID,
	}); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("conflicting prepare: %v", err)
	}
	row := h.TripmapDB.MediaObject.GetX(ctx, id)
	if row.FileRef == "" || h.FilesDB.File.Query().CountX(ctx) != 1 {
		t.Fatalf("one reservation must be one file: ref %q, %d files", row.FileRef, h.FilesDB.File.Query().CountX(ctx))
	}
	h.PutSigned(prep.GetUploadUrl(), prep.GetHeaders(), data)
	ready, err := a.CompleteUpload(ctx, id)
	if err != nil || ready.GetWidth() != 16 || ready.GetHeight() != 8 {
		t.Fatalf("complete: %+v err=%v", ready, err)
	}
	// A repeated completion is the same result, not a second claim.
	if again, err := a.CompleteUpload(ctx, id); err != nil || again.GetId() != id {
		t.Fatalf("repeated complete: %+v err=%v", again, err)
	}
	list, err := a.ListMedia(ctx, "330100", "")
	if err != nil || len(list.GetMedia()) != 1 {
		t.Fatalf("list: %+v err=%v", list, err)
	}

	urls := map[bool]string{}
	for _, thumb := range []bool{false, true} {
		read, err := a.ReadMedia(ctx, id, thumb)
		if err != nil || read.GetUrl() == "" || read.GetExpiresAt() == nil {
			t.Fatalf("read (thumbnail=%v): %+v err=%v", thumb, read, err)
		}
		if bytesOf, status := h.FetchSigned(read.GetUrl()); status != 200 || len(bytesOf) == 0 {
			t.Fatalf("signed address (thumbnail=%v): %d, %d bytes", thumb, status, len(bytesOf))
		}
		urls[thumb] = read.GetUrl()
	}
	if urls[true] == urls[false] {
		t.Fatal("the thumbnail and the photo share an address")
	}
	response, err := a.Media().ReadMedia(ctx, connect.NewRequest(&bfftripmapv1.ReadMediaRequest{Id: id}))
	if err != nil || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("media response must not be cached: %+v %v", response, err)
	}

	b := h.FreshBrowser()
	if _, err := b.Register(ctx, "media_b", "password1", "B"); err != nil {
		t.Fatal(err)
	}
	_, err = b.ReadMedia(ctx, id, false)
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-user read: %v", err)
	}
	// Nor can another account complete or delete it.
	if _, err = b.CompleteUpload(ctx, id); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("cross-user complete: %v", err)
	}
	// Deleting is idempotent, so another account's delete of the ID is a no-op, never A's photo gone.
	_ = b.DeleteMedia(ctx, id)
	if list, err = a.ListMedia(ctx, "330100", ""); err != nil || len(list.GetMedia()) != 1 {
		t.Fatalf("another account's delete reached the photo: %+v err=%v", list, err)
	}

	live := []string{h.FilesDB.File.Query().OnlyX(ctx).ObjectKey, h.FilesDB.File.Query().OnlyX(ctx).ThumbnailKey}
	if !h.AllPresent(live) {
		t.Fatal("the photo's objects are missing before the delete")
	}
	if err := a.DeleteMedia(ctx, id); err != nil {
		t.Fatal(err)
	}
	list, err = a.ListMedia(ctx, "330100", "")
	if err != nil || len(list.GetMedia()) != 0 {
		t.Fatalf("after delete: %+v err=%v", list, err)
	}
	// The release went out with the delete; filesrv's queue then removes the objects.
	if pending, _ := h.BFF.FileOutbox().Pending(ctx); pending != 0 {
		t.Fatalf("%d releases still waiting after the delete", pending)
	}
	if err = h.Filesrv.Files().Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if h.AnyPresent(live) {
		t.Fatal("the photo's objects survived its last claim")
	}
	// A replayed delete answers like the first and holds nothing.
	if err := a.DeleteMedia(ctx, id); err != nil {
		t.Fatalf("replayed delete: %v", err)
	}
}

func TestChainReconcilesClaimWhenBusinessDeleteCommitsWithoutOutbox(t *testing.T) {
	h := NewChainHarness(t)
	ctx := context.Background()
	browser := h.FreshBrowser()
	owner, err := browser.Register(ctx, "media_reconcile", "password1", "A")
	if err != nil {
		t.Fatal(err)
	}
	seedCity(t, browser, "330100", "杭州市")
	deleted := h.UploadPhoto(browser, "330100", "", true)
	retained := h.UploadPhoto(browser, "330100", "", true)

	clients, err := upstream.Dial(h.bffCfg, []string{"filesrv", "tripmap"})
	if err != nil {
		t.Fatal(err)
	}
	defer clients.Close()
	tripmap := tripmapv1.NewMediaServiceClient(clients.Conn("tripmap"))
	if _, err := tripmap.DeleteMedia(rpcauth.WithCall(ctx, rpcauth.Call{UserID: owner}), &tripmapv1.DeleteMediaRequest{
		Id: deleted.MediaID, MutationId: uuid.NewString(),
	}); err != nil {
		t.Fatal(err)
	}
	reconciler := bfffilesrv.ClaimReconciler{
		Files: filesrvv1.NewFileServiceClient(clients.Conn("filesrv")), Tripmap: tripmap, Releases: h.BFF.FileOutbox(),
	}
	if _, err := reconciler.ReconcilePage(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if err := h.Filesrv.Files().Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if h.AnyPresent(deleted.Live) || !h.AllPresent(retained.Live) {
		t.Fatal("reconciliation did not remove only the file whose attachment was deleted")
	}
}

// A filesrv outage cannot lose a release and cannot fail a delete: the row goes at once, the claim waits
// in the BFF's durable outbox, the file lives on until the claim is delivered, and then it is removed.
func TestChainMediaDeleteSurvivesAFilesrvOutage(t *testing.T) {
	var down atomic.Bool
	inject := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		if down.Load() && strings.HasPrefix(info.FullMethod, "/filesrv.v1.FileService/") && strings.Contains(info.FullMethod, "Release") {
			return nil, status.Error(codes.Unavailable, "injected")
		}
		return next(ctx, req)
	}
	h := NewChainHarness(t, ChainFilesrvUnary{inject})
	ctx := context.Background()
	a := h.FreshBrowser()
	if _, err := a.Register(ctx, "media_out", "password1", "A"); err != nil {
		t.Fatal(err)
	}
	seedCity(t, a, "330100", "杭州市")
	up := h.UploadPhoto(a, "330100", "", true)

	down.Store(true)
	if err := a.DeleteMedia(ctx, up.MediaID); err != nil {
		t.Fatalf("a filesrv outage failed the delete: %v", err)
	}
	if n := h.TripmapDB.MediaObject.Query().CountX(ctx); n != 0 {
		t.Fatalf("%d media rows left", n)
	}
	if pending, _ := h.BFF.FileOutbox().Pending(ctx); pending != 1 {
		t.Fatalf("the release must wait in the outbox: %d", pending)
	}
	if err := h.Filesrv.Files().Drain(ctx); err != nil || !h.AllPresent(up.Live) {
		t.Fatalf("the file must live while its claim is held (drain: %v)", err)
	}

	// Still down: a pass backs off and keeps the row.
	outbox := h.BFF.FileOutbox()
	later := time.Now().UTC().Add(2 * time.Hour)
	outbox.SetClock(func() time.Time { return later })
	if n, err := outbox.RunOnce(ctx); err != nil || n != 0 {
		t.Fatalf("a pass during the outage: %d %v", n, err)
	}
	if pending, _ := outbox.Pending(ctx); pending != 1 {
		t.Fatalf("the release was dropped during the outage: %d", pending)
	}

	down.Store(false)
	later = later.Add(24 * time.Hour)
	if n, err := outbox.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("the pass after the outage: %d %v", n, err)
	}
	if pending, _ := outbox.Pending(ctx); pending != 0 {
		t.Fatalf("%d releases left after delivery", pending)
	}
	if err := h.Filesrv.Files().Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if h.AnyPresent(up.Live) {
		t.Fatal("the photo's objects survived its last claim")
	}
}

func photoPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func (b *Browser) PrepareUpload(ctx context.Context, msg *bfftripmapv1.PrepareUploadRequest) (*bfftripmapv1.PrepareUploadResponse, error) {
	csrf := b.refreshCSRF(ctx)
	req := connect.NewRequest(msg)
	b.writeHeaders(req, csrf, b.Origin)
	res, err := b.Media().PrepareUpload(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) CompleteUpload(ctx context.Context, id string) (*bfftripmapv1.MediaInfo, error) {
	csrf := b.refreshCSRF(ctx)
	req := connect.NewRequest(&bfftripmapv1.CompleteUploadRequest{Id: id})
	b.writeHeaders(req, csrf, b.Origin)
	res, err := b.Media().CompleteUpload(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg.GetMedia(), nil
}

func (b *Browser) ListMedia(ctx context.Context, region, trip string) (*bfftripmapv1.ListMediaResponse, error) {
	req := connect.NewRequest(&bfftripmapv1.ListMediaRequest{RegionCode: region, TripId: trip})
	b.withTripmapHeaders(req)
	res, err := b.Media().ListMedia(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) ReadMedia(ctx context.Context, id string, thumb bool) (*bfftripmapv1.ReadMediaResponse, error) {
	req := connect.NewRequest(&bfftripmapv1.ReadMediaRequest{Id: id, Thumbnail: thumb})
	b.withTripmapHeaders(req)
	res, err := b.Media().ReadMedia(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) DeleteMedia(ctx context.Context, id string) error {
	csrf := b.refreshCSRF(ctx)
	req := connect.NewRequest(&bfftripmapv1.DeleteMediaRequest{Id: id})
	b.writeHeaders(req, csrf, b.Origin)
	_, err := b.Media().DeleteMedia(ctx, req)
	return err
}
