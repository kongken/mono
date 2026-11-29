package timeline

import (
	"connectrpc.com/connect"
	"context"
	"errors"
	"log/slog"

	bfffilesrv "github.com/kongken/mono/internal/bff/filesrv"
	"github.com/kongken/mono/internal/bff/upstream"
	bff "github.com/kongken/mono/pkg/proto/bff/timeline/v1"
	bfftimelinev1connect "github.com/kongken/mono/pkg/proto/bff/timeline/v1/bfftimelinev1connect"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	v1 "github.com/kongken/mono/pkg/proto/timeline/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Releaser gives file claims back to filesrv durably (the BFF release outbox).
type Releaser interface {
	Release(ctx context.Context, releases ...bfffilesrv.Release) error
}

// HeavyProcedures are the media procedures that get the long request deadline: CompleteUpload makes filesrv read
// and process the uploaded image.
func HeavyProcedures() map[string]bool {
	return map[string]bool{bfftimelinev1connect.MediaServiceCompleteUploadProcedure: true}
}

// MediaHandler is the single orchestrator of Timeline attachments. Timeline decides who may attach, read and
// delete what; filesrv holds the bytes. Neither calls the other: this handler reserves, confirms, reads and
// releases on the signed-in user's behalf, and the release outbox compensates when one side succeeds and the
// other does not.
type MediaHandler struct {
	client   v1.MediaServiceClient
	files    filesrvv1.FileServiceClient
	releases Releaser
}

// NewMediaHandler wires the handler. files is the BFF's filesrv client and releases the outbox; both are required
// for the calls that touch files, and a missing one answers UNAVAILABLE instead of half-doing the work.
func NewMediaHandler(c grpc.ClientConnInterface, files *bfffilesrv.Client, releases Releaser) *MediaHandler {
	h := &MediaHandler{client: v1.NewMediaServiceClient(c), releases: releases}
	if files != nil {
		h.files = files.Files()
	}
	return h
}

// info copies an attachment one field at a time: the two contracts are generated from different proto packages on
// purpose, so a field added on one side has to be added here too — the compiler is what catches that.
func info(m *v1.MediaInfo) *bff.MediaInfo {
	if m == nil {
		return nil
	}
	return &bff.MediaInfo{
		MediaRef:    m.MediaRef,
		EntryRef:    m.EntryRef,
		Filename:    m.Filename,
		ContentType: m.ContentType,
		SizeBytes:   m.SizeBytes,
		Status:      m.Status,
		Revision:    m.Revision,
		CreatedAt:   m.CreatedAt,
	}
}

var errFilesUnavailable = connect.NewError(connect.CodeUnavailable, errors.New("file service unavailable"))

// definitive reports a business answer that will not change on retry: the caller's claim, if any, has to be given
// back. Anything else (a timeout, an outage) leaves the state as it is for the client to retry.
func definitive(err error) bool {
	switch status.Code(err) {
	case codes.NotFound, codes.InvalidArgument, codes.AlreadyExists, codes.ResourceExhausted, codes.FailedPrecondition, codes.PermissionDenied:
		return true
	}
	return false
}

func (m *MediaHandler) PrepareUpload(c context.Context, r *connect.Request[bff.PrepareUploadRequest]) (*connect.Response[bff.PrepareUploadResponse], error) {
	if m.files == nil {
		return nil, errFilesUnavailable
	}
	// The mutation id is the idempotency key of the file reservation too, so a retried prepare reuses one file.
	file, e := m.files.PrepareUpload(c, &filesrvv1.PrepareUploadRequest{
		Namespace: bfffilesrv.NamespaceTimeline, Filename: r.Msg.Filename, ContentType: r.Msg.ContentType,
		SizeBytes: r.Msg.SizeBytes, IdempotencyKey: r.Msg.MutationId,
	})
	if e != nil {
		return nil, upstream.ToConnect("filesrv", e)
	}
	reserved, e := m.client.ReserveMedia(c, &v1.ReserveMediaRequest{
		EntryRef: r.Msg.EntryRef, Filename: r.Msg.Filename, ContentType: r.Msg.ContentType, SizeBytes: r.Msg.SizeBytes,
		MutationId: r.Msg.MutationId, FileRef: file.File.GetFileRef(), UploadExpiresAt: file.ExpiresAt,
	})
	if e != nil {
		if definitive(e) {
			// Nothing will ever confirm this reservation; give the staged file back now rather than waiting for the
			// staging cleanup.
			if _, aerr := m.files.AbortUpload(c, &filesrvv1.AbortUploadRequest{FileRef: file.File.GetFileRef()}); aerr != nil {
				slog.Warn("timeline: could not abort an unused file reservation", "code", status.Code(aerr).String())
			}
		}
		return nil, upstream.ToConnect("timeline", e)
	}
	// Headers and expiry travel with the URL: the presigned PUT signs Content-Type, and a client that guesses its
	// own value is refused by the object store.
	return connect.NewResponse(&bff.PrepareUploadResponse{Media: info(reserved.Media), UploadUrl: file.UploadUrl, Headers: file.Headers, ExpiresAt: file.ExpiresAt}), nil
}

func (m *MediaHandler) CompleteUpload(c context.Context, r *connect.Request[bff.CompleteUploadRequest]) (*connect.Response[bff.CompleteUploadResponse], error) {
	if m.files == nil || m.releases == nil {
		return nil, errFilesUnavailable
	}
	pending, e := m.client.GetMediaForComplete(c, &v1.GetMediaForCompleteRequest{MediaRef: r.Msg.MediaRef, MutationId: r.Msg.MutationId})
	if e != nil {
		return nil, upstream.ToConnect("timeline", e)
	}
	done, e := m.files.CompleteUpload(c, &filesrvv1.CompleteUploadRequest{FileRef: pending.FileRef, Consumer: bfffilesrv.NamespaceTimeline, ConsumerRef: pending.ConsumerRef})
	if e != nil {
		return nil, upstream.ToConnect("filesrv", e)
	}
	f := done.File
	ready, e := m.client.ConfirmMediaReady(c, &v1.ConfirmMediaReadyRequest{
		MediaRef: r.Msg.MediaRef, MutationId: r.Msg.MutationId, FileRef: pending.FileRef,
		ContentType: f.GetContentType(), SizeBytes: f.GetSizeBytes(), Width: f.GetWidth(), Height: f.GetHeight(),
	})
	if e != nil {
		if definitive(e) {
			// The claim exists but Timeline refuses the attachment (deleted or trashed in between): give it back so
			// the file does not outlive its only reason to exist. A transient failure keeps the claim; the retry of
			// this call finds the file already ready and confirms.
			if rerr := m.releases.Release(c, bfffilesrv.Release{FileRef: pending.FileRef, Consumer: bfffilesrv.NamespaceTimeline, ConsumerRef: pending.ConsumerRef}); rerr != nil {
				slog.Error("timeline: could not record a file release", "error", rerr)
			}
		}
		return nil, upstream.ToConnect("timeline", e)
	}
	return connect.NewResponse(&bff.CompleteUploadResponse{Media: info(ready.Media)}), nil
}

func (m *MediaHandler) ListMedia(c context.Context, r *connect.Request[bff.ListMediaRequest]) (*connect.Response[bff.ListMediaResponse], error) {
	x, e := m.client.ListMedia(c, &v1.ListMediaRequest{EntryRef: r.Msg.EntryRef})
	if e != nil {
		return nil, upstream.ToConnect("timeline", e)
	}
	o := &bff.ListMediaResponse{}
	for _, v := range x.Media {
		o.Media = append(o.Media, info(v))
	}
	return connect.NewResponse(o), nil
}

// read authorizes the read at Timeline on every call and only then asks filesrv for a short-lived address. The
// address is never stored: a deleted attachment or a trashed entry stops issuing new ones at once.
func (m *MediaHandler) read(c context.Context, mediaRef string) (*bff.ReadMediaResponse, error) {
	if m.files == nil {
		return nil, errFilesUnavailable
	}
	ok, e := m.client.AuthorizeMediaRead(c, &v1.AuthorizeMediaReadRequest{MediaRef: mediaRef})
	if e != nil {
		return nil, upstream.ToConnect("timeline", e)
	}
	d, e := m.files.IssueDownloadURL(c, &filesrvv1.IssueDownloadURLRequest{FileRef: ok.FileRef, Variant: filesrvv1.FileVariant_FILE_VARIANT_ORIGINAL})
	if e != nil {
		return nil, upstream.ToConnect("filesrv", e)
	}
	contentType, filename := ok.ContentType, ok.Filename
	if contentType == "" {
		contentType = d.ContentType
	}
	if filename == "" {
		filename = d.Filename
	}
	return &bff.ReadMediaResponse{ContentType: contentType, Filename: filename, Url: d.Url, ExpiresAt: d.ExpiresAt}, nil
}

func (m *MediaHandler) ReadMedia(c context.Context, r *connect.Request[bff.ReadMediaRequest]) (*connect.Response[bff.ReadMediaResponse], error) {
	out, err := m.read(c, r.Msg.MediaRef)
	if err != nil {
		return nil, err
	}
	res := connect.NewResponse(out)
	// The address is a bearer capability: neither the response nor a proxy may keep it.
	res.Header().Set("Cache-Control", "no-store")
	return res, nil
}

func (m *MediaHandler) DeleteMedia(c context.Context, r *connect.Request[bff.DeleteMediaRequest]) (*connect.Response[bff.DeleteMediaResponse], error) {
	if m.releases == nil {
		return nil, errFilesUnavailable
	}
	x, e := m.client.DeleteMedia(c, &v1.DeleteMediaRequest{MediaRef: r.Msg.MediaRef, MutationId: r.Msg.MutationId, ExpectedRevision: r.Msg.ExpectedRevision})
	if e != nil {
		return nil, upstream.ToConnect("timeline", e)
	}
	// The row is closed and the receipt is recorded; the file follows through the outbox. Replaying the delete
	// returns the same release, so a crash between the two steps is repaired by the client's retry.
	if e = m.releases.Release(c, mediaReleases(x.Releases)...); e != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("could not record the file release; retry"))
	}
	return connect.NewResponse(&bff.DeleteMediaResponse{Receipt: &bff.MutationReceipt{MutationId: x.Receipt.MutationId, Operation: x.Receipt.Operation, ResultRevision: x.Receipt.ResultRevision}}), nil
}

func mediaReleases(in []*v1.FileRelease) []bfffilesrv.Release {
	out := make([]bfffilesrv.Release, 0, len(in))
	for _, r := range in {
		out = append(out, bfffilesrv.Release{FileRef: r.FileRef, Consumer: bfffilesrv.NamespaceTimeline, ConsumerRef: r.ConsumerRef})
	}
	return out
}

// MCPMedia adapts the handler to the MCP tools: the same checks and the same short-lived address as the browser.
type MCPMedia struct{ h *MediaHandler }

func (m *MediaHandler) MCP() *MCPMedia { return &MCPMedia{h: m} }

func (a *MCPMedia) ListMedia(ctx context.Context, req *v1.ListMediaRequest) (*v1.ListMediaResponse, error) {
	return a.h.client.ListMedia(ctx, req)
}

func (a *MCPMedia) Read(ctx context.Context, mediaRef string) (*bff.ReadMediaResponse, error) {
	out, err := a.h.read(ctx, mediaRef)
	if err != nil {
		var ce *connect.Error
		if errors.As(err, &ce) {
			return nil, status.Error(codes.Code(ce.Code()), ce.Message())
		}
		return nil, err
	}
	return out, nil
}

