package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/kongken/mono/internal/platform/rpcauth"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	"google.golang.org/grpc/codes"
)

const typeCatalog = "flight_airport_catalog"

func releaser() context.Context {
	return rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: "release:platform-release", Roles: []string{rpcauth.ReleaseRole}})
}

func catalogBytes(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../artifacts/testdata/airport_catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// publish streams data in chunks the way the BFF does.
func (s *stack) publish(ctx context.Context, data []byte, declaredSize int64, declaredSHA string) (*filesrvv1.PublishResponse, error) {
	stream, err := s.arts.Publish(ctx)
	if err != nil {
		return nil, err
	}
	if err = stream.Send(&filesrvv1.PublishRequest{Payload: &filesrvv1.PublishRequest_Header{Header: &filesrvv1.PublishHeader{ArtifactType: typeCatalog, SizeBytes: declaredSize, Sha256: declaredSHA}}}); err != nil {
		return stream.CloseAndRecv()
	}
	for rest := data; len(rest) > 0; {
		n := min(len(rest), 64<<10)
		if err = stream.Send(&filesrvv1.PublishRequest{Payload: &filesrvv1.PublishRequest_Chunk{Chunk: rest[:n]}}); err != nil {
			break // the server ended the stream early; its status is read below
		}
		rest = rest[n:]
	}
	return stream.CloseAndRecv()
}

func (s *stack) download(ctx context.Context, version string) (*filesrvv1.ArtifactVersion, []byte, int, error) {
	stream, err := s.arts.Download(ctx, &filesrvv1.DownloadRequest{ArtifactType: typeCatalog, VersionId: version})
	if err != nil {
		return nil, nil, 0, err
	}
	var (
		v      *filesrvv1.ArtifactVersion
		buf    bytes.Buffer
		chunks int
	)
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return v, buf.Bytes(), chunks, nil
		}
		if err != nil {
			return nil, nil, 0, err
		}
		if msg.GetVersion() != nil {
			v = msg.GetVersion()
			continue
		}
		chunks++
		buf.Write(msg.GetChunk())
	}
}

func TestSystemArtifactsAreForTheReleaseIdentityOnly(t *testing.T) {
	s := start(t)
	data := catalogBytes(t)
	// Not a release call: a signed-in user, even one that carries the role name.
	imposters := map[string]context.Context{
		"anonymous":                    context.Background(),
		"signed-in user":               as("u1"),
		"user with the role name":      rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: "u1", Roles: []string{rpcauth.ReleaseRole}}),
		"another role":                 rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: "release:platform-release", Roles: []string{"metro-admin"}}),
		"release subject without role": rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: "release:platform-release"}),
	}
	want := map[string]codes.Code{"anonymous": codes.Unauthenticated, "signed-in user": codes.PermissionDenied, "user with the role name": codes.PermissionDenied,
		"another role": codes.PermissionDenied, "release subject without role": codes.PermissionDenied}
	for name, ctx := range imposters {
		t.Run(name, func(t *testing.T) {
			if _, err := s.publish(ctx, data, int64(len(data)), digest(data)); code(err) != want[name] {
				t.Fatalf("Publish: %v", err)
			}
			if _, err := s.arts.Activate(ctx, &filesrvv1.ActivateRequest{ArtifactType: typeCatalog, VersionId: "sav_00000000000000000000000000"}); code(err) != want[name] {
				t.Fatalf("Activate: %v", err)
			}
			if _, err := s.arts.Rollback(ctx, &filesrvv1.RollbackRequest{ArtifactType: typeCatalog}); code(err) != want[name] {
				t.Fatalf("Rollback: %v", err)
			}
			if _, err := s.arts.ListVersions(ctx, &filesrvv1.ListVersionsRequest{ArtifactType: typeCatalog}); code(err) != want[name] {
				t.Fatalf("ListVersions: %v", err)
			}
			if _, _, _, err := s.download(ctx, ""); code(err) != want[name] {
				t.Fatalf("Download: %v", err)
			}
		})
	}
	// A subject that merely contains the prefix is not a publisher.
	if _, err := s.publish(rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: "x-release:platform-release", Roles: []string{rpcauth.ReleaseRole}}), data, int64(len(data)), digest(data)); code(err) != codes.PermissionDenied {
		t.Fatalf("prefix lookalike: %v", err)
	}
	// Nothing leaked into the store.
	if keys := s.blobs.Keys(); len(keys) != 0 {
		t.Fatalf("refused calls stored %v", keys)
	}
}

