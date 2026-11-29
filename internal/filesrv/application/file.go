// Package application serves the internal filesrv.v1 gRPC contract.
package application

import (
	"context"
	"errors"
	"strings"

	"github.com/kongken/mono/internal/filesrv/files"
	"github.com/kongken/mono/internal/platform/rpcauth"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// FileService implements filesrv.v1.FileService.
type FileService struct {
	filesrvv1.UnimplementedFileServiceServer
	svc *files.Service
}

func NewFileService(svc *files.Service) *FileService { return &FileService{svc: svc} }

// statusOf maps core errors to gRPC codes. Internal detail never reaches the caller.
func statusOf(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, files.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, files.ErrNotFound):
		return status.Error(codes.NotFound, files.ErrNotFound.Error())
	case errors.Is(err, files.ErrConflict):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, files.ErrExpired), errors.Is(err, files.ErrDeleted), errors.Is(err, files.ErrNotUploaded), errors.Is(err, files.ErrSigningMissing):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, files.ErrRateLimited):
		return status.Error(codes.ResourceExhausted, err.Error())
	case errors.Is(err, files.ErrBusy):
		return status.Error(codes.Unavailable, err.Error())
	case errors.Is(err, files.ErrUnavailable):
		return status.Error(codes.Unavailable, files.ErrUnavailable.Error())
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return status.Error(codes.Unavailable, "file service timed out; retry")
	}
	return status.Error(codes.Internal, "file service failed")
}

func caller(ctx context.Context) (string, error) {
	id, ok := rpcauth.UserIDFrom(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "sign in required")
	}
	return id, nil
}

func fileInfo(i *files.Info) *filesrvv1.FileInfo {
	if i == nil {
		return nil
	}
	return &filesrvv1.FileInfo{
		FileRef: i.Ref, Namespace: i.Namespace, Filename: i.Filename, ContentType: i.ContentType, SizeBytes: i.SizeBytes,
		Sha256: i.SHA256, Width: int32(i.Width), Height: int32(i.Height), HasThumbnail: i.HasThumbnail, State: i.State,
		CreatedAt: timestamppb.New(i.CreatedAt),
	}
}

func variant(v filesrvv1.FileVariant) files.Variant {
	if v == filesrvv1.FileVariant_FILE_VARIANT_THUMBNAIL {
		return files.VariantThumbnail
	}
	return files.VariantOriginal
}

func (s *FileService) PrepareUpload(ctx context.Context, req *filesrvv1.PrepareUploadRequest) (*filesrvv1.PrepareUploadResponse, error) {
	owner, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	up, err := s.svc.PrepareUpload(ctx, files.UploadRequest{
		Owner: owner, Namespace: req.GetNamespace(), Filename: req.GetFilename(), ContentType: req.GetContentType(),
		SizeBytes: req.GetSizeBytes(), IdempotencyKey: req.GetIdempotencyKey(),
	})
	if err != nil {
		return nil, statusOf(err)
	}
	out := &filesrvv1.PrepareUploadResponse{File: fileInfo(up.File), UploadUrl: up.URL, Headers: up.Headers}
	if !up.ExpiresAt.IsZero() {
		out.ExpiresAt = timestamppb.New(up.ExpiresAt)
	}
	return out, nil
}

func (s *FileService) AbortUpload(ctx context.Context, req *filesrvv1.AbortUploadRequest) (*filesrvv1.AbortUploadResponse, error) {
	owner, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.svc.AbortUpload(ctx, owner, req.GetFileRef()); err != nil {
		return nil, statusOf(err)
	}
	return &filesrvv1.AbortUploadResponse{}, nil
}

func (s *FileService) CompleteUpload(ctx context.Context, req *filesrvv1.CompleteUploadRequest) (*filesrvv1.CompleteUploadResponse, error) {
	owner, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	i, err := s.svc.CompleteUpload(ctx, owner, req.GetFileRef(), req.GetConsumer(), req.GetConsumerRef())
	if err != nil {
		return nil, statusOf(err)
	}
	return &filesrvv1.CompleteUploadResponse{File: fileInfo(i)}, nil
}

