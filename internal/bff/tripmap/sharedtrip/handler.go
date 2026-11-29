package sharedtrip

import (
	"context"

	"connectrpc.com/connect"
	bfffilesrv "github.com/kongken/mono/internal/bff/filesrv"
	"github.com/kongken/mono/internal/bff/upstream"
	bfftripmapv1 "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	tripmapv1 "github.com/kongken/mono/pkg/proto/tripmap/v1"
)

type Handler struct {
	client tripmapv1.CollaborationServiceClient
	files  filesrvv1.FileServiceClient
}

// New wires the handler. files signs the short-lived read addresses; without it a media read answers UNAVAILABLE.
func New(client tripmapv1.CollaborationServiceClient, files *bfffilesrv.Client) *Handler {
	h := &Handler{client: client}
	if files != nil {
		h.files = files.Files()
	}
	return h
}

func (h *Handler) tripmap(ctx context.Context, req connect.AnyRequest) context.Context {
	return upstream.WithTripmapHeaders(ctx, req.Header())
}

func (h *Handler) InviteToSharedTrip(ctx context.Context, req *connect.Request[bfftripmapv1.InviteToSharedTripRequest]) (*connect.Response[bfftripmapv1.InviteToSharedTripResponse], error) {
	in := req.Msg
	out, err := h.client.InviteToSharedTrip(h.tripmap(ctx, req), &tripmapv1.InviteToSharedTripRequest{
		RegionCode: in.GetRegionCode(), TripId: in.GetTripId(), FriendUserId: in.GetFriendUserId(), Role: in.GetRole(),
	})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	return connect.NewResponse(&bfftripmapv1.InviteToSharedTripResponse{SharedTrip: mapSharedTrip(out.GetSharedTrip())}), nil
}

func (h *Handler) RespondSharedTripInvite(ctx context.Context, req *connect.Request[bfftripmapv1.RespondSharedTripInviteRequest]) (*connect.Response[bfftripmapv1.RespondSharedTripInviteResponse], error) {
	out, err := h.client.RespondSharedTripInvite(h.tripmap(ctx, req), &tripmapv1.RespondSharedTripInviteRequest{
		SharedTripId: req.Msg.GetSharedTripId(), Accept: req.Msg.GetAccept(),
	})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	return connect.NewResponse(&bfftripmapv1.RespondSharedTripInviteResponse{
		SharedTrip: mapSharedTrip(out.GetSharedTrip()), FootprintRevision: out.GetFootprintRevision(),
	}), nil
}

func (h *Handler) UpdateSharedTrip(ctx context.Context, req *connect.Request[bfftripmapv1.UpdateSharedTripRequest]) (*connect.Response[bfftripmapv1.UpdateSharedTripResponse], error) {
	in := req.Msg
	out, err := h.client.UpdateSharedTrip(h.tripmap(ctx, req), &tripmapv1.UpdateSharedTripRequest{
		SharedTripId: in.GetSharedTripId(), Date: in.GetDate(), Note: in.GetNote(), MutationId: in.GetMutationId(),
	})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	return connect.NewResponse(&bfftripmapv1.UpdateSharedTripResponse{
		SharedTrip: mapSharedTrip(out.GetSharedTrip()), FootprintRevision: out.GetFootprintRevision(),
	}), nil
}

func (h *Handler) SetSharedTripMemberRole(ctx context.Context, req *connect.Request[bfftripmapv1.SetSharedTripMemberRoleRequest]) (*connect.Response[bfftripmapv1.SetSharedTripMemberRoleResponse], error) {
	in := req.Msg
	out, err := h.client.SetSharedTripMemberRole(h.tripmap(ctx, req), &tripmapv1.SetSharedTripMemberRoleRequest{
		SharedTripId: in.GetSharedTripId(), MemberUserId: in.GetMemberUserId(), Role: in.GetRole(),
	})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	return connect.NewResponse(&bfftripmapv1.SetSharedTripMemberRoleResponse{SharedTrip: mapSharedTrip(out.GetSharedTrip())}), nil
}

