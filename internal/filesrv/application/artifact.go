package application

import (
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/kongken/mono/internal/filesrv/artifacts"
	"github.com/kongken/mono/internal/platform/rpcauth"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// downloadChunk is the size of one Download message.
const downloadChunk = 256 << 10

// SystemArtifactService implements filesrv.v1.SystemArtifactService. Every method is for the controlled
// release identity only: the BFF signs it with the platform-release role and a "release:<publisher>"
// subject; the interceptor enforces the role from proto and each method checks the subject again.
type SystemArtifactService struct {
	filesrvv1.UnimplementedSystemArtifactServiceServer
	svc *artifacts.Service
}

func NewSystemArtifactService(svc *artifacts.Service) *SystemArtifactService {
	return &SystemArtifactService{svc: svc}
}

func actor(ctx context.Context) (string, error) {
	a, ok := rpcauth.ReleaseActor(ctx)
	if !ok {
		return "", status.Error(codes.PermissionDenied, "release identity required")
	}
	return a, nil
}

func (s *SystemArtifactService) Publish(stream filesrvv1.SystemArtifactService_PublishServer) error {
	who, err := actor(stream.Context())
	if err != nil {
		return err
	}
	first, err := stream.Recv()
	if err != nil {
		return status.Error(codes.InvalidArgument, "the first message must be the header")
	}
	header := first.GetHeader()
	if header == nil {
		return status.Error(codes.InvalidArgument, "the first message must be the header")
	}
	limit := s.svc.MaxBytes()
	if header.GetSizeBytes() <= 0 || header.GetSizeBytes() > limit {
		return status.Errorf(codes.InvalidArgument, "size_bytes must be between 1 and %d", limit)
	}
	var buf bytes.Buffer
	buf.Grow(int(header.GetSizeBytes()))
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return status.Error(codes.Canceled, "upload interrupted")
		}
		chunk, ok := msg.GetPayload().(*filesrvv1.PublishRequest_Chunk)
		if !ok {
			return status.Error(codes.InvalidArgument, "only one header, first, then chunks")
		}
		// Never buffer more than was declared: an oversized upload is refused as soon as it overruns.
		if int64(buf.Len()+len(chunk.Chunk)) > header.GetSizeBytes() {
			return status.Error(codes.InvalidArgument, "more bytes than size_bytes declared")
		}
		buf.Write(chunk.Chunk)
	}
	v, created, err := s.svc.Publish(stream.Context(), who, header.GetArtifactType(), header.GetSizeBytes(), header.GetSha256(), buf.Bytes())
	if err != nil {
		return artifactError(err)
	}
	return stream.SendAndClose(&filesrvv1.PublishResponse{Version: versionMessage(v), Created: created})
}

func (s *SystemArtifactService) Activate(ctx context.Context, req *filesrvv1.ActivateRequest) (*filesrvv1.ActivateResponse, error) {
	who, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	v, prev, changed, err := s.svc.Activate(ctx, who, req.GetArtifactType(), req.GetVersionId(), req.ExpectedActiveVersionId)
	if err != nil {
		return nil, artifactError(err)
	}
	return &filesrvv1.ActivateResponse{Version: versionMessage(v), PreviousVersionId: prev, Changed: changed}, nil
}

func (s *SystemArtifactService) Rollback(ctx context.Context, req *filesrvv1.RollbackRequest) (*filesrvv1.RollbackResponse, error) {
	who, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	v, prev, changed, err := s.svc.Rollback(ctx, who, req.GetArtifactType(), req.GetTargetVersionId(), req.ExpectedActiveVersionId)
	if err != nil {
		return nil, artifactError(err)
	}
	return &filesrvv1.RollbackResponse{Version: versionMessage(v), PreviousVersionId: prev, Changed: changed}, nil
}

func (s *SystemArtifactService) ListVersions(ctx context.Context, req *filesrvv1.ListVersionsRequest) (*filesrvv1.ListVersionsResponse, error) {
	if _, err := actor(ctx); err != nil {
		return nil, err
	}
	versions, ptr, err := s.svc.List(ctx, req.GetArtifactType(), int(req.GetLimit()))
	if err != nil {
		return nil, artifactError(err)
	}
	out := &filesrvv1.ListVersionsResponse{ActiveVersionId: ptr.ActiveVersionID, PreviousVersionId: ptr.PreviousVersionID}
	for _, v := range versions {
		out.Versions = append(out.Versions, versionMessage(v))
	}
	return out, nil
}

func (s *SystemArtifactService) Download(req *filesrvv1.DownloadRequest, stream filesrvv1.SystemArtifactService_DownloadServer) error {
	if _, err := actor(stream.Context()); err != nil {
		return err
	}
	v, data, err := s.svc.Read(stream.Context(), req.GetArtifactType(), req.GetVersionId())
	if err != nil {
		return artifactError(err)
	}
	if err := stream.Send(&filesrvv1.DownloadResponse{Payload: &filesrvv1.DownloadResponse_Version{Version: versionMessage(v)}}); err != nil {
		return err
	}
	for len(data) > 0 {
		n := min(len(data), downloadChunk)
		if err := stream.Send(&filesrvv1.DownloadResponse{Payload: &filesrvv1.DownloadResponse_Chunk{Chunk: data[:n]}}); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

func artifactError(err error) error {
	var content *artifacts.InvalidContentError
	switch {
	case errors.As(err, &content):
		return status.Error(codes.InvalidArgument, content.Error())
	case errors.Is(err, artifacts.ErrChecksum):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, artifacts.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, artifacts.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, artifacts.ErrPrecondition):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, artifacts.ErrBusy):
		return status.Error(codes.Aborted, err.Error())
	case errors.Is(err, artifacts.ErrCorrupt):
		return status.Error(codes.DataLoss, err.Error())
	case errors.Is(err, artifacts.ErrUnavailable):
		return status.Error(codes.Unavailable, err.Error())
	}
	return status.Error(codes.Internal, "artifact operation failed")
}

func versionMessage(v *artifacts.Version) *filesrvv1.ArtifactVersion {
	out := &filesrvv1.ArtifactVersion{
		VersionId: v.VersionID, Sequence: v.Sequence, ArtifactType: v.ArtifactType, Sha256: v.SHA256, SizeBytes: v.SizeBytes,
		Active: v.Active, Publisher: v.Publisher, PublishedAt: timestamppb.New(v.PublishedAt), RetainUntil: timestamppb.New(v.RetainUntil),
	}
	if c := v.FlightCatalog; c != nil {
		out.FlightCatalog = &filesrvv1.FlightCatalogMetadata{
			CatalogSchemaVersion: int32(c.SchemaVersion), SourceName: c.SourceName, SourceUrl: c.SourceURL, SourceVersion: c.SourceVersion,
			SnapshotDate: c.SnapshotDate, RetrievedAt: c.RetrievedAt, License: c.License, LicenseNote: c.LicenseNote,
			InputSha256: c.InputSHA256, AirportCount: int32(c.AirportCount),
		}
	}
	return out
}
