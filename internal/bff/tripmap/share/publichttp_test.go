package share

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	tripmapv1 "github.com/kongken/mono/pkg/proto/tripmap/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type fakeSharePublic struct {
	tripmapv1.SharePublicServiceClient
	resolve func(*tripmapv1.ResolveSharePhotoRequest) (*tripmapv1.ResolveSharePhotoResponse, error)
}

func (f fakeSharePublic) ResolveSharePhoto(_ context.Context, r *tripmapv1.ResolveSharePhotoRequest, _ ...grpc.CallOption) (*tripmapv1.ResolveSharePhotoResponse, error) {
	return f.resolve(r)
}

type fakeFiles struct {
	filesrvv1.FileServiceClient
	issued []*filesrvv1.IssueAuthorizedDownloadRequest
	err    error
}

func (f *fakeFiles) IssueAuthorizedDownload(_ context.Context, r *filesrvv1.IssueAuthorizedDownloadRequest, _ ...grpc.CallOption) (*filesrvv1.IssueDownloadURLResponse, error) {
	f.issued = append(f.issued, r)
	if f.err != nil {
		return nil, f.err
	}
	return &filesrvv1.IssueDownloadURLResponse{Url: "https://objects.example.com/bucket/key?sig=1", ExpiresAt: timestamppb.New(time.Now().Add(time.Minute))}, nil
}

func servePhoto(p *PublicHTTP, method string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	p.ServeAPIPath(rec, httptest.NewRequest(method, "/api/share/tok/photos/handle?size=thumb", nil), "tok/photos/handle")
	return rec
}

// A public photo is a redirect to a short-lived address: never cacheable, no referrer, and only for a photo
// Tripmap just revalidated.
func TestPhotoRedirectsToAShortLivedAddress(t *testing.T) {
	files := &fakeFiles{}
	p := &PublicHTTP{files: files, client: fakeSharePublic{resolve: func(r *tripmapv1.ResolveSharePhotoRequest) (*tripmapv1.ResolveSharePhotoResponse, error) {
		if r.Token != "tok" || r.Handle != "handle" || r.Size != "thumb" {
			t.Errorf("request lost a field: %v", r)
		}
		return &tripmapv1.ResolveSharePhotoResponse{FileRef: "fil_1", Size: "thumb"}, nil
	}}}
	rec := servePhoto(p, http.MethodGet)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://objects.example.com/bucket/key?sig=1" {
		t.Fatalf("response %d %v", rec.Code, rec.Header())
	}
	for h, want := range map[string]string{"Cache-Control": "no-store", "Referrer-Policy": "no-referrer", "X-Robots-Tag": "noindex, nofollow"} {
		if rec.Header().Get(h) != want {
			t.Errorf("%s = %q", h, rec.Header().Get(h))
		}
	}
	if len(files.issued) != 1 || files.issued[0].FileRef != "fil_1" || files.issued[0].Variant != filesrvv1.FileVariant_FILE_VARIANT_THUMBNAIL {
		t.Fatalf("issued %v", files.issued)
	}
	// size=full asks for the original.
	p.client = fakeSharePublic{resolve: func(*tripmapv1.ResolveSharePhotoRequest) (*tripmapv1.ResolveSharePhotoResponse, error) {
		return &tripmapv1.ResolveSharePhotoResponse{FileRef: "fil_1", Size: "full"}, nil
	}}
	servePhoto(p, http.MethodHead)
	if files.issued[1].Variant != filesrvv1.FileVariant_FILE_VARIANT_ORIGINAL {
		t.Fatalf("full variant: %v", files.issued[1])
	}
}

func TestPhotoThatTripmapRefusesNeverReachesFilesrv(t *testing.T) {
	files := &fakeFiles{}
	p := &PublicHTTP{files: files, client: fakeSharePublic{resolve: func(*tripmapv1.ResolveSharePhotoRequest) (*tripmapv1.ResolveSharePhotoResponse, error) {
		return &tripmapv1.ResolveSharePhotoResponse{Http: &tripmapv1.SharePublicHTTPBody{Status: 404, Body: []byte("Not Found\n"), Headers: map[string]string{"Cache-Control": "no-store"}}}, nil
	}}}
	rec := servePhoto(p, http.MethodGet)
	if rec.Code != http.StatusNotFound || rec.Body.String() != "Not Found\n" || rec.Header().Get("Location") != "" || len(files.issued) != 0 {
		t.Fatalf("response %d %q %v, signed %v", rec.Code, rec.Body.String(), rec.Header(), files.issued)
	}
	// Rate limits and outages map to the same public answers as the other share routes.
	p.client = fakeSharePublic{resolve: func(*tripmapv1.ResolveSharePhotoRequest) (*tripmapv1.ResolveSharePhotoResponse, error) {
		return nil, status.Error(codes.ResourceExhausted, "slow down")
	}}
	if rec = servePhoto(p, http.MethodGet); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate limited: %d", rec.Code)
	}
	p.client = fakeSharePublic{resolve: func(*tripmapv1.ResolveSharePhotoRequest) (*tripmapv1.ResolveSharePhotoResponse, error) {
		return &tripmapv1.ResolveSharePhotoResponse{FileRef: "fil_1", Size: "thumb"}, nil
	}}
	files.err = status.Error(codes.NotFound, "gone")
	if rec = servePhoto(p, http.MethodGet); rec.Code != http.StatusNotFound || rec.Header().Get("Location") != "" {
		t.Fatalf("file already gone: %d %v", rec.Code, rec.Header())
	}
	files.err = status.Error(codes.Unavailable, "down")
	if rec = servePhoto(p, http.MethodGet); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("filesrv down: %d", rec.Code)
	}
	if rec = servePhoto(&PublicHTTP{client: p.client}, http.MethodGet); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("without filesrv: %d", rec.Code)
	}
}
