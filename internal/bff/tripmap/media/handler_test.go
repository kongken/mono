package media

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	bfffilesrv "github.com/kongken/mono/internal/bff/filesrv"
	bff "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	tripmap "github.com/kongken/mono/pkg/proto/tripmap/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// fakeTripmap is Tripmap's business service: it records what the BFF asked and answers from a script.
type fakeTripmap struct {
	tripmap.MediaServiceClient
	reserveErr, confirmErr, deleteErr error
	reserved                          *tripmap.ReserveMediaRequest
	confirmed                         *tripmap.ConfirmMediaReadyRequest
	deleted                           *tripmap.DeleteMediaRequest
	authorized                        *tripmap.AuthorizeMediaReadRequest
	releases                          []*tripmap.FileRelease
}

func (f *fakeTripmap) ReserveMedia(_ context.Context, r *tripmap.ReserveMediaRequest, _ ...grpc.CallOption) (*tripmap.ReserveMediaResponse, error) {
	f.reserved = r
	if f.reserveErr != nil {
		return nil, f.reserveErr
	}
	return &tripmap.ReserveMediaResponse{Media: &tripmap.MediaInfo{Id: "42", Filename: r.Filename, ContentType: r.ContentType, SizeBytes: r.SizeBytes, Status: "pending", CreatedAt: timestamppb.Now()}}, nil
}
func (f *fakeTripmap) GetMediaForComplete(_ context.Context, r *tripmap.GetMediaForCompleteRequest, _ ...grpc.CallOption) (*tripmap.GetMediaForCompleteResponse, error) {
	return &tripmap.GetMediaForCompleteResponse{Media: &tripmap.MediaInfo{Id: r.Id}, FileRef: "fil_1", ConsumerRef: "med_abc"}, nil
}
func (f *fakeTripmap) ConfirmMediaReady(_ context.Context, r *tripmap.ConfirmMediaReadyRequest, _ ...grpc.CallOption) (*tripmap.ConfirmMediaReadyResponse, error) {
	f.confirmed = r
	if f.confirmErr != nil {
		return nil, f.confirmErr
	}
	return &tripmap.ConfirmMediaReadyResponse{Media: &tripmap.MediaInfo{Id: r.Id, ContentType: r.ContentType, Width: r.Width, Height: r.Height, Status: "ready"}}, nil
}
func (f *fakeTripmap) ListMedia(context.Context, *tripmap.ListMediaRequest, ...grpc.CallOption) (*tripmap.ListMediaResponse, error) {
	return &tripmap.ListMediaResponse{}, nil
}
func (f *fakeTripmap) AuthorizeMediaRead(_ context.Context, r *tripmap.AuthorizeMediaReadRequest, _ ...grpc.CallOption) (*tripmap.AuthorizeMediaReadResponse, error) {
	f.authorized = r
	if r.Id != "42" {
		return nil, status.Error(codes.NotFound, "media not found")
	}
	return &tripmap.AuthorizeMediaReadResponse{FileRef: "fil_1", Filename: "photo.jpg", ContentType: "image/jpeg"}, nil
}
func (f *fakeTripmap) DeleteMedia(_ context.Context, req *tripmap.DeleteMediaRequest, _ ...grpc.CallOption) (*tripmap.DeleteMediaResponse, error) {
	f.deleted = req
	if f.deleteErr != nil {
		return nil, f.deleteErr
	}
	return &tripmap.DeleteMediaResponse{Receipt: &tripmap.MediaMutationReceipt{
		MutationId: "mut_1", MediaId: "42", MediaRef: "med_opaque", EntryRef: "ent_opaque",
		ResultState: "deleting", ResultRevision: 9, ResultSnapshot: []byte(`{"id":"42"}`), SnapshotVersion: 3, Replayed: true,
	}, Releases: f.releases}, nil
}

// fakeFiles is filesrv as the BFF sees it.
type fakeFiles struct {
	filesrvv1.FileServiceClient
	prepared   *filesrvv1.PrepareUploadRequest
	aborted    []string
	completed  *filesrvv1.CompleteUploadRequest
	completeEr error
	issued     []*filesrvv1.IssueDownloadURLRequest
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
	return &filesrvv1.CompleteUploadResponse{File: &filesrvv1.FileInfo{FileRef: r.FileRef, Filename: "photo.jpg", ContentType: "image/jpeg", SizeBytes: 11, Width: 3, Height: 2}}, nil
}
func (f *fakeFiles) IssueDownloadURL(_ context.Context, r *filesrvv1.IssueDownloadURLRequest, _ ...grpc.CallOption) (*filesrvv1.IssueDownloadURLResponse, error) {
	f.issued = append(f.issued, r)
	return &filesrvv1.IssueDownloadURLResponse{Url: "https://objects.example.com/bucket/key?sig=2", ExpiresAt: timestamppb.New(time.Now().Add(5 * time.Minute))}, nil
}

type recordedReleases struct{ got []bfffilesrv.Release }

func (r *recordedReleases) Release(_ context.Context, rel ...bfffilesrv.Release) error {
	r.got = append(r.got, rel...)
	return nil
}

