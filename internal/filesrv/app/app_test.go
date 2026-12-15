package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/filesrv/app"
	"github.com/kongken/mono/internal/filesrv/artifacts"
	"github.com/kongken/mono/internal/filesrv/config"
	"github.com/kongken/mono/internal/filesrv/files"
	"github.com/kongken/mono/internal/filesrv/testutil"
	"github.com/kongken/mono/internal/platform/blobstore"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/platform/servicetoken"
	"github.com/kongken/mono/internal/platform/testkit"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type stack struct {
	h      *app.Handlers
	blobs  *blobstore.Memory
	keys   testkit.Keys
	conn   *grpc.ClientConn
	file   filesrvv1.FileServiceClient
	system filesrvv1.SystemServiceClient
	clean  filesrvv1.AccountCleanupServiceClient
	arts   filesrvv1.SystemArtifactServiceClient
}

type fakeStore struct {
	*blobstore.Memory
	down bool
}

func (f *fakeStore) Check(context.Context) error {
	if f.down {
		return context.DeadlineExceeded
	}
	return nil
}

func start(t *testing.T) *stack {
	t.Helper()
	db := testutil.DB(t)
	keys := testkit.NewKeys(t)
	cfg := &config.AppConfig{
		GRPC: grpcx.ServerConfig{Transport: grpcx.TransportH2C, Listen: "127.0.0.1:0"},
		InternalAuth: servicetoken.VerifyConfig{Issuer: "tripmap-bff", Audience: "filesrv",
			TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}},
	}
	mem := blobstore.NewMemory()
	store := &fakeStore{Memory: mem}
	svcCfg, err := cfg.ServiceConfig()
	if err != nil {
		t.Fatal(err)
	}
	svcCfg2 := cfg.SystemArtifacts.Service()
	h := app.New(cfg)
	h.SetResources(&app.Resources{DB: db, Blobs: store, Files: files.New(db, store, svcCfg), Artifacts: artifacts.New(db, store, svcCfg2),
		Health: health.New(health.Probe{Name: "postgres", Check: func(ctx context.Context) error { _, err := db.File.Query().Exist(ctx); return err }}, health.Probe{Name: "s3", Check: store.Check})})
	if err = h.StartGRPC(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Shutdown() })
	signer := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: keys.Private}
	conn, err := grpc.NewClient("passthrough:///"+h.GRPCAddr(), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(signer, "filesrv")),
		grpc.WithStreamInterceptor(rpcauth.StreamClientInterceptor(signer, "filesrv")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return &stack{arts: filesrvv1.NewSystemArtifactServiceClient(conn), h: h, blobs: mem, keys: keys, conn: conn,
		file: filesrvv1.NewFileServiceClient(conn), system: filesrvv1.NewSystemServiceClient(conn), clean: filesrvv1.NewAccountCleanupServiceClient(conn)}
}

func as(user string) context.Context {
	return rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: user})
}

func code(err error) codes.Code { return status.Code(err) }

func TestEveryCallNeedsAValidBFFCredential(t *testing.T) {
	s := start(t)
	// A client without a signing interceptor is refused for every method, anonymous ones included.
	bare, err := grpc.NewClient("passthrough:///"+s.h.GRPCAddr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer bare.Close()
	if _, err = filesrvv1.NewSystemServiceClient(bare).GetStatus(context.Background(), &filesrvv1.GetStatusRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("unsigned status call got %v", err)
	}
	// A credential for another audience is useless here.
	other := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: s.keys.Private}
	wrongAud, err := grpc.NewClient("passthrough:///"+s.h.GRPCAddr(), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(other, "tripmap")))
	if err != nil {
		t.Fatal(err)
	}
	defer wrongAud.Close()
	if _, err = filesrvv1.NewFileServiceClient(wrongAud).GetFile(as("u1"), &filesrvv1.GetFileRequest{FileRef: "fil_00000000000000000000000000"}); code(err) != codes.Unauthenticated {
		t.Fatalf("a token for another service got %v", err)
	}
}

