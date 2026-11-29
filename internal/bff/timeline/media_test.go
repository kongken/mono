package timeline

import (
	"connectrpc.com/connect"
	"context"
	"errors"
	"testing"
	"time"

	bfffilesrv "github.com/kongken/mono/internal/bff/filesrv"
	bff "github.com/kongken/mono/pkg/proto/bff/timeline/v1"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	v1 "github.com/kongken/mono/pkg/proto/timeline/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// fakeTimeline is Timeline's business service: it records what the BFF asked and answers from a script.
type fakeTimeline struct {
	v1.MediaServiceClient
	reserveErr, confirmErr, deleteErr error
	reserved                          *v1.ReserveMediaRequest
	confirmed                         *v1.ConfirmMediaReadyRequest
	releases                          []*v1.FileRelease
	claimExists                       bool
}

func (f *fakeTimeline) ReserveMedia(_ context.Context, r *v1.ReserveMediaRequest, _ ...grpc.CallOption) (*v1.ReserveMediaResponse, error) {
	f.reserved = r
	if f.reserveErr != nil {
		return nil, f.reserveErr
	}
	return &v1.ReserveMediaResponse{Media: &v1.MediaInfo{MediaRef: "med_abc", EntryRef: r.EntryRef, Filename: r.Filename, ContentType: r.ContentType, SizeBytes: r.SizeBytes, Status: "pending", CreatedAt: timestamppb.Now()}}, nil
}
func (f *fakeTimeline) GetMediaForComplete(_ context.Context, r *v1.GetMediaForCompleteRequest, _ ...grpc.CallOption) (*v1.GetMediaForCompleteResponse, error) {
	return &v1.GetMediaForCompleteResponse{Media: &v1.MediaInfo{MediaRef: r.MediaRef}, FileRef: "fil_1", ConsumerRef: r.MediaRef}, nil
}
func (f *fakeTimeline) ConfirmMediaReady(_ context.Context, r *v1.ConfirmMediaReadyRequest, _ ...grpc.CallOption) (*v1.ConfirmMediaReadyResponse, error) {
	f.confirmed = r
	if f.confirmErr != nil {
		return nil, f.confirmErr
	}
	return &v1.ConfirmMediaReadyResponse{Media: &v1.MediaInfo{MediaRef: r.MediaRef, ContentType: r.ContentType, Status: "ready", SizeBytes: r.SizeBytes}}, nil
}
func (f *fakeTimeline) HasMediaClaim(context.Context, *v1.HasMediaClaimRequest, ...grpc.CallOption) (*v1.HasMediaClaimResponse, error) {
	return &v1.HasMediaClaimResponse{Exists: f.claimExists}, nil
}
func (f *fakeTimeline) ListMedia(context.Context, *v1.ListMediaRequest, ...grpc.CallOption) (*v1.ListMediaResponse, error) {
	return &v1.ListMediaResponse{Media: []*v1.MediaInfo{{MediaRef: "med_abc", Filename: "photo.jpg", CreatedAt: timestamppb.Now()}}}, nil
}
func (f *fakeTimeline) AuthorizeMediaRead(_ context.Context, r *v1.AuthorizeMediaReadRequest, _ ...grpc.CallOption) (*v1.AuthorizeMediaReadResponse, error) {
	if r.MediaRef != "med_abc" {
		return nil, status.Error(codes.NotFound, "media not found")
	}
	return &v1.AuthorizeMediaReadResponse{FileRef: "fil_1", Filename: "photo.jpg", ContentType: "image/jpeg"}, nil
}
func (f *fakeTimeline) DeleteMedia(_ context.Context, r *v1.DeleteMediaRequest, _ ...grpc.CallOption) (*v1.DeleteMediaResponse, error) {
	if f.deleteErr != nil {
		return nil, f.deleteErr
	}
	return &v1.DeleteMediaResponse{Receipt: &v1.MutationReceipt{MutationId: r.MutationId, Operation: "media_delete", ResultRevision: 2}, Releases: f.releases}, nil
}

// fakeFiles is filesrv as the BFF sees it.
type fakeFiles struct {
	filesrvv1.FileServiceClient
	prepared   *filesrvv1.PrepareUploadRequest
	aborted    []string
	completed  *filesrvv1.CompleteUploadRequest
	completeEr error
	issued     []string
}

func (f *fakeFiles) PrepareUpload(_ context.Context, r *filesrvv1.PrepareUploadRequest, _ ...grpc.CallOption) (*filesrvv1.PrepareUploadResponse, error) {
	f.prepared = r
	return &filesrvv1.PrepareUploadResponse{
		File:      &filesrvv1.FileInfo{FileRef: "fil_1", Namespace: r.Namespace},
		UploadUrl: "https://objects.example.com/bucket/staging?sig=1",
		Headers:   map[string]string{"Content-Type": r.ContentType},
		ExpiresAt: timestamppb.New(time.Now().Add(10 * time.Minute)),
	}, nil
}
func (f *fakeFiles) AbortUpload(_ context.Context, r *filesrvv1.AbortUploadRequest, _ ...grpc.CallOption) (*filesrvv1.AbortUploadResponse, error) {
	f.aborted = append(f.aborted, r.FileRef)
	return &filesrvv1.AbortUploadResponse{}, nil
}
func (f *fakeFiles) CompleteUpload(_ context.Context, r *filesrvv1.CompleteUploadRequest, _ ...grpc.CallOption) (*filesrvv1.CompleteUploadResponse, error) {
	f.completed = r
	if f.completeEr != nil {
		return nil, f.completeEr
	}
	return &filesrvv1.CompleteUploadResponse{File: &filesrvv1.FileInfo{FileRef: r.FileRef, ContentType: "image/jpeg", SizeBytes: 11, Width: 3, Height: 2}}, nil
}
func (f *fakeFiles) IssueDownloadURL(_ context.Context, r *filesrvv1.IssueDownloadURLRequest, _ ...grpc.CallOption) (*filesrvv1.IssueDownloadURLResponse, error) {
	f.issued = append(f.issued, r.FileRef)
	return &filesrvv1.IssueDownloadURLResponse{Url: "https://objects.example.com/bucket/key?sig=2", ExpiresAt: timestamppb.New(time.Now().Add(5 * time.Minute))}, nil
}

type recordedReleases struct{ got []bfffilesrv.Release }

func (r *recordedReleases) Release(_ context.Context, rel ...bfffilesrv.Release) error {
	r.got = append(r.got, rel...)
	return nil
}

type fixture struct {
	h    *MediaHandler
	tl   *fakeTimeline
	fs   *fakeFiles
	outb *recordedReleases
}

func newFixture() *fixture {
	f := &fixture{tl: &fakeTimeline{}, fs: &fakeFiles{}, outb: &recordedReleases{}}
	f.h = &MediaHandler{client: f.tl, files: f.fs, releases: f.outb}
	return f
}

// The presigned PUT signs Content-Type: a BFF that hands the browser only the URL makes every upload fail with
// SignatureDoesNotMatch, so the headers and the expiry have to cross this boundary with it.
func TestPrepareUploadReservesAtBothServicesAndCarriesTheSignedHeaders(t *testing.T) {
	f := newFixture()
	answer, err := f.h.PrepareUpload(context.Background(), connect.NewRequest(&bff.PrepareUploadRequest{EntryRef: "ent_abc", Filename: "photo.jpg", ContentType: "image/jpeg", SizeBytes: 12, MutationId: "mutation-1"}))
	if err != nil {
		t.Fatal(err)
	}
	if f.fs.prepared.Namespace != "timeline" || f.fs.prepared.IdempotencyKey != "mutation-1" {
		t.Fatalf("filesrv reservation: %+v", f.fs.prepared)
	}
	if f.tl.reserved.FileRef != "fil_1" || f.tl.reserved.UploadExpiresAt == nil {
		t.Fatalf("timeline reservation lost the file or its window: %+v", f.tl.reserved)
	}
	if answer.Msg.Headers["Content-Type"] != "image/jpeg" || answer.Msg.ExpiresAt == nil || answer.Msg.UploadUrl == "" {
		t.Fatalf("headers, expiry or url were dropped: %+v", answer.Msg)
	}
	if answer.Msg.Media.CreatedAt == nil || answer.Msg.Media.MediaRef != "med_abc" {
		t.Fatalf("media: %+v", answer.Msg.Media)
	}
}

func TestPrepareUploadPreservesTheOriginalReservationOnConflict(t *testing.T) {
	f := newFixture()
	f.tl.reserveErr = status.Error(codes.AlreadyExists, "different entry for this mutation")
	_, err := f.h.PrepareUpload(context.Background(), connect.NewRequest(&bff.PrepareUploadRequest{EntryRef: "ent_gone", Filename: "photo.jpg", ContentType: "image/jpeg", SizeBytes: 12, MutationId: "mutation-1"}))
	if connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("err = %v, want already exists", err)
	}
	if len(f.fs.aborted) != 0 {
		t.Fatalf("conflicting replay aborted the original reservation: %v", f.fs.aborted)
	}
	// A transient failure keeps the reservation: the client retries with the same mutation id.
	f = newFixture()
	f.tl.reserveErr = status.Error(codes.Unavailable, "down")
	if _, err = f.h.PrepareUpload(context.Background(), connect.NewRequest(&bff.PrepareUploadRequest{EntryRef: "ent_abc", Filename: "photo.jpg", ContentType: "image/jpeg", SizeBytes: 12, MutationId: "mutation-1"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("err = %v, want unavailable", err)
	}
	if len(f.fs.aborted) != 0 {
		t.Fatalf("a transient failure aborted the file: %v", f.fs.aborted)
	}
}

func TestCompleteUploadClaimsTheFileThenConfirmsWithTheCanonicalMetadata(t *testing.T) {
	f := newFixture()
	answer, err := f.h.CompleteUpload(context.Background(), connect.NewRequest(&bff.CompleteUploadRequest{MediaRef: "med_abc", MutationId: "mutation-1"}))
	if err != nil {
		t.Fatal(err)
	}
	if c := f.fs.completed; c.FileRef != "fil_1" || c.Consumer != "timeline" || c.ConsumerRef != "med_abc" {
		t.Fatalf("claim: %+v", c)
	}
	if c := f.tl.confirmed; c.FileRef != "fil_1" || c.Width != 3 || c.Height != 2 || c.SizeBytes != 11 || c.ContentType != "image/jpeg" {
		t.Fatalf("confirmation lost filesrv's metadata: %+v", c)
	}
	if answer.Msg.Media.Status != "ready" || len(f.outb.got) != 0 {
		t.Fatalf("answer %+v, releases %v", answer.Msg.Media, f.outb.got)
	}
}

func TestCompleteUploadGivesTheClaimBackWhenTimelineRefusesTheConfirmation(t *testing.T) {
	f := newFixture()
	f.tl.confirmErr = status.Error(codes.NotFound, "media not found")
	if _, err := f.h.CompleteUpload(context.Background(), connect.NewRequest(&bff.CompleteUploadRequest{MediaRef: "med_abc", MutationId: "mutation-1"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("err = %v", err)
	}
	want := bfffilesrv.Release{FileRef: "fil_1", Consumer: "timeline", ConsumerRef: "med_abc"}
	if len(f.outb.got) != 1 || f.outb.got[0] != want {
		t.Fatalf("releases = %v, want %v", f.outb.got, want)
	}
	// A transient failure keeps the claim: the retry finds the file ready and confirms.
	f = newFixture()
	f.tl.confirmErr = status.Error(codes.Unavailable, "down")
	if _, err := f.h.CompleteUpload(context.Background(), connect.NewRequest(&bff.CompleteUploadRequest{MediaRef: "med_abc", MutationId: "mutation-1"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("err = %v", err)
	}
	if len(f.outb.got) != 0 {
		t.Fatalf("a transient failure released the claim: %v", f.outb.got)
	}
}

func TestCompleteUploadStopsWhenFilesrvRefuses(t *testing.T) {
	f := newFixture()
	f.fs.completeEr = status.Error(codes.FailedPrecondition, "object not uploaded")
	if _, err := f.h.CompleteUpload(context.Background(), connect.NewRequest(&bff.CompleteUploadRequest{MediaRef: "med_abc", MutationId: "mutation-1"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("err = %v", err)
	}
	if f.tl.confirmed != nil || len(f.outb.got) != 0 {
		t.Fatal("an unconfirmed upload was marked ready or released")
	}
}

func TestCompleteUploadKeepsTheClaimWhenTimelineMovesTheEntryToTrash(t *testing.T) {
	f := newFixture()
	f.tl.confirmErr = status.Error(codes.NotFound, "entry in trash")
	f.tl.claimExists = true
	_, err := f.h.CompleteUpload(context.Background(), connect.NewRequest(&bff.CompleteUploadRequest{
		MediaRef: "med_abc", MutationId: "mutation-1",
	}))
	if connect.CodeOf(err) != connect.CodeNotFound || len(f.outb.got) != 0 {
		t.Fatalf("err = %v, releases = %v", err, f.outb.got)
	}
}

func TestListCarriesTheAttachmentAsIs(t *testing.T) {
	listed, err := newFixture().h.ListMedia(context.Background(), connect.NewRequest(&bff.ListMediaRequest{EntryRef: "ent_abc"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Msg.Media) != 1 || listed.Msg.Media[0].Filename != "photo.jpg" || listed.Msg.Media[0].CreatedAt == nil {
		t.Fatalf("unexpected list: %+v", listed.Msg.Media)
	}
}

// ReadMedia answers with filesrv's short-lived address and never with bytes, and only after Timeline said yes.
func TestReadMediaAuthorizesAtTimelineBeforeSigningAtFilesrv(t *testing.T) {
	f := newFixture()
	answer, err := f.h.ReadMedia(context.Background(), connect.NewRequest(&bff.ReadMediaRequest{MediaRef: "med_abc"}))
	if err != nil {
		t.Fatal(err)
	}
	if answer.Msg.Url == "" || answer.Msg.ExpiresAt == nil || answer.Msg.Filename != "photo.jpg" || answer.Msg.ContentType != "image/jpeg" {
		t.Fatalf("unexpected read: %+v", answer.Msg)
	}
	if answer.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("the address may be cached")
	}
	if _, err = f.h.ReadMedia(context.Background(), connect.NewRequest(&bff.ReadMediaRequest{MediaRef: "med_other"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("err = %v, want not found", err)
	}
	if len(f.fs.issued) != 1 {
		t.Fatalf("filesrv signed %d addresses; a refused read must not sign", len(f.fs.issued))
	}
}

func TestDeleteReleasesTheFileThroughTheOutbox(t *testing.T) {
	f := newFixture()
	f.tl.releases = []*v1.FileRelease{{FileRef: "fil_1", ConsumerRef: "med_abc"}}
	answer, err := f.h.DeleteMedia(context.Background(), connect.NewRequest(&bff.DeleteMediaRequest{MediaRef: "med_abc", MutationId: "m1", ExpectedRevision: 1}))
	if err != nil {
		t.Fatal(err)
	}
	if answer.Msg.Receipt == nil || answer.Msg.Receipt.Operation != "media_delete" {
		t.Fatalf("unexpected receipt: %+v", answer.Msg.Receipt)
	}
	want := bfffilesrv.Release{FileRef: "fil_1", Consumer: "timeline", ConsumerRef: "med_abc"}
	if len(f.outb.got) != 1 || f.outb.got[0] != want {
		t.Fatalf("releases = %v", f.outb.got)
	}
	f = newFixture()
	f.tl.deleteErr = errors.New("boom")
	if _, err = f.h.DeleteMedia(context.Background(), connect.NewRequest(&bff.DeleteMediaRequest{MediaRef: "med_abc", MutationId: "m1", ExpectedRevision: 1})); err == nil || len(f.outb.got) != 0 {
		t.Fatalf("a failed delete released a file: %v %v", err, f.outb.got)
	}
}

func TestWithoutFilesrvNothingIsHalfDone(t *testing.T) {
	h := &MediaHandler{client: &fakeTimeline{}}
	if _, err := h.PrepareUpload(context.Background(), connect.NewRequest(&bff.PrepareUploadRequest{})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := h.DeleteMedia(context.Background(), connect.NewRequest(&bff.DeleteMediaRequest{MediaRef: "med_abc", MutationId: "m1", ExpectedRevision: 1})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("delete: %v", err)
	}
}