type fixture struct {
	h    *Handler
	tm   *fakeTripmap
	fs   *fakeFiles
	outb *recordedReleases
}

func newFixture() *fixture {
	f := &fixture{tm: &fakeTripmap{}, fs: &fakeFiles{}, outb: &recordedReleases{}}
	f.h = &Handler{client: f.tm, files: f.fs, releases: f.outb}
	return f
}

// The presigned PUT signs Content-Type: a BFF that hands the browser only the URL makes every upload fail with
// SignatureDoesNotMatch, so the headers and the expiry have to cross this boundary with it.
func TestPrepareUploadReservesAtBothServicesAndCarriesTheSignedHeaders(t *testing.T) {
	f := newFixture()
	answer, err := f.h.PrepareUpload(context.Background(), connect.NewRequest(&bff.PrepareUploadRequest{
		RegionCode: "US", Filename: "photo.jpg", ContentType: "image/jpeg", SizeBytes: 12,
		UploadId: "up_1", TripId: "trip_1", EntryRef: "ent_opaque",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if f.fs.prepared.Namespace != "tripmap" || f.fs.prepared.IdempotencyKey != "up_1" {
		t.Fatalf("filesrv reservation: %+v", f.fs.prepared)
	}
	if r := f.tm.reserved; r.FileRef != "fil_1" || r.UploadExpiresAt == nil || r.EntryRef != "ent_opaque" || r.UploadId != "up_1" || r.TripId != "trip_1" || r.RegionCode != "US" {
		t.Fatalf("tripmap reservation lost a field: %+v", r)
	}
	if answer.Msg.Headers["Content-Type"] != "image/jpeg" || answer.Msg.ExpiresAt == nil || answer.Msg.UploadUrl == "" || answer.Msg.Media.GetId() != "42" {
		t.Fatalf("headers, expiry or url were dropped: %+v", answer.Msg)
	}
}

func TestPrepareUploadAbortsTheStagedFileWhenTripmapRefuses(t *testing.T) {
	f := newFixture()
	f.tm.reserveErr = status.Error(codes.ResourceExhausted, "maximum 20 files per city")
	_, err := f.h.PrepareUpload(context.Background(), connect.NewRequest(&bff.PrepareUploadRequest{RegionCode: "US", Filename: "photo.jpg", ContentType: "image/jpeg", SizeBytes: 12, UploadId: "up_1"}))
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("err = %v", err)
	}
	if len(f.fs.aborted) != 1 || f.fs.aborted[0] != "fil_1" {
		t.Fatalf("aborted = %v, want the reserved file", f.fs.aborted)
	}
	// A transient failure keeps the reservation: the client retries with the same upload id.
	f = newFixture()
	f.tm.reserveErr = status.Error(codes.Unavailable, "down")
	if _, err = f.h.PrepareUpload(context.Background(), connect.NewRequest(&bff.PrepareUploadRequest{RegionCode: "US", Filename: "photo.jpg", ContentType: "image/jpeg", SizeBytes: 12, UploadId: "up_1"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("err = %v", err)
	}
	if len(f.fs.aborted) != 0 {
		t.Fatalf("a transient failure aborted the file: %v", f.fs.aborted)
	}
}

func TestCompleteUploadClaimsTheFileThenConfirmsWithTheCanonicalMetadata(t *testing.T) {
	f := newFixture()
	answer, err := f.h.CompleteUpload(context.Background(), connect.NewRequest(&bff.CompleteUploadRequest{Id: "42"}))
	if err != nil {
		t.Fatal(err)
	}
	if c := f.fs.completed; c.FileRef != "fil_1" || c.Consumer != "tripmap" || c.ConsumerRef != "med_abc" {
		t.Fatalf("claim: %+v", c)
	}
	if c := f.tm.confirmed; c.FileRef != "fil_1" || c.Width != 3 || c.Height != 2 || c.SizeBytes != 11 || c.ContentType != "image/jpeg" || c.Filename != "photo.jpg" {
		t.Fatalf("confirmation lost filesrv's metadata: %+v", c)
	}
	if answer.Msg.Media.Status != "ready" || len(f.outb.got) != 0 {
		t.Fatalf("answer %+v, releases %v", answer.Msg.Media, f.outb.got)
	}
}

func TestCompleteUploadGivesTheClaimBackWhenTripmapRefusesTheConfirmation(t *testing.T) {
	f := newFixture()
	f.tm.confirmErr = status.Error(codes.FailedPrecondition, "upload expired or deleted")
	if _, err := f.h.CompleteUpload(context.Background(), connect.NewRequest(&bff.CompleteUploadRequest{Id: "42"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("err = %v", err)
	}
	want := bfffilesrv.Release{FileRef: "fil_1", Consumer: "tripmap", ConsumerRef: "med_abc"}
	if len(f.outb.got) != 1 || f.outb.got[0] != want {
		t.Fatalf("releases = %v, want %v", f.outb.got, want)
	}
	// A transient failure keeps the claim: the retry finds the file ready and confirms.
	f = newFixture()
	f.tm.confirmErr = status.Error(codes.Unavailable, "down")
	if _, err := f.h.CompleteUpload(context.Background(), connect.NewRequest(&bff.CompleteUploadRequest{Id: "42"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("err = %v", err)
	}
	if len(f.outb.got) != 0 {
		t.Fatalf("a transient failure released the claim: %v", f.outb.got)
	}
}

func TestCompleteUploadStopsWhenFilesrvRefuses(t *testing.T) {
	f := newFixture()
	f.fs.completeEr = status.Error(codes.FailedPrecondition, "object not uploaded")
	if _, err := f.h.CompleteUpload(context.Background(), connect.NewRequest(&bff.CompleteUploadRequest{Id: "42"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("err = %v", err)
	}
	if f.tm.confirmed != nil || len(f.outb.got) != 0 {
		t.Fatal("an unconfirmed upload was marked ready or released")
	}
}

// ReadMedia answers with filesrv's short-lived address and never with bytes, and only after Tripmap said yes.
func TestReadMediaAuthorizesAtTripmapBeforeSigningAtFilesrv(t *testing.T) {
	f := newFixture()
	answer, err := f.h.ReadMedia(context.Background(), connect.NewRequest(&bff.ReadMediaRequest{Id: "42", Thumbnail: true}))
	if err != nil {
		t.Fatal(err)
	}
	if answer.Msg.Url == "" || answer.Msg.ExpiresAt == nil || answer.Msg.Filename != "photo.jpg" || answer.Msg.ContentType != "image/jpeg" {
		t.Fatalf("unexpected read: %+v", answer.Msg)
	}
	if answer.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("the address may be cached")
	}
	if !f.tm.authorized.Thumbnail || len(f.fs.issued) != 1 || f.fs.issued[0].Variant != filesrvv1.FileVariant_FILE_VARIANT_THUMBNAIL || f.fs.issued[0].FileRef != "fil_1" {
		t.Fatalf("variant was not carried: %+v %+v", f.tm.authorized, f.fs.issued)
	}
	if _, err = f.h.ReadMedia(context.Background(), connect.NewRequest(&bff.ReadMediaRequest{Id: "other"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("err = %v, want not found", err)
	}
	if len(f.fs.issued) != 1 {
		t.Fatalf("filesrv signed %d addresses; a refused read must not sign", len(f.fs.issued))
	}
}

func TestDeleteReleasesTheFileThroughTheOutboxAndKeepsTheReceipt(t *testing.T) {
	f := newFixture()
	f.tm.releases = []*tripmap.FileRelease{{FileRef: "fil_1", ConsumerRef: "med_opaque"}}
	expected := int64(8)
	deleted, err := f.h.DeleteMedia(context.Background(), connect.NewRequest(&bff.DeleteMediaRequest{
		MediaRef: "med_opaque", MutationId: "mut_1", ExpectedRevision: &expected,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if f.tm.deleted.GetMediaRef() != "med_opaque" || f.tm.deleted.GetMutationId() != "mut_1" || f.tm.deleted.GetExpectedRevision() != expected {
		t.Fatalf("delete fields were not forwarded: %v", f.tm.deleted)
	}
	r := deleted.Msg.GetReceipt()
	if r == nil || r.GetMediaRef() != "med_opaque" || r.GetEntryRef() != "ent_opaque" || r.GetResultRevision() != 9 || r.GetSnapshotVersion() != 3 || !bytes.Equal(r.GetResultSnapshot(), []byte(`{"id":"42"}`)) || !r.GetReplayed() {
		t.Fatalf("receipt fields were not preserved: %v", r)
	}
	want := bfffilesrv.Release{FileRef: "fil_1", Consumer: "tripmap", ConsumerRef: "med_opaque"}
	if len(f.outb.got) != 1 || f.outb.got[0] != want {
		t.Fatalf("releases = %v", f.outb.got)
	}
	f = newFixture()
	f.tm.deleteErr = errors.New("boom")
	if _, err = f.h.DeleteMedia(context.Background(), connect.NewRequest(&bff.DeleteMediaRequest{MediaRef: "med_opaque", MutationId: "mut_1"})); err == nil || len(f.outb.got) != 0 {
		t.Fatalf("a failed delete released a file: %v %v", err, f.outb.got)
	}
}

func TestWithoutFilesrvNothingIsHalfDone(t *testing.T) {
	h := &Handler{client: &fakeTripmap{}}
	if _, err := h.PrepareUpload(context.Background(), connect.NewRequest(&bff.PrepareUploadRequest{})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := h.CompleteUpload(context.Background(), connect.NewRequest(&bff.CompleteUploadRequest{Id: "42"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("complete: %v", err)
	}
	if _, err := h.ReadMedia(context.Background(), connect.NewRequest(&bff.ReadMediaRequest{Id: "42"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("read: %v", err)
	}
	if _, err := h.DeleteMedia(context.Background(), connect.NewRequest(&bff.DeleteMediaRequest{MediaRef: "med_opaque", MutationId: "mut_1"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("delete: %v", err)
	}
}