func TestSystemArtifactLifecycleOverGRPC(t *testing.T) {
	s := start(t)
	ctx := releaser()
	data := catalogBytes(t)

	pub, err := s.publish(ctx, data, int64(len(data)), digest(data))
	if err != nil || !pub.GetCreated() || pub.GetVersion().GetSequence() != 1 || pub.GetVersion().GetSha256() != digest(data) {
		t.Fatalf("publish: %+v %v", pub, err)
	}
	if pub.GetVersion().GetFlightCatalog().GetAirportCount() != 6 || pub.GetVersion().GetFlightCatalog().GetLicense() != "Public Domain" || pub.GetVersion().GetFlightCatalog().SourceVersion == nil {
		t.Fatalf("metadata: %+v", pub.GetVersion().GetFlightCatalog())
	}
	again, err := s.publish(ctx, data, int64(len(data)), digest(data))
	if err != nil || again.GetCreated() || again.GetVersion().GetVersionId() != pub.GetVersion().GetVersionId() {
		t.Fatalf("a repeat publish: %+v %v", again, err)
	}

	// Download needs a retained version; with no active version an empty id has nothing to answer.
	if _, _, _, err = s.download(ctx, ""); code(err) != codes.NotFound {
		t.Fatalf("download without an active version: %v", err)
	}
	act, err := s.arts.Activate(ctx, &filesrvv1.ActivateRequest{ArtifactType: typeCatalog, VersionId: pub.GetVersion().GetVersionId()})
	if err != nil || !act.GetChanged() || !act.GetVersion().GetActive() {
		t.Fatalf("activate: %+v %v", act, err)
	}
	v, got, _, err := s.download(ctx, "")
	if err != nil || !bytes.Equal(got, data) || v.GetVersionId() != pub.GetVersion().GetVersionId() || v.GetSha256() != digest(data) {
		t.Fatalf("download: %v %v", v, err)
	}
	list, err := s.arts.ListVersions(ctx, &filesrvv1.ListVersionsRequest{ArtifactType: typeCatalog})
	if err != nil || list.GetActiveVersionId() != pub.GetVersion().GetVersionId() || len(list.GetVersions()) != 1 || !list.GetVersions()[0].GetActive() {
		t.Fatalf("list: %+v %v", list, err)
	}
	if _, err = s.arts.Rollback(ctx, &filesrvv1.RollbackRequest{ArtifactType: typeCatalog}); code(err) != codes.FailedPrecondition {
		t.Fatalf("rollback with no previous version: %v", err)
	}
	stale := "sav_ffffffffffffffffffffffffff"
	if _, err = s.arts.Activate(ctx, &filesrvv1.ActivateRequest{ArtifactType: typeCatalog, VersionId: pub.GetVersion().GetVersionId(), ExpectedActiveVersionId: &stale}); code(err) != codes.FailedPrecondition {
		t.Fatalf("stale guard: %v", err)
	}
	if _, err = s.arts.ListVersions(ctx, &filesrvv1.ListVersionsRequest{ArtifactType: "user_photo"}); code(err) != codes.InvalidArgument {
		t.Fatalf("unknown type: %v", err)
	}
}

func TestPublishOverGRPCRefusesWhatDoesNotMatchItsHeader(t *testing.T) {
	s := start(t)
	ctx := releaser()
	data := catalogBytes(t)
	flipped := bytes.Clone(data)
	flipped[10] ^= 0x01

	for name, run := range map[string]func() error{
		"wrong hash": func() error { _, err := s.publish(ctx, data, int64(len(data)), digest([]byte("x"))); return err },
		"flipped byte": func() error {
			_, err := s.publish(ctx, flipped, int64(len(data)), digest(data))
			return err
		},
		"more bytes than declared": func() error {
			_, err := s.publish(ctx, data, int64(len(data))-10, digest(data))
			return err
		},
		"fewer bytes than declared": func() error {
			_, err := s.publish(ctx, data[:len(data)-10], int64(len(data)), digest(data))
			return err
		},
		"not a catalog": func() error {
			junk := []byte(`{"hello":"world"}`)
			_, err := s.publish(ctx, junk, int64(len(junk)), digest(junk))
			return err
		},
		"no declared size": func() error { _, err := s.publish(ctx, data, 0, digest(data)); return err },
		"over the bound": func() error {
			_, err := s.publish(ctx, data, 64<<20, digest(data))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := run(); code(err) != codes.InvalidArgument {
				t.Fatalf("got %v", err)
			}
		})
	}
	// A stream that never sends the header first is refused too.
	stream, err := s.arts.Publish(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Send(&filesrvv1.PublishRequest{Payload: &filesrvv1.PublishRequest_Chunk{Chunk: data}})
	if _, err = stream.CloseAndRecv(); code(err) != codes.InvalidArgument {
		t.Fatalf("no header: %v", err)
	}
	if keys := s.blobs.Keys(); len(keys) != 0 {
		t.Fatalf("a refused publication wrote %v", keys)
	}
}

func TestDownloadStreamsLargeArtifactsInChunksAndStopsOnCorruption(t *testing.T) {
	s := start(t)
	ctx := releaser()
	big := bytes.Replace(catalogBytes(t), []byte(`"license_note": "Declared on the OurAirports data page: all data is released to the Public Domain."`),
		[]byte(`"license_note": "`+strings.Repeat("n", 700<<10)+`"`), 1)
	pub, err := s.publish(ctx, big, int64(len(big)), digest(big))
	if err != nil {
		t.Fatalf("publish a large artifact: %v", err)
	}
	if _, err = s.arts.Activate(ctx, &filesrvv1.ActivateRequest{ArtifactType: typeCatalog, VersionId: pub.GetVersion().GetVersionId()}); err != nil {
		t.Fatal(err)
	}
	_, got, chunks, err := s.download(ctx, pub.GetVersion().GetVersionId())
	if err != nil || !bytes.Equal(got, big) || chunks < 3 {
		t.Fatalf("download: equal=%v chunks=%d err=%v", bytes.Equal(got, big), chunks, err)
	}
	// Storage that returns other bytes than were published is DATA_LOSS, and nothing is relayed.
	key := s.blobs.Keys()[0]
	bad := bytes.Clone(big)
	bad[len(bad)-5] ^= 0x01
	_ = s.blobs.Put(ctx, key, bytes.NewReader(bad), int64(len(bad)), "application/json")
	if _, _, _, err = s.download(ctx, ""); code(err) != codes.DataLoss {
		t.Fatalf("download of corrupted storage: %v", err)
	}
}
