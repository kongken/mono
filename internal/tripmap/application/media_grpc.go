package application

import (
	"context"

	tripmapv1 "github.com/kongken/mono/pkg/proto/tripmap/v1"
)

type mediaGRPC struct {
	tripmapv1.UnimplementedMediaServiceServer
	*MediaService
}

// MediaGRPC adapts MediaService for the native gRPC server.
func MediaGRPC(s *MediaService) tripmapv1.MediaServiceServer {
	return mediaGRPC{MediaService: s}
}

func (m mediaGRPC) ReserveMedia(ctx context.Context, req *tripmapv1.ReserveMediaRequest) (*tripmapv1.ReserveMediaResponse, error) {
	return connectUnary(m.MediaService.ReserveMedia, nil, ctx, req)
}

func (m mediaGRPC) GetMediaForComplete(ctx context.Context, req *tripmapv1.GetMediaForCompleteRequest) (*tripmapv1.GetMediaForCompleteResponse, error) {
	return connectUnary(m.MediaService.GetMediaForComplete, nil, ctx, req)
}

func (m mediaGRPC) ConfirmMediaReady(ctx context.Context, req *tripmapv1.ConfirmMediaReadyRequest) (*tripmapv1.ConfirmMediaReadyResponse, error) {
	return connectUnary(m.MediaService.ConfirmMediaReady, nil, ctx, req)
}

func (m mediaGRPC) ListMedia(ctx context.Context, req *tripmapv1.ListMediaRequest) (*tripmapv1.ListMediaResponse, error) {
	return connectUnary(m.MediaService.ListMedia, nil, ctx, req)
}

func (m mediaGRPC) AuthorizeMediaRead(ctx context.Context, req *tripmapv1.AuthorizeMediaReadRequest) (*tripmapv1.AuthorizeMediaReadResponse, error) {
	return connectUnary(m.MediaService.AuthorizeMediaRead, nil, ctx, req)
}

func (m mediaGRPC) DeleteMedia(ctx context.Context, req *tripmapv1.DeleteMediaRequest) (*tripmapv1.DeleteMediaResponse, error) {
	return connectUnary(m.MediaService.DeleteMedia, nil, ctx, req)
}

func (m mediaGRPC) HasMediaClaim(ctx context.Context, req *tripmapv1.HasMediaClaimRequest) (*tripmapv1.HasMediaClaimResponse, error) {
	return connectUnary(m.MediaService.HasMediaClaim, nil, ctx, req)
}
