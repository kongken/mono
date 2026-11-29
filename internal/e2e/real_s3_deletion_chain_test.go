package e2e_test

import (
	"context"
	"os"
	"testing"

	"connectrpc.com/connect"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	filesrvfiles "github.com/kongken/mono/internal/filesrv/files"
	"github.com/kongken/mono/internal/platform/blobstore"
	bfftripmapv1 "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
	bffv1 "github.com/kongken/mono/pkg/proto/bff/v1"
)

// requireRealS3Env switches the S3 scenarios from "use the real object store when one is
// configured" to "must use it": with E2E_REQUIRE_REAL_S3=1 a missing or incomplete FILESRV_TEST_S3_*
// configuration fails the test instead of skipping it or falling back to the in-memory store. CI's
// Backend job sets it, so its S3 evidence never rests on another test's PASS line; a local run
// leaves it unset and keeps the in-memory default.
const requireRealS3Env = "E2E_REQUIRE_REAL_S3"

func realS3Required() bool { return os.Getenv(requireRealS3Env) == "1" }

var s3TestVariables = []string{"FILESRV_TEST_S3_ENDPOINT", "FILESRV_TEST_S3_ACCESS_KEY", "FILESRV_TEST_S3_SECRET_KEY", "FILESRV_TEST_S3_BUCKET"}

// realS3Configured reports whether the real object store is configured. In the required mode it
// fails the test when any of the variables is missing.
func realS3Configured(t *testing.T) bool {
	t.Helper()
	if realS3Required() {
		for _, name := range s3TestVariables {
			if os.Getenv(name) == "" {
				t.Fatalf("%s=1 requires a real S3 object store, but %s is not set", requireRealS3Env, name)
			}
		}
	}
	return os.Getenv("FILESRV_TEST_S3_ENDPOINT") != ""
}

// realS3 returns an object store on the S3 server of FILESRV_TEST_S3_* (the Compose or CI
// service). Without one it skips, or fails in the required mode. Its keys live under a prefix of
// its own, so no other test or run shares an object with it.
func realS3(t *testing.T) *blobstore.S3 {
	t.Helper()
	if !realS3Configured(t) {
		t.Skip("set FILESRV_TEST_S3_ENDPOINT (and the other FILESRV_TEST_S3_* variables) for a real object store")
	}
	client := s3.NewFromConfig(aws.Config{
		Region:      "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider(os.Getenv("FILESRV_TEST_S3_ACCESS_KEY"), os.Getenv("FILESRV_TEST_S3_SECRET_KEY"), ""),
	}, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(os.Getenv("FILESRV_TEST_S3_ENDPOINT"))
		o.UsePathStyle = true
	})
	prefix := "e2e-" + uuid.NewString()
	store := blobstore.NewS3(client, os.Getenv("FILESRV_TEST_S3_BUCKET"), prefix)
	if err := store.Check(context.Background()); err != nil {
		t.Fatalf("configured S3 endpoint is not ready: %v", err)
	}
	t.Logf("object store: real S3 (bucket %s, key prefix %s)", os.Getenv("FILESRV_TEST_S3_BUCKET"), prefix)
	return store
}

// objectStoreForChain is the real S3 when it is configured (or required) and an in-memory store
// otherwise, and says which in the log, so a run's evidence shows what it ran on.
func objectStoreForChain(t *testing.T) filesrvfiles.Store {
	t.Helper()
	if realS3Configured(t) {
		return realS3(t)
	}
	t.Log("object store: in-memory (no FILESRV_TEST_S3_ENDPOINT)")
	return blobstore.NewMemory()
}

// Spec §14 scenarios 19-21 against a real object store: an account with an uploaded photo (and
// its derived thumbnail) and a not yet completed upload is deleted through the whole chain, and
// every object of it is gone from S3 afterwards while another user's photo is untouched. The
// browser's PUT and the reads go through the real signed addresses.
func TestChainAccountDeletionRemovesPhotosFromRealS3(t *testing.T) {
	store := realS3(t)
	h := NewChainHarness(t, filesrvfiles.Store(store))
	ctx := context.Background()

	var made []Upload
	// Every object this test made goes away with it, whatever the outcome.
	t.Cleanup(func() {
		for _, up := range made {
			for _, k := range up.All {
				_ = store.Delete(context.Background(), k)
			}
		}
	})
	upload := func(b *Browser, complete bool) Upload {
		t.Helper()
		up := h.UploadPhoto(b, "330100", "", complete)
		made = append(made, up)
		return up
	}

	a, other := h.FreshBrowser(), h.FreshBrowser()
	aID, err := a.Register(ctx, "s3_owner", "", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = other.Register(ctx, "s3_other", "", "Other"); err != nil {
		t.Fatal(err)
	}
	for _, b := range []*Browser{a, other} {
		seedCity(t, b, "330100", "杭州市")
	}
	mine := upload(a, true)
	pending := upload(a, false)
	theirs := upload(other, true)

	// The signed read address of a stored photo works against the real store.
	read, err := a.ReadMedia(ctx, mine.MediaID, true)
	if err != nil || read.GetUrl() == "" {
		t.Fatalf("read: %+v %v", read, err)
	}
	if data, status := h.FetchSigned(read.GetUrl()); status != 200 || len(data) == 0 {
		t.Fatalf("signed GET against S3: %d, %d bytes", status, len(data))
	}
	for _, keys := range [][]string{mine.Live, pending.Live, theirs.Live} {
		if !h.AllPresent(keys) {
			t.Fatalf("objects %v are missing before the deletion", keys)
		}
	}

	if err = a.Reauthenticate(ctx, E2EPassword); err != nil {
		t.Fatal(err)
	}
	if err = a.DeleteAccount(ctx, &bffv1.DeleteAccountRequest{Confirmation: "DELETE", MutationId: "s3-delete-1"}, aID); err != nil {
		t.Fatalf("delete account: %v", err)
	}
	// The objects go with filesrv's cleanup queue, which its maintenance runs in the service.
	if err = h.Filesrv.Files().Drain(ctx); err != nil {
		t.Fatalf("drain: %v", err)
	}
	for _, up := range []Upload{mine, pending} {
		if h.AnyPresent(up.Live) {
			t.Errorf("objects %v of the deleted account are still in S3", up.Live)
		}
	}
	if !h.AllPresent(theirs.Live) {
		t.Errorf("objects %v of another account were deleted", theirs.Live)
	}
	if n := h.TripmapDB.MediaObject.Query().CountX(ctx); n != 1 {
		t.Errorf("%d media rows left, want only the other user's", n)
	}
	if n := h.FilesDB.File.Query().CountX(ctx); n != 1 {
		t.Errorf("%d files left in filesrv, want only the other user's", n)
	}
}

func newSyncCity(b *Browser, csrf, code, name, mutation string) *connect.Request[bfftripmapv1.SyncChangesRequest] {
	req := connect.NewRequest(&bfftripmapv1.SyncChangesRequest{
		MutationId: mutation, BaseRevision: 0,
		Mutations: []*bfftripmapv1.FootprintMutation{{
			Operation: &bfftripmapv1.FootprintMutation_UpsertCity{
				UpsertCity: &bfftripmapv1.Visit{Code: code, Name: name, Province: "330000", Color: "#4b937d"},
			},
		}},
	})
	b.writeHeaders(req, csrf, b.Origin)
	return req
}
