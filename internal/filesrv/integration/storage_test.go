// filesrv against real PostgreSQL and a real object store.
//
// Every other filesrv test uses the in-memory store, so the one thing they cannot see is the signature:
// the browser uploads to a presigned URL whose signature covers the Content-Type, which is why
// PrepareUpload hands the headers back and the page replays them verbatim, and a signed GET has to
// actually serve the stored bytes. These scenarios drive the real signer, a real HTTP PUT/GET and a real
// bucket, so a dropped header, a wrong expiry or a key prefix that signing and storing disagree on fails
// here instead of in the browser.
//
// Needs FILESRV_TEST_POSTGRES_DSN (or TRIPMAP_TEST_POSTGRES_DSN) and FILESRV_TEST_S3_*. CI's Backend job
// sets all of them and fails when a scenario is skipped; without them the scenarios skip, like the
// migration tests. Every run keeps its objects under a prefix of its own.
package integration

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"github.com/kongken/mono/internal/filesrv/ent"
	"github.com/kongken/mono/internal/filesrv/ent/file"
	"github.com/kongken/mono/internal/filesrv/files"
	"github.com/kongken/mono/internal/filesrv/testutil"
	"github.com/kongken/mono/internal/platform/blobstore"
)

type s3Fixture struct {
	ctx   context.Context
	svc   *files.Service
	db    *ent.Client
	blobs *blobstore.S3
}

func newS3Fixture(t *testing.T) *s3Fixture {
	t.Helper()
	endpoint := os.Getenv("FILESRV_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("set FILESRV_TEST_S3_ENDPOINT (and the other FILESRV_TEST_S3_* variables) for live object-store checks")
	}
	db := testutil.DB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	t.Cleanup(cancel)
	bucket := os.Getenv("FILESRV_TEST_S3_BUCKET")
	if bucket == "" {
		bucket = "files"
	}
	client := awss3.NewFromConfig(aws.Config{
		Region:      "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider(os.Getenv("FILESRV_TEST_S3_ACCESS_KEY"), os.Getenv("FILESRV_TEST_S3_SECRET_KEY"), ""),
	}, func(o *awss3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
	})
	blobs := blobstore.NewS3(client, bucket, "it-"+uuid.NewString())
	if err := blobs.Check(ctx); err != nil {
		t.Fatalf("object store at %s is configured but unusable (create the %q bucket first): %v", endpoint, bucket, err)
	}
	svc := files.New(db, blobs, files.Config{Policies: files.DefaultPolicies(), MaxConcurrent: 2})
	return &s3Fixture{ctx: ctx, svc: svc, db: db, blobs: blobs}
}

func aPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 16, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// put sends the browser's request with the headers the signature covers, with contentType replacing the
// signed Content-Type when it is set, and returns the status.
func put(t *testing.T, up *files.Upload, data []byte, contentType string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPut, up.URL, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range up.Headers {
		req.Header.Set(name, value)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("presigned PUT: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(body))
}

func get(t *testing.T, url string) (int, []byte) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("presigned GET: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, body
}

func (f *s3Fixture) prepare(t *testing.T, owner string) *files.Upload {
	t.Helper()
	data := aPNG(t)
	up, err := f.svc.PrepareUpload(f.ctx, files.UploadRequest{
		Owner: owner, Namespace: "tripmap", Filename: "photo.png", ContentType: "image/png",
		SizeBytes: int64(len(data)), IdempotencyKey: "upload-" + uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	return up
}

// The whole life of a photo against the real bucket: the signed PUT accepts the bytes the page sends, a PUT
// that sets its own Content-Type is refused (the signature covers it), Complete sees the object, the
// re-encoded photo and its thumbnail are fetched through signed GETs, and releasing the last claim and
// draining the queue leaves nothing behind in the bucket.
func TestFilesrvPresignedRoundTripThroughTheBucket(t *testing.T) {
	f := newS3Fixture(t)
	owner := "it-owner"

	up := f.prepare(t, owner)
	if up.Headers["Content-Type"] != "image/png" {
		t.Fatalf("PrepareUpload must return the signed Content-Type, got %v", up.Headers)
	}
	for _, name := range []string{"Host", "Content-Length"} {
		if _, ok := up.Headers[name]; ok {
			t.Fatalf("%s must not be handed to the browser: %v", name, up.Headers)
		}
	}
	if status, body := put(t, up, aPNG(t), "image/jpeg"); status < 300 {
		t.Fatalf("a PUT that sets its own Content-Type was accepted (%d): %s", status, body)
	}
	if _, err := f.svc.CompleteUpload(f.ctx, owner, up.File.Ref, "tripmap", "med_1"); err == nil {
		t.Fatal("Complete accepted a file the bucket never received")
	}
	if status, body := put(t, up, aPNG(t), ""); status >= 300 {
		t.Fatalf("the signed PUT was refused (%d): %s", status, body)
	}
	info, err := f.svc.CompleteUpload(f.ctx, owner, up.File.Ref, "tripmap", "med_1")
	if err != nil || info.State != "ready" || info.ContentType != "image/jpeg" || info.Width != 16 || !info.HasThumbnail {
		t.Fatalf("complete: %+v %v", info, err)
	}

	for _, variant := range []files.Variant{files.VariantOriginal, files.VariantThumbnail} {
		d, err := f.svc.IssueDownload(f.ctx, owner, info.Ref, variant)
		if err != nil {
			t.Fatalf("download address (%d): %v", variant, err)
		}
		if remaining := time.Until(d.ExpiresAt); remaining <= 0 || remaining > 10*time.Minute {
			t.Fatalf("expiry %s is outside the short-lived window", remaining)
		}
		req, err := http.NewRequestWithContext(f.ctx, http.MethodGet, d.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		origin := os.Getenv("FILESRV_TEST_S3_CORS_ORIGIN")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || !bytes.HasPrefix(body, []byte{0xff, 0xd8}) {
			t.Fatalf("signed GET (%d): %d, %d bytes: %v", variant, resp.StatusCode, len(body), err)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Fatalf("signed GET (%d): Cache-Control = %q", variant, got)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); origin != "" && got != origin {
			t.Fatalf("signed GET (%d): Access-Control-Allow-Origin = %q, want %q", variant, got, origin)
		}
	}
	if _, err = f.svc.IssueDownload(f.ctx, "someone-else", info.Ref, files.VariantOriginal); err == nil {
		t.Fatal("another account was given an address")
	}

	row := f.db.File.Query().Where(file.FileRef(info.Ref)).OnlyX(f.ctx)
	original, err := f.svc.IssueDownload(f.ctx, owner, info.Ref, files.VariantOriginal)
	if err != nil {
		t.Fatal(err)
	}
	if gone, err := f.svc.ReleaseClaim(f.ctx, files.Claim{FileRef: info.Ref, Consumer: "tripmap", ConsumerRef: "med_1"}); err != nil || !gone {
		t.Fatalf("release: %v %v", gone, err)
	}
	if err = f.svc.Drain(f.ctx); err != nil {
		t.Fatalf("drain: %v", err)
	}
	for _, key := range []string{row.ObjectKey, row.ThumbnailKey} {
		if _, err = f.blobs.Get(f.ctx, key); err == nil {
			t.Fatalf("object %s survived its last claim", key)
		}
	}
	if status, _ := get(t, original.URL); status != http.StatusNotFound {
		t.Fatalf("the old signed address still serves the deleted object: %d", status)
	}
	staging, err := f.db.FileCleanupObject.Query().Only(f.ctx)
	if err != nil || staging.ObjectKey != row.UploadKey || !staging.DeleteAfter.After(up.ExpiresAt) {
		t.Fatalf("expected only the delayed staging cleanup, got %+v: %v", staging, err)
	}
	f.svc.SetClock(func() time.Time { return staging.DeleteAfter })
	if err := f.svc.Drain(f.ctx); err != nil {
		t.Fatalf("drain expired staging: %v", err)
	}
	if _, err := f.blobs.Get(f.ctx, row.UploadKey); err == nil {
		t.Fatal("staging object survived its expiry")
	}
	if n := f.db.FileCleanupObject.Query().CountX(f.ctx); n != 0 {
		t.Fatalf("%d queue rows left after the drain", n)
	}
}

// Deleting an account removes the files and queues their objects in one transaction; draining the queue
// then removes every object of that owner from the bucket, an upload that never completed included, and
// leaves another owner's file alone.
func TestFilesrvAccountDeletionRemovesTheOwnersObjects(t *testing.T) {
	f := newS3Fixture(t)
	mine, theirs := "it-del-a", "it-del-b"

	done := f.prepare(t, mine)
	put(t, done, aPNG(t), "")
	if _, err := f.svc.CompleteUpload(f.ctx, mine, done.File.Ref, "tripmap", "med_a"); err != nil {
		t.Fatal(err)
	}
	pending := f.prepare(t, mine)
	put(t, pending, aPNG(t), "")
	other := f.prepare(t, theirs)
	put(t, other, aPNG(t), "")
	if _, err := f.svc.CompleteUpload(f.ctx, theirs, other.File.Ref, "tripmap", "med_b"); err != nil {
		t.Fatal(err)
	}
	keysOf := func(ref string) []string {
		row := f.db.File.Query().Where(file.FileRef(ref)).OnlyX(f.ctx)
		return []string{row.UploadKey, row.ObjectKey, row.ThumbnailKey}
	}
	mineKeys, pendingKeys, theirKeys := keysOf(done.File.Ref), keysOf(pending.File.Ref), keysOf(other.File.Ref)

	if n, err := f.svc.DeleteAccountData(f.ctx, mine); err != nil || n != 2 {
		t.Fatalf("delete account data: %d %v", n, err)
	}
	if err := f.svc.Drain(f.ctx); err != nil {
		t.Fatalf("drain: %v", err)
	}
	exists := func(key string) bool {
		r, err := f.blobs.Get(f.ctx, key)
		if err != nil {
			return false
		}
		_ = r.Close()
		return true
	}
	for _, key := range append(append([]string{}, mineKeys[1:]...), pendingKeys[0]) {
		if exists(key) {
			t.Errorf("object %s of the deleted owner is still in the bucket", key)
		}
	}
	for _, key := range theirKeys[1:] {
		if !exists(key) {
			t.Errorf("object %s of another owner was deleted", key)
		}
	}
	if n := f.db.File.Query().CountX(f.ctx); n != 1 {
		t.Errorf("%d files left, want only the other owner's", n)
	}
}