func TestMethodsThatActForAUserRefuseAnonymousCalls(t *testing.T) {
	s := start(t)
	ctx := context.Background()
	if _, err := s.file.PrepareUpload(ctx, &filesrvv1.PrepareUploadRequest{Namespace: "tripmap", Filename: "a.png", ContentType: "image/png", SizeBytes: 5, IdempotencyKey: "anonymous-key"}); code(err) != codes.Unauthenticated {
		t.Fatalf("anonymous PrepareUpload got %v", err)
	}
	if _, err := s.file.IssueDownloadURL(ctx, &filesrvv1.IssueDownloadURLRequest{FileRef: "fil_00000000000000000000000000"}); code(err) != codes.Unauthenticated {
		t.Fatalf("anonymous IssueDownloadURL got %v", err)
	}
	if _, err := s.clean.DeleteAccountData(ctx, &filesrvv1.DeleteAccountDataRequest{UserId: "u1"}); code(err) != codes.Unauthenticated {
		t.Fatalf("anonymous cleanup got %v", err)
	}
	// The BFF-only methods work without a user: authorized download and compensation.
	if _, err := s.file.ReleaseClaim(ctx, &filesrvv1.ReleaseClaimRequest{Claim: &filesrvv1.ClaimRef{FileRef: "fil_00000000000000000000000000", Consumer: "tripmap", ConsumerRef: "med_x"}}); err != nil {
		t.Fatalf("anonymous release must succeed for unknown files: %v", err)
	}
	if _, err := s.file.IssueAuthorizedDownload(ctx, &filesrvv1.IssueAuthorizedDownloadRequest{FileRef: "fil_00000000000000000000000000"}); code(err) != codes.NotFound {
		t.Fatalf("authorized download of an unknown file got %v", err)
	}
	if _, err := s.system.GetStatus(ctx, &filesrvv1.GetStatusRequest{}); err != nil {
		t.Fatal(err)
	}
}

