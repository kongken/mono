package flightrelease_test

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"testing"

	"github.com/kongken/mono/internal/bff/flightrelease"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

// fakeFiles is a filesrv with two versions whose behavior a test scripts.
type fakeFiles struct {
	filesrvv1.UnimplementedSystemArtifactServiceServer
	active      string
	activateErr error
	// downloadFailsAfter, when >= 0, makes Download fail after that many chunks.
	downloadFailsAfter int
	chunks             [][]byte
	activateCalls      int
	expected           string
}

func (f *fakeFiles) ListVersions(context.Context, *filesrvv1.ListVersionsRequest) (*filesrvv1.ListVersionsResponse, error) {
	return &filesrvv1.ListVersionsResponse{ActiveVersionId: f.active, PreviousVersionId: "sav_prev"}, nil
}

func (f *fakeFiles) Download(_ *filesrvv1.DownloadRequest, s grpc.ServerStreamingServer[filesrvv1.DownloadResponse]) error {
	v := &filesrvv1.ArtifactVersion{VersionId: "sav_new", Sequence: 2, Sha256: "aa", SizeBytes: 6}
	if err := s.Send(&filesrvv1.DownloadResponse{Payload: &filesrvv1.DownloadResponse_Version{Version: v}}); err != nil {
		return err
	}
	for i, c := range f.chunks {
		if f.downloadFailsAfter >= 0 && i == f.downloadFailsAfter {
			return status.Error(codes.DataLoss, "storage returned other bytes")
		}
		if err := s.Send(&filesrvv1.DownloadResponse{Payload: &filesrvv1.DownloadResponse_Chunk{Chunk: c}}); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeFiles) Activate(_ context.Context, req *filesrvv1.ActivateRequest) (*filesrvv1.ActivateResponse, error) {
	f.activateCalls++
	f.expected = req.GetExpectedActiveVersionId()
	if f.activateErr != nil {
		return nil, f.activateErr
	}
	return &filesrvv1.ActivateResponse{Version: &filesrvv1.ArtifactVersion{VersionId: req.GetVersionId(), Active: true}, PreviousVersionId: f.active, Changed: true}, nil
}

// fakeFlight records what it was sent and completes a stream only when the client closes it.
type fakeFlight struct {
	flightv1.UnimplementedCatalogSnapshotServiceServer
	mu        sync.Mutex
	completed int
	canceled  int
	received  int
}

func (f *fakeFlight) LoadCatalogSnapshot(s grpc.ClientStreamingServer[flightv1.LoadCatalogSnapshotRequest, flightv1.LoadCatalogSnapshotResponse]) error {
	for {
		msg, err := s.Recv()
		if errors.Is(err, io.EOF) {
			f.mu.Lock()
			f.completed++
			f.mu.Unlock()
			return s.SendAndClose(&flightv1.LoadCatalogSnapshotResponse{Changed: true, Active: &flightv1.SnapshotState{VersionId: "sav_new"}})
		}
		if err != nil {
			f.mu.Lock()
			f.canceled++
			f.mu.Unlock()
			return err
		}
		f.mu.Lock()
		f.received += len(msg.GetChunk())
		f.mu.Unlock()
	}
}

type fixture struct {
	files  *fakeFiles
	flight *fakeFlight
	orch   *flightrelease.Orchestrator
	audit  *recorder
}

type recorder struct {
	mu   sync.Mutex
	rows []flightrelease.Record
}

func (r *recorder) Record(_ context.Context, rec flightrelease.Record) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows = append(r.rows, rec)
}

func start(t *testing.T) *fixture {
	t.Helper()
	files := &fakeFiles{active: "sav_old", downloadFailsAfter: -1, chunks: [][]byte{[]byte("abc"), []byte("def")}}
	flight := &fakeFlight{}
	srv := grpc.NewServer()
	filesrvv1.RegisterSystemArtifactServiceServer(srv, files)
	flightv1.RegisterCatalogSnapshotServiceServer(srv, flight)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///"+lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	rec := &recorder{}
	return &fixture{files: files, flight: flight, audit: rec,
		orch: flightrelease.New(filesrvv1.NewSystemArtifactServiceClient(conn), flightv1.NewCatalogSnapshotServiceClient(conn), rec)}
}

var actor = flightrelease.Actor{PublisherID: "release-bot", ClientIP: "192.0.2.7", RequestID: "req-1"}

func TestActivateRelaysThenMovesThePointerWithTheExpectedGuard(t *testing.T) {
	f := start(t)
	res, err := f.orch.Activate(context.Background(), actor, "sav_new")
	if err != nil || !res.Changed || !res.FlightChanged || res.PreviousVersionID != "sav_old" {
		t.Fatalf("activate: %+v %v", res, err)
	}
	if f.flight.received != 6 || f.flight.completed != 1 || f.files.expected != "sav_old" {
		t.Fatalf("relayed %d bytes, completed %d, guard %q", f.flight.received, f.flight.completed, f.files.expected)
	}
	if len(f.audit.rows) != 1 || f.audit.rows[0].Result != flightrelease.ResultOK || f.audit.rows[0].Previous != "sav_old" || f.audit.rows[0].SHA256 != "aa" || f.audit.rows[0].ClientIP != "192.0.2.7" {
		t.Fatalf("audit: %+v", f.audit.rows)
	}
}

func TestAStorageFailureMidwayNeverLooksCompleteToFlight(t *testing.T) {
	f := start(t)
	f.files.downloadFailsAfter = 1
	if _, err := f.orch.Activate(context.Background(), actor, "sav_new"); status.Code(err) != codes.DataLoss {
		t.Fatalf("got %v", err)
	}
	if f.flight.completed != 0 || f.files.activateCalls != 0 {
		t.Fatalf("flight completed %d streams, filesrv activated %d times", f.flight.completed, f.files.activateCalls)
	}
	if len(f.audit.rows) != 1 || f.audit.rows[0].Result != flightrelease.ResultFailed || f.audit.rows[0].ErrorClass != "DataLoss" {
		t.Fatalf("audit: %+v", f.audit.rows)
	}
}

func TestAPointerFailureAfterFlightLoadedIsReportedAsPartial(t *testing.T) {
	f := start(t)
	f.files.activateErr = status.Error(codes.Aborted, "the active version changed")
	_, err := f.orch.Activate(context.Background(), actor, "sav_new")
	var partial *flightrelease.PartialError
	if !errors.As(err, &partial) || status.Code(partial.Err) != codes.Aborted {
		t.Fatalf("got %v", err)
	}
	if len(f.audit.rows) != 1 || f.audit.rows[0].Result != flightrelease.ResultPartial || f.audit.rows[0].ErrorClass != "Aborted" {
		t.Fatalf("audit: %+v", f.audit.rows)
	}
}

func TestOneOperationRunsAtATime(t *testing.T) {
	f := start(t)
	f.orch.HoldForTest(func() {
		if _, err := f.orch.Sync(context.Background(), actor); !errors.Is(err, flightrelease.ErrBusy) {
			t.Fatalf("got %v", err)
		}
	})
}
