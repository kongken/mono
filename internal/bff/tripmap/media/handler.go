package media

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	bfffilesrv "github.com/kongken/mono/internal/bff/filesrv"
	"github.com/kongken/mono/internal/bff/upstream"
	bfftripmapv1 "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	tripmapv1 "github.com/kongken/mono/pkg/proto/tripmap/v1"
	"google.golang.org/grpc/status"
)

// Handler is the single orchestrator of Tripmap city media. Tripmap decides who may attach, read and delete
// what; filesrv holds the bytes. Neither calls the other: this handler reserves, confirms, reads and releases
// on the signed-in user's behalf, and the release outbox compensates when one side succeeds and the other does
// not.
type Handler struct {
	client   tripmapv1.MediaServiceClient
	files    filesrvv1.FileServiceClient
	releases bfffilesrv.Releaser
}

// New wires the handler. files and releases are required for the calls that touch files; a missing one answers
// UNAVAILABLE instead of half-doing the work.
func New(client tripmapv1.MediaServiceClient, files *bfffilesrv.Client, releases bfffilesrv.Releaser) *Handler {
	h := &Handler{client: client, releases: releases}
	if files != nil {
		h.files = files.Files()
	}
	return h
}

func (h *Handler) tripmap(ctx context.Context, req connect.AnyRequest) context.Context {
	return upstream.WithTripmapHeaders(ctx, req.Header())
}

func (h *Handler) PrepareUpload(ctx context.Context, req *connect.Request[bfftripmapv1.PrepareUploadRequest]) (*connect.Response[bfftripmapv1.PrepareUploadResponse], error) {
	if h.files == nil {
		return nil, bfffilesrv.ErrUnavailable
	}
	in := req.Msg
	// The upload id is the idempotency key of the file reservation too, so a retried prepare reuses one file.
	file, err := h.files.PrepareUpload(ctx, &filesrvv1.PrepareUploadRequest{
		Namespace: bfffilesrv.NamespaceTripmap, Filename: in.GetFilename(), ContentType: in.GetContentType(),
		SizeBytes: in.GetSizeBytes(), IdempotencyKey: in.GetUploadId(),
	})
	if err != nil {
		return nil, upstream.ToConnect("filesrv", err)
	}
	reserved, err := h.client.ReserveMedia(h.tripmap(ctx, req), &tripmapv1.ReserveMediaRequest{
		RegionCode: in.GetRegionCode(), Filename: in.GetFilename(), ContentType: in.GetContentType(),
		SizeBytes: in.GetSizeBytes(), UploadId: in.GetUploadId(), TripId: in.GetTripId(), EntryRef: in.GetEntryRef(),
		FileRef: file.GetFile().GetFileRef(), UploadExpiresAt: file.GetExpiresAt(),
	})
	if err != nil {
		if bfffilesrv.Definitive(err) {
			// Nothing will ever confirm this reservation; give the staged file back now rather than waiting for
			// the staging cleanup.
			if _, aerr := h.files.AbortUpload(ctx, &filesrvv1.AbortUploadRequest{FileRef: file.GetFile().GetFileRef()}); aerr != nil {
				slog.Warn("tripmap: could not abort an unused file reservation", "code", status.Code(aerr).String())
			}
		}
		return nil, upstream.ToConnect("tripmap", err)
	}
	// Headers and expiry travel with the URL: the presigned PUT signs Content-Type, and a client that guesses its
	// own value is refused by the object store.
	return connect.NewResponse(&bfftripmapv1.PrepareUploadResponse{
		Media: mapMedia(reserved.GetMedia()), UploadUrl: file.GetUploadUrl(), Headers: file.GetHeaders(), ExpiresAt: file.GetExpiresAt(),
	}), nil
}

func (h *Handler) CompleteUpload(ctx context.Context, req *connect.Request[bfftripmapv1.CompleteUploadRequest]) (*connect.Response[bfftripmapv1.CompleteUploadResponse], error) {
	if h.files == nil || h.releases == nil {
		return nil, bfffilesrv.ErrUnavailable
	}
	tctx := h.tripmap(ctx, req)
	pending, err := h.client.GetMediaForComplete(tctx, &tripmapv1.GetMediaForCompleteRequest{Id: req.Msg.GetId()})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	done, err := h.files.CompleteUpload(ctx, &filesrvv1.CompleteUploadRequest{
		FileRef: pending.GetFileRef(), Consumer: bfffilesrv.NamespaceTripmap, ConsumerRef: pending.GetConsumerRef(),
	})
	if err != nil {
		return nil, upstream.ToConnect("filesrv", err)
	}
	f := done.GetFile()
	ready, err := h.client.ConfirmMediaReady(tctx, &tripmapv1.ConfirmMediaReadyRequest{
		Id: req.Msg.GetId(), FileRef: pending.GetFileRef(), ContentType: f.GetContentType(), Filename: f.GetFilename(),
		SizeBytes: f.GetSizeBytes(), Width: f.GetWidth(), Height: f.GetHeight(),
	})
	if err != nil {
		if bfffilesrv.Definitive(err) {
			// The claim exists but Tripmap refuses the attachment (deleted in between): give it back so the file
			// does not outlive its only reason to exist. A transient failure keeps the claim; the retry of this
			// call finds the file already ready and confirms.
			if rerr := h.releases.Release(ctx, bfffilesrv.Release{FileRef: pending.GetFileRef(), Consumer: bfffilesrv.NamespaceTripmap, ConsumerRef: pending.GetConsumerRef()}); rerr != nil {
				slog.Error("tripmap: could not record a file release", "error", rerr)
			}
		}
		return nil, upstream.ToConnect("tripmap", err)
	}
	return connect.NewResponse(&bfftripmapv1.CompleteUploadResponse{Media: mapMedia(ready.GetMedia())}), nil
}

