package e2e_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/filesrv/ent/file"
	"github.com/kongken/mono/internal/platform/blobstore"
	bfftripmapv1 "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
)

// PutSigned performs the browser's PUT to a signed upload address: an in-memory address goes to the
// harness's object store, a real one is an HTTP request to it.
func (h *ChainHarness) PutSigned(url string, headers map[string]string, data []byte) {
	h.T.Helper()
	if key, ok := strings.CutPrefix(url, "mem://put/"); ok {
		if err := h.FileBlobs.Put(context.Background(), key, bytes.NewReader(data), int64(len(data)), headers["Content-Type"]); err != nil {
			h.T.Fatalf("put %s: %v", key, err)
		}
		return
	}
	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(data))
	if err != nil {
		h.T.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.T.Fatalf("put %s: %v", url, err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		body, _ := io.ReadAll(res.Body)
		h.T.Fatalf("put %s: %d %s", url, res.StatusCode, body)
	}
}

// FetchSigned performs the browser's GET against a signed download address.
func (h *ChainHarness) FetchSigned(url string) (data []byte, status int) {
	h.T.Helper()
	if key, ok := strings.CutPrefix(url, "mem://get/"); ok {
		r, err := h.FileBlobs.Get(context.Background(), key)
		if errors.Is(err, blobstore.ErrNotFound) {
			return nil, http.StatusNotFound
		}
		if err != nil {
			h.T.Fatal(err)
		}
		defer r.Close()
		data, err = io.ReadAll(r)
		if err != nil {
			h.T.Fatal(err)
		}
		return data, http.StatusOK
	}
	res, err := http.Get(url)
	if err != nil {
		h.T.Fatalf("get %s: %v", url, err)
	}
	defer res.Body.Close()
	data, _ = io.ReadAll(res.Body)
	return data, res.StatusCode
}

// HasObject reports whether the object store holds key.
func (h *ChainHarness) HasObject(key string) bool {
	h.T.Helper()
	r, err := h.FileBlobs.Get(context.Background(), key)
	if err == nil {
		_ = r.Close()
		return true
	}
	if !errors.Is(err, blobstore.ErrNotFound) {
		h.T.Fatalf("get %s: %v", key, err)
	}
	return false
}

// Upload is a photo made through the whole chain: Tripmap's row and filesrv's file with its objects.
type Upload struct {
	MediaID string
	FileRef string
	// All are every object key filesrv assigned the file (staging, photo, thumbnail), for cleanup. A
	// completed upload's staging object is left to the bucket's lifecycle rule, not to the file's life.
	All []string
	// Live are the keys that hold the file's bytes right now and go with it: the staging key of an upload
	// that was not completed, the photo and its thumbnail of a completed one.
	Live []string
}

// UploadPhoto prepares, uploads and (with complete) completes a photo of region, optionally on a trip.
// The browser needs a visited city for the region before it can attach a photo.
func (h *ChainHarness) UploadPhoto(b *Browser, region, tripID string, complete bool) Upload {
	h.T.Helper()
	ctx := context.Background()
	data := photoPNG(h.T)
	prep, err := b.PrepareUpload(ctx, &bfftripmapv1.PrepareUploadRequest{
		RegionCode: region, TripId: tripID, Filename: "photo.png", ContentType: "image/png",
		SizeBytes: int64(len(data)), UploadId: uuid.NewString(),
	})
	if err != nil {
		h.T.Fatalf("prepare: %v", err)
	}
	id := prep.GetMedia().GetId()
	h.PutSigned(prep.GetUploadUrl(), prep.GetHeaders(), data)
	if complete {
		if _, err = b.CompleteUpload(ctx, id); err != nil {
			h.T.Fatalf("complete: %v", err)
		}
	}
	ref := h.TripmapDB.MediaObject.GetX(ctx, id).FileRef
	row := h.FilesDB.File.Query().Where(file.FileRef(ref)).OnlyX(ctx)
	up := Upload{MediaID: id, FileRef: ref, All: []string{row.UploadKey, row.ObjectKey, row.ThumbnailKey}}
	if complete {
		up.Live = []string{row.ObjectKey, row.ThumbnailKey}
	} else {
		up.Live = []string{row.UploadKey}
	}
	return up
}

// AllPresent and AnyPresent look at keys in the object store.
func (h *ChainHarness) AllPresent(keys []string) bool {
	h.T.Helper()
	for _, k := range keys {
		if !h.HasObject(k) {
			return false
		}
	}
	return true
}

func (h *ChainHarness) AnyPresent(keys []string) bool {
	h.T.Helper()
	for _, k := range keys {
		if h.HasObject(k) {
			return true
		}
	}
	return false
}