func (h *Handler) RemoveSharedTripMember(ctx context.Context, req *connect.Request[bfftripmapv1.RemoveSharedTripMemberRequest]) (*connect.Response[bfftripmapv1.RemoveSharedTripMemberResponse], error) {
	in := req.Msg
	out, err := h.client.RemoveSharedTripMember(h.tripmap(ctx, req), &tripmapv1.RemoveSharedTripMemberRequest{
		SharedTripId: in.GetSharedTripId(), MemberUserId: in.GetMemberUserId(),
	})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	return connect.NewResponse(&bfftripmapv1.RemoveSharedTripMemberResponse{SharedTrip: mapSharedTrip(out.GetSharedTrip())}), nil
}

func (h *Handler) LeaveSharedTrip(ctx context.Context, req *connect.Request[bfftripmapv1.LeaveSharedTripRequest]) (*connect.Response[bfftripmapv1.LeaveSharedTripResponse], error) {
	out, err := h.client.LeaveSharedTrip(h.tripmap(ctx, req), &tripmapv1.LeaveSharedTripRequest{SharedTripId: req.Msg.GetSharedTripId()})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	return connect.NewResponse(&bfftripmapv1.LeaveSharedTripResponse{FootprintRevision: out.GetFootprintRevision()}), nil
}

func (h *Handler) DeleteSharedTrip(ctx context.Context, req *connect.Request[bfftripmapv1.DeleteSharedTripRequest]) (*connect.Response[bfftripmapv1.DeleteSharedTripResponse], error) {
	if _, err := h.client.DeleteSharedTrip(h.tripmap(ctx, req), &tripmapv1.DeleteSharedTripRequest{SharedTripId: req.Msg.GetSharedTripId()}); err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	return connect.NewResponse(&bfftripmapv1.DeleteSharedTripResponse{}), nil
}

func (h *Handler) ListSharedTripMedia(ctx context.Context, req *connect.Request[bfftripmapv1.ListSharedTripMediaRequest]) (*connect.Response[bfftripmapv1.ListSharedTripMediaResponse], error) {
	out, err := h.client.ListSharedTripMedia(h.tripmap(ctx, req), &tripmapv1.ListSharedTripMediaRequest{SharedTripId: req.Msg.GetSharedTripId()})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	return connect.NewResponse(&bfftripmapv1.ListSharedTripMediaResponse{Media: mapSharedTripMediaList(out.GetMedia())}), nil
}

// ReadSharedTripMedia lets Tripmap decide (an active member of the shared trip, a ready file attached to it) and
// then signs a short-lived address at filesrv. The file belongs to the uploader, not to the caller, so the address is
// issued through the authorized path: the business check above is what justifies it.
func (h *Handler) ReadSharedTripMedia(ctx context.Context, req *connect.Request[bfftripmapv1.ReadSharedTripMediaRequest]) (*connect.Response[bfftripmapv1.ReadSharedTripMediaResponse], error) {
	if h.files == nil {
		return nil, bfffilesrv.ErrUnavailable
	}
	in := req.Msg
	ok, err := h.client.AuthorizeSharedTripMediaRead(h.tripmap(ctx, req), &tripmapv1.AuthorizeSharedTripMediaReadRequest{
		SharedTripId: in.GetSharedTripId(), MediaId: in.GetMediaId(), Thumbnail: in.GetThumbnail(),
	})
	if err != nil {
		return nil, upstream.ToConnect("tripmap", err)
	}
	variant := filesrvv1.FileVariant_FILE_VARIANT_ORIGINAL
	if in.GetThumbnail() {
		variant = filesrvv1.FileVariant_FILE_VARIANT_THUMBNAIL
	}
	d, err := h.files.IssueAuthorizedDownload(ctx, &filesrvv1.IssueAuthorizedDownloadRequest{FileRef: ok.GetFileRef(), Variant: variant})
	if err != nil {
		return nil, upstream.ToConnect("filesrv", err)
	}
	contentType, filename := ok.GetContentType(), ok.GetFilename()
	if contentType == "" {
		contentType = d.GetContentType()
	}
	if filename == "" {
		filename = d.GetFilename()
	}
	res := connect.NewResponse(&bfftripmapv1.ReadSharedTripMediaResponse{ContentType: contentType, Filename: filename, Url: d.GetUrl(), ExpiresAt: d.GetExpiresAt()})
	// The address is a bearer capability: neither the response nor a proxy may keep it.
	res.Header().Set("Cache-Control", "no-store")
	return res, nil
}