func TestUploadLifecycleOverGRPC(t *testing.T) {
	s := start(t)
	data := []byte("%PDF-1.4\nbody\n%%EOF")
	up, err := s.file.PrepareUpload(as("u1"), &filesrvv1.PrepareUploadRequest{Namespace: "timeline", Filename: "ticket.pdf", ContentType: "application/pdf", SizeBytes: int64(len(data)), IdempotencyKey: "grpc-key-0001"})
	if err != nil {
		t.Fatal(err)
	}
	if up.GetFile().GetState() != "pending" || up.GetUploadUrl() == "" || up.GetHeaders()["Content-Type"] != "application/pdf" || up.GetExpiresAt() == nil {
		t.Fatalf("unexpected reservation %v", up)
	}
	if err = s.blobs.PutURL(up.GetUploadUrl(), data, "application/pdf"); err != nil {
		t.Fatal(err)
	}
	done, err := s.file.CompleteUpload(as("u1"), &filesrvv1.CompleteUploadRequest{FileRef: up.GetFile().GetFileRef(), Consumer: "timeline", ConsumerRef: "med_1"})
	if err != nil || done.GetFile().GetState() != "ready" {
		t.Fatalf("%v %v", done, err)
	}
	// Another user gets NOT_FOUND, never PERMISSION_DENIED: existence is not revealed.
	if _, err = s.file.GetFile(as("u2"), &filesrvv1.GetFileRequest{FileRef: up.GetFile().GetFileRef()}); code(err) != codes.NotFound {
		t.Fatalf("foreign GetFile got %v", err)
	}
	if _, err = s.file.IssueDownloadURL(as("u2"), &filesrvv1.IssueDownloadURLRequest{FileRef: up.GetFile().GetFileRef()}); code(err) != codes.NotFound {
		t.Fatalf("foreign download got %v", err)
	}
	dl, err := s.file.IssueDownloadURL(as("u1"), &filesrvv1.IssueDownloadURLRequest{FileRef: up.GetFile().GetFileRef()})
	if err != nil || dl.GetUrl() == "" || dl.GetContentType() != "application/pdf" || dl.GetFilename() != "ticket.pdf" {
		t.Fatalf("%v %v", dl, err)
	}
	// The BFF's authorized path signs for any user, without an owner check.
	if _, err = s.file.IssueAuthorizedDownload(context.Background(), &filesrvv1.IssueAuthorizedDownloadRequest{FileRef: up.GetFile().GetFileRef()}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.file.PrepareUpload(as("u1"), &filesrvv1.PrepareUploadRequest{Namespace: "timeline", Filename: "ticket.pdf", ContentType: "application/pdf", SizeBytes: 3, IdempotencyKey: "grpc-key-0001"}); code(err) != codes.AlreadyExists {
		t.Fatalf("a reused key must report a conflict, got %v", err)
	}
	if _, err = s.file.PrepareUpload(as("u1"), &filesrvv1.PrepareUploadRequest{Namespace: "timeline", Filename: "x.gif", ContentType: "image/gif", SizeBytes: 3, IdempotencyKey: "grpc-key-0002"}); code(err) != codes.InvalidArgument {
		t.Fatalf("a GIF got %v", err)
	}
	// Releasing the last claim through BatchReleaseClaims deletes the file.
	rel, err := s.file.BatchReleaseClaims(context.Background(), &filesrvv1.BatchReleaseClaimsRequest{Claims: []*filesrvv1.ClaimRef{{FileRef: up.GetFile().GetFileRef(), Consumer: "timeline", ConsumerRef: "med_1"}}})
	if err != nil || rel.GetFilesDeleted() != 1 {
		t.Fatalf("%v %v", rel, err)
	}
	if _, err = s.file.IssueAuthorizedDownload(context.Background(), &filesrvv1.IssueAuthorizedDownloadRequest{FileRef: up.GetFile().GetFileRef()}); code(err) != codes.NotFound {
		t.Fatalf("a deleted file must not download, got %v", err)
	}
}

func TestAccountCleanupIsBoundToTheCaller(t *testing.T) {
	s := start(t)
	if _, err := s.clean.DeleteAccountData(as("u1"), &filesrvv1.DeleteAccountDataRequest{UserId: "u2"}); code(err) != codes.PermissionDenied {
		t.Fatalf("cleaning another account got %v", err)
	}
	data := []byte("%PDF-1.4\nbody\n%%EOF")
	up, err := s.file.PrepareUpload(as("u1"), &filesrvv1.PrepareUploadRequest{Namespace: "tripmap", Filename: "a.pdf", ContentType: "application/pdf", SizeBytes: int64(len(data)), IdempotencyKey: "cleanup-key-01"})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.blobs.PutURL(up.GetUploadUrl(), data, "application/pdf")
	if _, err = s.file.CompleteUpload(as("u1"), &filesrvv1.CompleteUploadRequest{FileRef: up.GetFile().GetFileRef(), Consumer: "tripmap", ConsumerRef: "med_a"}); err != nil {
		t.Fatal(err)
	}
	res, err := s.clean.DeleteAccountData(as("u1"), &filesrvv1.DeleteAccountDataRequest{UserId: "u1"})
	if err != nil || res.GetFilesDeleted() != 1 {
		t.Fatalf("%v %v", res, err)
	}
	if err = s.h.Files().Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Only the not-yet-expired staging object lingers, and the queue removes it later.
	for _, key := range s.blobs.Keys() {
		if key[:len(files.FilesPrefix)] == files.FilesPrefix {
			t.Fatalf("canonical object %s survived account deletion", key)
		}
	}
}

func TestReadinessReportsPostgresAndS3(t *testing.T) {
	s := start(t)
	r := gin.New()
	s.h.Routes(r)
	probe := func(path string) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.Code
	}
	if probe("/ping") != http.StatusOK || probe("/readyz") != http.StatusOK {
		t.Fatal("a healthy service must be ready")
	}
	res, err := s.system.GetStatus(context.Background(), &filesrvv1.GetStatusRequest{})
	if err != nil || !res.GetReady() || len(res.GetDependencies()) != 2 {
		t.Fatalf("%v %v", res, err)
	}
}