func (h *Handler) ListMedia(ctx context.Context, req *connect.Request[bfftripmapv1.ListMediaRequest]) (*connect.Response[bfftripmapv1.ListMediaResponse], error) {
	out, err := h.client.ListMedia(h.tripmap(ctx, req), &tripmapv1.ListMediaRequest{
		RegionCode: req.Msg.GetRegionCode(), TripId: req.Msg.GetTripId(),
	})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	return connect.NewResponse(&bfftripmapv1.ListMediaResponse{Media: mapMediaList(out.GetMedia())}), nil
}

// ReadMedia authorizes the read at Tripmap on every call and only then asks filesrv for a short-lived address.
// The address is never stored: a deleted attachment stops issuing new ones at once.
func (h *Handler) ReadMedia(ctx context.Context, req *connect.Request[bfftripmapv1.ReadMediaRequest]) (*connect.Response[bfftripmapv1.ReadMediaResponse], error) {
	if h.files == nil {
		return nil, bfffilesrv.ErrUnavailable
	}
	ok, err := h.client.AuthorizeMediaRead(h.tripmap(ctx, req), &tripmapv1.AuthorizeMediaReadRequest{
		Id: req.Msg.GetId(), Thumbnail: req.Msg.GetThumbnail(),
	})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	variant := filesrvv1.FileVariant_FILE_VARIANT_ORIGINAL
	if req.Msg.GetThumbnail() {
		variant = filesrvv1.FileVariant_FILE_VARIANT_THUMBNAIL
	}
	d, err := h.files.IssueDownloadURL(ctx, &filesrvv1.IssueDownloadURLRequest{FileRef: ok.GetFileRef(), Variant: variant})
	if err != nil {
		return nil, upstream.ToConnect("filesrv", err)
	}
	res := connect.NewResponse(&bfftripmapv1.ReadMediaResponse{
		ContentType: firstNonEmpty(ok.GetContentType(), d.GetContentType()), Filename: firstNonEmpty(ok.GetFilename(), d.GetFilename()),
		Url: d.GetUrl(), ExpiresAt: d.GetExpiresAt(),
	})
	// The address is a bearer capability: neither the response nor a proxy may keep it.
	res.Header().Set("Cache-Control", "no-store")
	return res, nil
}

func (h *Handler) DeleteMedia(ctx context.Context, req *connect.Request[bfftripmapv1.DeleteMediaRequest]) (*connect.Response[bfftripmapv1.DeleteMediaResponse], error) {
	if h.releases == nil {
		return nil, bfffilesrv.ErrUnavailable
	}
	out, err := h.client.DeleteMedia(h.tripmap(ctx, req), &tripmapv1.DeleteMediaRequest{
		Id: req.Msg.GetId(), MediaRef: req.Msg.GetMediaRef(), MutationId: req.Msg.GetMutationId(), ExpectedRevision: req.Msg.ExpectedRevision,
	})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	// The row is gone and the receipt is recorded; the file follows through the outbox. Replaying the delete
	// returns the same release, so a crash between the two steps is repaired by the client's retry.
	if err = h.releases.Release(ctx, Releases(out.GetReleases())...); err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("could not record the file release; retry"))
	}
	var receipt *bfftripmapv1.MediaMutationReceipt
	if r := out.GetReceipt(); r != nil {
		receipt = &bfftripmapv1.MediaMutationReceipt{
			MutationId: r.GetMutationId(), MediaId: r.GetMediaId(), ResultState: r.GetResultState(), Replayed: r.GetReplayed(), RecordedAt: r.GetRecordedAt(),
			MediaRef: r.GetMediaRef(), EntryRef: r.GetEntryRef(), ResultRevision: r.GetResultRevision(), ResultSnapshot: r.GetResultSnapshot(), SnapshotVersion: r.GetSnapshotVersion(),
		}
	}
	return connect.NewResponse(&bfftripmapv1.DeleteMediaResponse{Receipt: receipt}), nil
}

// Releases turns the claims Tripmap names into outbox entries.
func Releases(in []*tripmapv1.FileRelease) []bfffilesrv.Release {
	out := make([]bfffilesrv.Release, 0, len(in))
	for _, r := range in {
		out = append(out, bfffilesrv.Release{FileRef: r.GetFileRef(), Consumer: bfffilesrv.NamespaceTripmap, ConsumerRef: r.GetConsumerRef()})
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