func (s *FileService) GetFile(ctx context.Context, req *filesrvv1.GetFileRequest) (*filesrvv1.GetFileResponse, error) {
	owner, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	i, err := s.svc.Get(ctx, owner, req.GetFileRef())
	if err != nil {
		return nil, statusOf(err)
	}
	return &filesrvv1.GetFileResponse{File: fileInfo(i)}, nil
}

func downloadResponse(d *files.Download) *filesrvv1.IssueDownloadURLResponse {
	return &filesrvv1.IssueDownloadURLResponse{Url: d.URL, ExpiresAt: timestamppb.New(d.ExpiresAt), ContentType: d.ContentType, Filename: d.Filename}
}

func (s *FileService) IssueDownloadURL(ctx context.Context, req *filesrvv1.IssueDownloadURLRequest) (*filesrvv1.IssueDownloadURLResponse, error) {
	owner, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.svc.IssueDownload(ctx, owner, req.GetFileRef(), variant(req.GetVariant()))
	if err != nil {
		return nil, statusOf(err)
	}
	return downloadResponse(d), nil
}

func (s *FileService) IssueAuthorizedDownload(ctx context.Context, req *filesrvv1.IssueAuthorizedDownloadRequest) (*filesrvv1.IssueDownloadURLResponse, error) {
	d, err := s.svc.IssueDownload(ctx, "", req.GetFileRef(), variant(req.GetVariant()))
	if err != nil {
		return nil, statusOf(err)
	}
	return downloadResponse(d), nil
}

func claim(c *filesrvv1.ClaimRef) files.Claim {
	return files.Claim{FileRef: strings.TrimSpace(c.GetFileRef()), Consumer: c.GetConsumer(), ConsumerRef: c.GetConsumerRef()}
}

func (s *FileService) ReleaseClaim(ctx context.Context, req *filesrvv1.ReleaseClaimRequest) (*filesrvv1.ReleaseClaimResponse, error) {
	gone, err := s.svc.ReleaseClaim(ctx, claim(req.GetClaim()))
	if err != nil {
		return nil, statusOf(err)
	}
	return &filesrvv1.ReleaseClaimResponse{FileDeleted: gone}, nil
}

// maxBatch bounds one BatchReleaseClaims call; a timeline entry holds at most 20
// attachments, so this is generous.
const maxBatch = 200

func (s *FileService) BatchReleaseClaims(ctx context.Context, req *filesrvv1.BatchReleaseClaimsRequest) (*filesrvv1.BatchReleaseClaimsResponse, error) {
	if len(req.GetClaims()) > maxBatch {
		return nil, status.Error(codes.InvalidArgument, "too many claims")
	}
	claims := make([]files.Claim, 0, len(req.GetClaims()))
	for _, c := range req.GetClaims() {
		claims = append(claims, claim(c))
	}
	n, err := s.svc.BatchReleaseClaims(ctx, claims)
	if err != nil {
		return nil, statusOf(err)
	}
	return &filesrvv1.BatchReleaseClaimsResponse{FilesDeleted: int32(n)}, nil
}

func (s *FileService) ListClaims(ctx context.Context, req *filesrvv1.ListClaimsRequest) (*filesrvv1.ListClaimsResponse, error) {
	claims, next, err := s.svc.ListClaims(ctx, req.GetCursor())
	if err != nil {
		return nil, statusOf(err)
	}
	out := &filesrvv1.ListClaimsResponse{NextCursor: next}
	for _, c := range claims {
		out.Claims = append(out.Claims, &filesrvv1.ClaimRef{FileRef: c.FileRef, Consumer: c.Consumer, ConsumerRef: c.ConsumerRef})
	}
	return out, nil
}
