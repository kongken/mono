package application

import (
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/kongken/mono/internal/flight/catalog"
	"github.com/kongken/mono/internal/flight/snapshot"
	"github.com/kongken/mono/internal/platform/rpcauth"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// CatalogSnapshotService implements flight.v1.CatalogSnapshotService. Every method is for the
// controlled release identity only (role from proto, subject re-checked here). When the service
// runs with a static catalog (catalog.mode static) it refuses to replace it.
type CatalogSnapshotService struct {
	flightv1.UnimplementedCatalogSnapshotServiceServer
	mgr     *snapshot.Manager
	enabled bool
}

func NewCatalogSnapshotService(mgr *snapshot.Manager, enabled bool) *CatalogSnapshotService {
	return &CatalogSnapshotService{mgr: mgr, enabled: enabled}
}

func (s *CatalogSnapshotService) authorize(ctx context.Context) error {
	if _, ok := rpcauth.ReleaseActor(ctx); !ok {
		return status.Error(codes.PermissionDenied, "release identity required")
	}
	return nil
}

func (s *CatalogSnapshotService) LoadCatalogSnapshot(stream flightv1.CatalogSnapshotService_LoadCatalogSnapshotServer) error {
	if err := s.authorize(stream.Context()); err != nil {
		return err
	}
	if !s.enabled {
		return status.Error(codes.FailedPrecondition, "snapshot updates are disabled: catalog.mode is static")
	}
	first, err := stream.Recv()
	header := first.GetHeader()
	if err != nil || header == nil {
		return status.Error(codes.InvalidArgument, "the first message must be the header")
	}
	if header.GetSizeBytes() <= 0 || header.GetSizeBytes() > s.mgr.MaxBytes() {
		err := status.Errorf(codes.InvalidArgument, "size_bytes must be between 1 and %d", s.mgr.MaxBytes())
		_ = s.mgr.Fail(err)
		return err
	}
	var buf bytes.Buffer
	buf.Grow(int(header.GetSizeBytes()))
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return s.refuse(codes.Canceled, "snapshot transfer interrupted")
		}
		chunk, ok := msg.GetPayload().(*flightv1.LoadCatalogSnapshotRequest_Chunk)
		if !ok {
			return s.refuse(codes.InvalidArgument, "only one header, first, then chunks")
		}
		if int64(buf.Len()+len(chunk.Chunk)) > header.GetSizeBytes() {
			return s.refuse(codes.InvalidArgument, "more bytes than size_bytes declared")
		}
		buf.Write(chunk.Chunk)
	}
	active, previous, changed, err := s.mgr.Apply(snapshot.Header{
		VersionID: header.GetVersionId(), Sequence: header.GetSequence(), SizeBytes: header.GetSizeBytes(), SHA256: header.GetSha256(),
	}, buf.Bytes())
	if err != nil {
		return snapshotError(err)
	}
	out := &flightv1.LoadCatalogSnapshotResponse{Active: stateMessage(&active), Changed: changed}
	if previous != nil {
		out.Previous = stateMessage(previous)
	}
	return stream.SendAndClose(out)
}

// refuse reports a transfer problem to the caller and in the refresh status.
func (s *CatalogSnapshotService) refuse(code codes.Code, msg string) error {
	err := status.Error(code, msg)
	_ = s.mgr.Fail(err)
	return err
}

func (s *CatalogSnapshotService) GetCatalogSnapshotStatus(ctx context.Context, _ *flightv1.GetCatalogSnapshotStatusRequest) (*flightv1.GetCatalogSnapshotStatusResponse, error) {
	if err := s.authorize(ctx); err != nil {
		return nil, err
	}
	r := s.mgr.LastRefresh()
	out := &flightv1.GetCatalogSnapshotStatusResponse{LastRefreshStatus: r.Status, LastRefreshError: r.Error}
	if !r.At.IsZero() {
		out.LastRefreshAt = timestamppb.New(r.At)
	}
	if st := s.mgr.State(); st != nil && s.mgr.Index() != nil {
		out.Loaded, out.Active = true, stateMessage(st)
	}
	return out, nil
}

func snapshotError(err error) error {
	var load *catalog.LoadError
	switch {
	case errors.As(err, &load):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, snapshot.ErrInvalid):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, snapshot.ErrPersist):
		return status.Error(codes.Unavailable, "snapshot could not be written to local storage; the previous catalog is still in service")
	}
	// Parse also reports JSON syntax problems as plain errors: all of them are about the bytes sent.
	return status.Error(codes.InvalidArgument, err.Error())
}

func stateMessage(s *snapshot.State) *flightv1.SnapshotState {
	return &flightv1.SnapshotState{
		VersionId: s.VersionID, Sequence: s.Sequence, Sha256: s.SHA256, SizeBytes: s.SizeBytes,
		AirportCount: int32(s.AirportCount), LoadedAt: timestamppb.New(s.LoadedAt), Origin: s.Origin,
	}
}
