package sharedtrip

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	bff "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	tripmapv1 "github.com/kongken/mono/pkg/proto/tripmap/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type fakeCollab struct {
	tripmapv1.CollaborationServiceClient
	deny bool
}

func (f fakeCollab) AuthorizeSharedTripMediaRead(_ context.Context, r *tripmapv1.AuthorizeSharedTripMediaReadRequest, _ ...grpc.CallOption) (*tripmapv1.AuthorizeSharedTripMediaReadResponse, error) {
	if f.deny {
		return nil, status.Error(codes.PermissionDenied, "not a member")
	}
	return &tripmapv1.AuthorizeSharedTripMediaReadResponse{FileRef: "fil_1", ContentType: "image/jpeg", Filename: "a.jpg"}, nil
}

type fakeFiles struct {
	filesrvv1.FileServiceClient
	authorized []*filesrvv1.IssueAuthorizedDownloadRequest
}

func (f *fakeFiles) IssueAuthorizedDownload(_ context.Context, r *filesrvv1.IssueAuthorizedDownloadRequest, _ ...grpc.CallOption) (*filesrvv1.IssueDownloadURLResponse, error) {
	f.authorized = append(f.authorized, r)
	return &filesrvv1.IssueDownloadURLResponse{Url: "https://objects.example.com/key?sig=1", ExpiresAt: timestamppb.New(time.Now().Add(time.Minute))}, nil
}

// The file belongs to the uploader, so the member reads it through the authorized path, and only after Tripmap
// confirmed the membership.
func TestSharedTripMediaIsSignedOnlyAfterTripmapAuthorizes(t *testing.T) {
	files := &fakeFiles{}
	h := &Handler{client: fakeCollab{}, files: files}
	out, err := h.ReadSharedTripMedia(context.Background(), connect.NewRequest(&bff.ReadSharedTripMediaRequest{SharedTripId: "st", MediaId: "m", Thumbnail: true}))
	if err != nil {
		t.Fatal(err)
	}
	if out.Msg.Url == "" || out.Msg.ExpiresAt == nil || out.Msg.ContentType != "image/jpeg" || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("response %+v", out.Msg)
	}
	if len(files.authorized) != 1 || files.authorized[0].FileRef != "fil_1" || files.authorized[0].Variant != filesrvv1.FileVariant_FILE_VARIANT_THUMBNAIL {
		t.Fatalf("filesrv call %v", files.authorized)
	}
	h = &Handler{client: fakeCollab{deny: true}, files: files}
	if _, err = h.ReadSharedTripMedia(context.Background(), connect.NewRequest(&bff.ReadSharedTripMediaRequest{SharedTripId: "st", MediaId: "m"})); connect.CodeOf(err) != connect.CodePermissionDenied || len(files.authorized) != 1 {
		t.Fatalf("a refused member got an address: %v", err)
	}
	h = &Handler{client: fakeCollab{}}
	if _, err = h.ReadSharedTripMedia(context.Background(), connect.NewRequest(&bff.ReadSharedTripMediaRequest{SharedTripId: "st", MediaId: "m"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("without filesrv: %v", err)
	}
}
