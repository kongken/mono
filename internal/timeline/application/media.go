package application

import (
	"context"
	"errors"

	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/timeline/media"
	timelinev1 "github.com/kongken/mono/pkg/proto/timeline/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// MediaService is the business-only attachment contract: no object storage, no signing. The BFF
// orchestrates it together with filesrv.
type MediaService struct {
	timelinev1.UnimplementedMediaServiceServer
	store *media.Store
}

func NewMediaService(s *media.Store) *MediaService { return &MediaService{store: s} }

func mediaInfo(m *media.Media) *timelinev1.MediaInfo {
	return &timelinev1.MediaInfo{MediaRef: m.Ref, EntryRef: m.EntryRef, Filename: m.Filename, ContentType: m.ContentType, SizeBytes: m.SizeBytes, Status: m.Status, Revision: int64(m.Revision), CreatedAt: timestamppb.New(m.CreatedAt)}
}

// mediaStatus keeps the failure boundary diagnosable without echoing internals: a missing, foreign or
// unreadable attachment is NOT_FOUND, a malformed request INVALID_ARGUMENT, a reused mutation_id
// ALREADY_EXISTS, a full entry RESOURCE_EXHAUSTED.
func mediaStatus(err error) error {
	switch {
	case errors.Is(err, media.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, media.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, media.ErrConflict):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, media.ErrQuota):
		return status.Error(codes.ResourceExhausted, err.Error())
	default:
		return status.Error(codes.Internal, "media request failed")
	}
}

func (s *MediaService) ReserveMedia(ctx context.Context, req *timelinev1.ReserveMediaRequest) (*timelinev1.ReserveMediaResponse, error) {
	m, err := media.Reserve(ctx, s.store, rpcauth.CallFrom(ctx).UserID, media.Reservation{
		EntryRef: req.EntryRef, Filename: req.Filename, ContentType: req.ContentType, SizeBytes: req.SizeBytes,
		MutationID: req.MutationId, FileRef: req.FileRef, ExpiresAt: req.GetUploadExpiresAt().AsTime(),
	})
	if err != nil {
		return nil, mediaStatus(err)
	}
	return &timelinev1.ReserveMediaResponse{Media: mediaInfo(m)}, nil
}

func (s *MediaService) GetMediaForComplete(ctx context.Context, req *timelinev1.GetMediaForCompleteRequest) (*timelinev1.GetMediaForCompleteResponse, error) {
	m, fileRef, err := media.ForComplete(ctx, s.store, rpcauth.CallFrom(ctx).UserID, req.MediaRef, req.MutationId)
	if err != nil {
		return nil, mediaStatus(err)
	}
	return &timelinev1.GetMediaForCompleteResponse{Media: mediaInfo(m), FileRef: fileRef, ConsumerRef: m.Ref}, nil
}

func (s *MediaService) ConfirmMediaReady(ctx context.Context, req *timelinev1.ConfirmMediaReadyRequest) (*timelinev1.ConfirmMediaReadyResponse, error) {
	m, err := media.Confirm(ctx, s.store, rpcauth.CallFrom(ctx).UserID, req.MediaRef, req.MutationId, media.Ready{
		FileRef: req.FileRef, ContentType: req.ContentType, SizeBytes: req.SizeBytes, Width: int(req.Width), Height: int(req.Height),
	})
	if err != nil {
		return nil, mediaStatus(err)
	}
	return &timelinev1.ConfirmMediaReadyResponse{Media: mediaInfo(m)}, nil
}

func (s *MediaService) ListMedia(ctx context.Context, req *timelinev1.ListMediaRequest) (*timelinev1.ListMediaResponse, error) {
	rows, err := media.List(ctx, s.store, rpcauth.CallFrom(ctx).UserID, req.EntryRef)
	if err != nil {
		return nil, mediaStatus(err)
	}
	out := &timelinev1.ListMediaResponse{}
	for _, m := range rows {
		out.Media = append(out.Media, mediaInfo(m))
	}
	return out, nil
}

func (s *MediaService) AuthorizeMediaRead(ctx context.Context, req *timelinev1.AuthorizeMediaReadRequest) (*timelinev1.AuthorizeMediaReadResponse, error) {
	r, err := media.AuthorizeRead(ctx, s.store, rpcauth.CallFrom(ctx).UserID, req.MediaRef)
	if err != nil {
		return nil, mediaStatus(err)
	}
	return &timelinev1.AuthorizeMediaReadResponse{FileRef: r.FileRef, Filename: r.Filename, ContentType: r.ContentType}, nil
}

func (s *MediaService) DeleteMedia(ctx context.Context, req *timelinev1.DeleteMediaRequest) (*timelinev1.DeleteMediaResponse, error) {
	d, err := media.Delete(ctx, s.store, rpcauth.CallFrom(ctx).UserID, req.MediaRef, req.MutationId, int(req.ExpectedRevision))
	if err != nil {
		return nil, mediaStatus(err)
	}
	out := &timelinev1.DeleteMediaResponse{Receipt: receiptResponse(d.Receipt, false)}
	if d.FileRef != "" {
		out.Releases = []*timelinev1.FileRelease{{FileRef: d.FileRef, ConsumerRef: req.MediaRef}}
	}
	return out, nil
}

func (s *MediaService) IsMediaReady(ctx context.Context, req *timelinev1.IsMediaReadyRequest) (*timelinev1.IsMediaReadyResponse, error) {
	ready, err := media.IsReady(ctx, s.store, req.MediaRef)
	if err != nil {
		return nil, mediaStatus(err)
	}
	return &timelinev1.IsMediaReadyResponse{Ready: ready}, nil
}

func (s *MediaService) HasMediaClaim(ctx context.Context, req *timelinev1.HasMediaClaimRequest) (*timelinev1.HasMediaClaimResponse, error) {
	exists, err := media.HasClaim(ctx, s.store, req.GetMediaRef(), req.GetFileRef())
	if err != nil {
		return nil, mediaStatus(err)
	}
	return &timelinev1.HasMediaClaimResponse{Exists: exists}, nil
}
