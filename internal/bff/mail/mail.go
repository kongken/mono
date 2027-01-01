// Package mail mounts OzMail's browser API on the BFF: the bff.mail.v1 Connect services. The
// browser and internal contracts have the same shape, so calls convert through the wire format
// (package protorelay). What the BFF adds is what only it knows: how long ago the password of the
// session was checked, and whether the account a mailbox is granted to exists.
package mail

import (
	"context"
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/kongken/mono/internal/bff/ingress"
	"github.com/kongken/mono/internal/bff/protorelay"
	"github.com/kongken/mono/internal/bff/session"
	"github.com/kongken/mono/internal/bff/upstream"
	"github.com/kongken/mono/internal/bff/usersrv"
	bffmailv1 "github.com/kongken/mono/pkg/proto/bff/mail/v1"
	"github.com/kongken/mono/pkg/proto/bff/mail/v1/bffmailv1connect"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// Service is the upstream name in the gateway route table and BFF configuration.
const Service = "mail"

// HeavyProcedures get the long request deadline: a page of conversations takes one lookup per line, a
// conversation may carry many messages, work on a domain takes several calls to Google, and a purchase
// asks Google and Stripe.
func HeavyProcedures() map[string]bool {
	return map[string]bool{
		bffmailv1connect.MessageServiceListThreadsProcedure: true,
		bffmailv1connect.MessageServiceGetThreadProcedure:   true,
		bffmailv1connect.DomainServiceVerifyDomainProcedure: true,
		bffmailv1connect.DomainServiceCreateGroupProcedure:  true,

		bffmailv1connect.MailAdminServiceCreateHostedDomainProcedure: true,
		bffmailv1connect.MailAdminServiceUpdateHostedDomainProcedure: true,

		bffmailv1connect.PurchaseServiceCreatePurchaseProcedure: true,
		bffmailv1connect.PurchaseServiceResumeCheckoutProcedure: true,
		bffmailv1connect.PurchaseServiceCancelPurchaseProcedure: true,
	}
}

// Accounts answers whether an OzID account exists and is active.
type Accounts interface {
	AuthState(ctx context.Context, userID string) (usersrv.AuthState, error)
}

// MountRPC registers the mail Connect services on mux. Callers mount it only when the session
// layer can authenticate the browser. Without payments nothing is for sale.
func MountRPC(mux *http.ServeMux, conn grpc.ClientConnInterface, accounts Accounts, payments Payments, opts []connect.HandlerOption) {
	mount := func(route string, handler http.Handler) { mux.Handle(route, ingress.ConnectOnly(handler)) }
	mount(bffmailv1connect.NewMailboxServiceHandler(&mailboxHandler{client: mailv1.NewMailboxServiceClient(conn), now: time.Now}, opts...))
	mount(bffmailv1connect.NewMessageServiceHandler(&messageHandler{client: mailv1.NewMessageServiceClient(conn)}, opts...))
	mount(bffmailv1connect.NewDomainServiceHandler(&domainHandler{client: mailv1.NewDomainServiceClient(conn)}, opts...))
	mount(bffmailv1connect.NewPurchaseServiceHandler(newPurchaseHandler(conn, payments), opts...))
	mount(bffmailv1connect.NewMailAdminServiceHandler(&adminHandler{client: mailv1.NewMailAdminServiceClient(conn), accounts: accounts, now: time.Now}, opts...))
}

type message[T any] interface {
	*T
	proto.Message
}

// relay forwards one call and converts both directions.
func relay[BRes, BReq, IReq, IRes any, PBRes message[BRes], PBReq message[BReq], PIReq message[IReq], PIRes message[IRes]](
	ctx context.Context, req *connect.Request[BReq], call func(context.Context, PIReq, ...grpc.CallOption) (PIRes, error),
) (*connect.Response[BRes], error) {
	in := PIReq(new(IReq))
	if err := protorelay.Convert(PBReq(req.Msg), in); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("malformed request"))
	}
	res, err := call(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	out := PBRes(new(BRes))
	if err = protorelay.Convert(res, out); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
	return connect.NewResponse((*BRes)(out)), nil
}

// failure is a refusal with the machine-readable reason clients act on.
func failure(code connect.Code, reason, text string) error {
	err := connect.NewError(code, errors.New(text))
	if d, derr := connect.NewErrorDetail(&bffmailv1.ErrorDetail{Reason: reason}); derr == nil {
		err.AddDetail(d)
	}
	return err
}

// reasonOf returns the reason of a mapped failure, or "".
func reasonOf(err error) string {
	var ce *connect.Error
	if errors.As(err, &ce) {
		for _, d := range ce.Details() {
			if v, derr := d.Value(); derr == nil {
				if e, ok := v.(*bffmailv1.ErrorDetail); ok {
					return e.GetReason()
				}
			}
		}
	}
	return ""
}

// mapError keeps the domain failures of the mail service with their reason; everything else goes
// through the shared mapping that hides internals.
func mapError(err error) error {
	st := status.Convert(err)
	out := upstream.ToConnect(Service, err)
	switch st.Code() {
	case codes.InvalidArgument, codes.AlreadyExists, codes.FailedPrecondition, codes.NotFound, codes.ResourceExhausted, codes.Unavailable:
	default:
		return out
	}
	var ce *connect.Error
	if !errors.As(out, &ce) {
		return out
	}
	for _, d := range st.Details() {
		if src, ok := d.(*mailv1.ErrorDetail); ok {
			dst := &bffmailv1.ErrorDetail{Reason: src.GetReason(), CurrentRevision: src.GetCurrentRevision()}
			if detail, derr := connect.NewErrorDetail(dst); derr == nil {
				ce.AddDetail(detail)
			}
		}
	}
	return ce
}

type mailboxHandler struct {
	bffmailv1connect.UnimplementedMailboxServiceHandler
	client mailv1.MailboxServiceClient
	now    func() time.Time
}

func (h *mailboxHandler) recent(ctx context.Context) error { return recent(ctx, h.now()) }

// recent refuses a sensitive change unless the password was checked on this session a short
// while ago. The page then sends the browser to OzID to confirm it.
func recent(ctx context.Context, now time.Time) error {
	bs, ok := session.FromBrowser(ctx)
	if !ok {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("sign in required"))
	}
	if now.Sub(bs.AuthenticatedAt) > session.SensitiveAuthMaxAge {
		return failure(connect.CodeFailedPrecondition, "reauth_required", "enter your password again to continue")
	}
	return nil
}

func (h *mailboxHandler) ListMailboxes(ctx context.Context, req *connect.Request[bffmailv1.ListMailboxesRequest]) (*connect.Response[bffmailv1.ListMailboxesResponse], error) {
	return relay[bffmailv1.ListMailboxesResponse](ctx, req, h.client.ListMailboxes)
}

func (h *mailboxHandler) GetMailbox(ctx context.Context, req *connect.Request[bffmailv1.GetMailboxRequest]) (*connect.Response[bffmailv1.GetMailboxResponse], error) {
	return relay[bffmailv1.GetMailboxResponse](ctx, req, h.client.GetMailbox)
}

func (h *mailboxHandler) SetPassword(ctx context.Context, req *connect.Request[bffmailv1.SetPasswordRequest]) (*connect.Response[bffmailv1.SetPasswordResponse], error) {
	if err := h.recent(ctx); err != nil {
		return nil, err
	}
	return relay[bffmailv1.SetPasswordResponse](ctx, req, h.client.SetPassword)
}

func (h *mailboxHandler) UpdateName(ctx context.Context, req *connect.Request[bffmailv1.UpdateNameRequest]) (*connect.Response[bffmailv1.UpdateNameResponse], error) {
	return relay[bffmailv1.UpdateNameResponse](ctx, req, h.client.UpdateName)
}

func (h *mailboxHandler) ListAliases(ctx context.Context, req *connect.Request[bffmailv1.ListAliasesRequest]) (*connect.Response[bffmailv1.ListAliasesResponse], error) {
	return relay[bffmailv1.ListAliasesResponse](ctx, req, h.client.ListAliases)
}

func (h *mailboxHandler) GetForwarding(ctx context.Context, req *connect.Request[bffmailv1.GetForwardingRequest]) (*connect.Response[bffmailv1.GetForwardingResponse], error) {
	return relay[bffmailv1.GetForwardingResponse](ctx, req, h.client.GetForwarding)
}

func (h *mailboxHandler) UpdateForwarding(ctx context.Context, req *connect.Request[bffmailv1.UpdateForwardingRequest]) (*connect.Response[bffmailv1.UpdateForwardingResponse], error) {
	// Turning it off only makes the mailbox safer.
	if req.Msg.GetEnabled() {
		if err := h.recent(ctx); err != nil {
			return nil, err
		}
	}
	return relay[bffmailv1.UpdateForwardingResponse](ctx, req, h.client.UpdateForwarding)
}

func (h *mailboxHandler) GetVacation(ctx context.Context, req *connect.Request[bffmailv1.GetVacationRequest]) (*connect.Response[bffmailv1.GetVacationResponse], error) {
	return relay[bffmailv1.GetVacationResponse](ctx, req, h.client.GetVacation)
}

func (h *mailboxHandler) UpdateVacation(ctx context.Context, req *connect.Request[bffmailv1.UpdateVacationRequest]) (*connect.Response[bffmailv1.UpdateVacationResponse], error) {
	return relay[bffmailv1.UpdateVacationResponse](ctx, req, h.client.UpdateVacation)
}

func (h *mailboxHandler) GetTwoStepStatus(ctx context.Context, req *connect.Request[bffmailv1.GetTwoStepStatusRequest]) (*connect.Response[bffmailv1.GetTwoStepStatusResponse], error) {
	return relay[bffmailv1.GetTwoStepStatusResponse](ctx, req, h.client.GetTwoStepStatus)
}

func (h *mailboxHandler) SignOut(ctx context.Context, req *connect.Request[bffmailv1.SignOutRequest]) (*connect.Response[bffmailv1.SignOutResponse], error) {
	if err := h.recent(ctx); err != nil {
		return nil, err
	}
	return relay[bffmailv1.SignOutResponse](ctx, req, h.client.SignOut)
}

func (h *mailboxHandler) ListAppTokens(ctx context.Context, req *connect.Request[bffmailv1.ListAppTokensRequest]) (*connect.Response[bffmailv1.ListAppTokensResponse], error) {
	return relay[bffmailv1.ListAppTokensResponse](ctx, req, h.client.ListAppTokens)
}

func (h *mailboxHandler) RevokeAppToken(ctx context.Context, req *connect.Request[bffmailv1.RevokeAppTokenRequest]) (*connect.Response[bffmailv1.RevokeAppTokenResponse], error) {
	if err := h.recent(ctx); err != nil {
		return nil, err
	}
	return relay[bffmailv1.RevokeAppTokenResponse](ctx, req, h.client.RevokeAppToken)
}

func (h *mailboxHandler) GetStorageUsage(ctx context.Context, req *connect.Request[bffmailv1.GetStorageUsageRequest]) (*connect.Response[bffmailv1.GetStorageUsageResponse], error) {
	return relay[bffmailv1.GetStorageUsageResponse](ctx, req, h.client.GetStorageUsage)
}

// messageHandler reads mail. There is nothing to protect against a double submit: no method changes anything.
type messageHandler struct {
	bffmailv1connect.UnimplementedMessageServiceHandler
	client mailv1.MessageServiceClient
}

func (h *messageHandler) ListLabels(ctx context.Context, req *connect.Request[bffmailv1.ListLabelsRequest]) (*connect.Response[bffmailv1.ListLabelsResponse], error) {
	return relay[bffmailv1.ListLabelsResponse](ctx, req, h.client.ListLabels)
}

func (h *messageHandler) ListThreads(ctx context.Context, req *connect.Request[bffmailv1.ListThreadsRequest]) (*connect.Response[bffmailv1.ListThreadsResponse], error) {
	return relay[bffmailv1.ListThreadsResponse](ctx, req, h.client.ListThreads)
}

func (h *messageHandler) GetThread(ctx context.Context, req *connect.Request[bffmailv1.GetThreadRequest]) (*connect.Response[bffmailv1.GetThreadResponse], error) {
	return relay[bffmailv1.GetThreadResponse](ctx, req, h.client.GetThread)
}

type domainHandler struct {
	bffmailv1connect.UnimplementedDomainServiceHandler
	client mailv1.DomainServiceClient
}

func (h *domainHandler) ListDomains(ctx context.Context, req *connect.Request[bffmailv1.ListDomainsRequest]) (*connect.Response[bffmailv1.ListDomainsResponse], error) {
	return relay[bffmailv1.ListDomainsResponse](ctx, req, h.client.ListDomains)
}

func (h *domainHandler) GetDomain(ctx context.Context, req *connect.Request[bffmailv1.GetDomainRequest]) (*connect.Response[bffmailv1.GetDomainResponse], error) {
	return relay[bffmailv1.GetDomainResponse](ctx, req, h.client.GetDomain)
}

func (h *domainHandler) VerifyDomain(ctx context.Context, req *connect.Request[bffmailv1.VerifyDomainRequest]) (*connect.Response[bffmailv1.VerifyDomainResponse], error) {
	return relay[bffmailv1.VerifyDomainResponse](ctx, req, h.client.VerifyDomain)
}

func (h *domainHandler) ListDomainMailboxes(ctx context.Context, req *connect.Request[bffmailv1.ListDomainMailboxesRequest]) (*connect.Response[bffmailv1.ListDomainMailboxesResponse], error) {
	return relay[bffmailv1.ListDomainMailboxesResponse](ctx, req, h.client.ListDomainMailboxes)
}

func (h *domainHandler) CreateDomainMailbox(ctx context.Context, req *connect.Request[bffmailv1.CreateDomainMailboxRequest]) (*connect.Response[bffmailv1.CreateDomainMailboxResponse], error) {
	return relay[bffmailv1.CreateDomainMailboxResponse](ctx, req, h.client.CreateDomainMailbox)
}

func (h *domainHandler) DeleteDomainMailbox(ctx context.Context, req *connect.Request[bffmailv1.DeleteDomainMailboxRequest]) (*connect.Response[bffmailv1.DeleteDomainMailboxResponse], error) {
	return relay[bffmailv1.DeleteDomainMailboxResponse](ctx, req, h.client.DeleteDomainMailbox)
}

func (h *domainHandler) ListMailboxAliases(ctx context.Context, req *connect.Request[bffmailv1.ListMailboxAliasesRequest]) (*connect.Response[bffmailv1.ListMailboxAliasesResponse], error) {
	return relay[bffmailv1.ListMailboxAliasesResponse](ctx, req, h.client.ListMailboxAliases)
}

func (h *domainHandler) CreateMailboxAlias(ctx context.Context, req *connect.Request[bffmailv1.CreateMailboxAliasRequest]) (*connect.Response[bffmailv1.CreateMailboxAliasResponse], error) {
	return relay[bffmailv1.CreateMailboxAliasResponse](ctx, req, h.client.CreateMailboxAlias)
}

func (h *domainHandler) DeleteMailboxAlias(ctx context.Context, req *connect.Request[bffmailv1.DeleteMailboxAliasRequest]) (*connect.Response[bffmailv1.DeleteMailboxAliasResponse], error) {
	return relay[bffmailv1.DeleteMailboxAliasResponse](ctx, req, h.client.DeleteMailboxAlias)
}

func (h *domainHandler) ListGroups(ctx context.Context, req *connect.Request[bffmailv1.ListGroupsRequest]) (*connect.Response[bffmailv1.ListGroupsResponse], error) {
	return relay[bffmailv1.ListGroupsResponse](ctx, req, h.client.ListGroups)
}

func (h *domainHandler) CreateGroup(ctx context.Context, req *connect.Request[bffmailv1.CreateGroupRequest]) (*connect.Response[bffmailv1.CreateGroupResponse], error) {
	return relay[bffmailv1.CreateGroupResponse](ctx, req, h.client.CreateGroup)
}

func (h *domainHandler) DeleteGroup(ctx context.Context, req *connect.Request[bffmailv1.DeleteGroupRequest]) (*connect.Response[bffmailv1.DeleteGroupResponse], error) {
	return relay[bffmailv1.DeleteGroupResponse](ctx, req, h.client.DeleteGroup)
}

func (h *domainHandler) ListGroupMembers(ctx context.Context, req *connect.Request[bffmailv1.ListGroupMembersRequest]) (*connect.Response[bffmailv1.ListGroupMembersResponse], error) {
	return relay[bffmailv1.ListGroupMembersResponse](ctx, req, h.client.ListGroupMembers)
}

func (h *domainHandler) AddGroupMember(ctx context.Context, req *connect.Request[bffmailv1.AddGroupMemberRequest]) (*connect.Response[bffmailv1.AddGroupMemberResponse], error) {
	return relay[bffmailv1.AddGroupMemberResponse](ctx, req, h.client.AddGroupMember)
}

func (h *domainHandler) RemoveGroupMember(ctx context.Context, req *connect.Request[bffmailv1.RemoveGroupMemberRequest]) (*connect.Response[bffmailv1.RemoveGroupMemberResponse], error) {
	return relay[bffmailv1.RemoveGroupMemberResponse](ctx, req, h.client.RemoveGroupMember)
}

type adminHandler struct {
	bffmailv1connect.UnimplementedMailAdminServiceHandler
	client   mailv1.MailAdminServiceClient
	accounts Accounts
	now      func() time.Time
}

// activeAccount refuses to grant to an account that does not exist or is closing: closing an
// account is what later cleans its mailboxes up, so one granted afterwards would be orphaned.
func (h *adminHandler) activeAccount(ctx context.Context, userID string) error {
	if u, err := uuid.Parse(userID); err != nil || u.String() != userID {
		return failure(connect.CodeInvalidArgument, "invalid_user_id", "user_id must be the UUID of an OzID account")
	}
	state, err := h.accounts.AuthState(ctx, userID)
	switch {
	case errors.Is(err, usersrv.ErrNotFound):
		return failure(connect.CodeNotFound, "user_not_found", "no such account")
	case err != nil:
		return err
	case state.Status != usersrv.StatusActive:
		return failure(connect.CodeFailedPrecondition, "user_not_active", "the account is not active")
	}
	return nil
}

func (h *adminHandler) ListPlans(ctx context.Context, req *connect.Request[bffmailv1.ListPlansRequest]) (*connect.Response[bffmailv1.ListPlansResponse], error) {
	return relay[bffmailv1.ListPlansResponse](ctx, req, h.client.ListPlans)
}

func (h *adminHandler) CreatePlan(ctx context.Context, req *connect.Request[bffmailv1.CreatePlanRequest]) (*connect.Response[bffmailv1.CreatePlanResponse], error) {
	return relay[bffmailv1.CreatePlanResponse](ctx, req, h.client.CreatePlan)
}

func (h *adminHandler) UpdatePlan(ctx context.Context, req *connect.Request[bffmailv1.UpdatePlanRequest]) (*connect.Response[bffmailv1.UpdatePlanResponse], error) {
	return relay[bffmailv1.UpdatePlanResponse](ctx, req, h.client.UpdatePlan)
}

func (h *adminHandler) GrantMailbox(ctx context.Context, req *connect.Request[bffmailv1.GrantMailboxRequest]) (*connect.Response[bffmailv1.GrantMailboxResponse], error) {
	if err := h.activeAccount(ctx, req.Msg.GetUserId()); err != nil {
		return nil, err
	}
	return relay[bffmailv1.GrantMailboxResponse](ctx, req, h.client.GrantMailbox)
}

func (h *adminHandler) ListAdminMailboxes(ctx context.Context, req *connect.Request[bffmailv1.ListAdminMailboxesRequest]) (*connect.Response[bffmailv1.ListAdminMailboxesResponse], error) {
	return relay[bffmailv1.ListAdminMailboxesResponse](ctx, req, h.client.ListAdminMailboxes)
}

func (h *adminHandler) GetAdminMailbox(ctx context.Context, req *connect.Request[bffmailv1.GetAdminMailboxRequest]) (*connect.Response[bffmailv1.GetAdminMailboxResponse], error) {
	return relay[bffmailv1.GetAdminMailboxResponse](ctx, req, h.client.GetAdminMailbox)
}

func (h *adminHandler) ExtendOrder(ctx context.Context, req *connect.Request[bffmailv1.ExtendOrderRequest]) (*connect.Response[bffmailv1.ExtendOrderResponse], error) {
	return relay[bffmailv1.ExtendOrderResponse](ctx, req, h.client.ExtendOrder)
}

func (h *adminHandler) SuspendMailbox(ctx context.Context, req *connect.Request[bffmailv1.SuspendMailboxRequest]) (*connect.Response[bffmailv1.SuspendMailboxResponse], error) {
	return relay[bffmailv1.SuspendMailboxResponse](ctx, req, h.client.SuspendMailbox)
}

func (h *adminHandler) ResumeMailbox(ctx context.Context, req *connect.Request[bffmailv1.ResumeMailboxRequest]) (*connect.Response[bffmailv1.ResumeMailboxResponse], error) {
	return relay[bffmailv1.ResumeMailboxResponse](ctx, req, h.client.ResumeMailbox)
}

func (h *adminHandler) CancelMailbox(ctx context.Context, req *connect.Request[bffmailv1.CancelMailboxRequest]) (*connect.Response[bffmailv1.CancelMailboxResponse], error) {
	return relay[bffmailv1.CancelMailboxResponse](ctx, req, h.client.CancelMailbox)
}

func (h *adminHandler) ConfirmDeleteMailbox(ctx context.Context, req *connect.Request[bffmailv1.ConfirmDeleteMailboxRequest]) (*connect.Response[bffmailv1.ConfirmDeleteMailboxResponse], error) {
	return relay[bffmailv1.ConfirmDeleteMailboxResponse](ctx, req, h.client.ConfirmDeleteMailbox)
}

func (h *adminHandler) RetryProvision(ctx context.Context, req *connect.Request[bffmailv1.RetryProvisionRequest]) (*connect.Response[bffmailv1.RetryProvisionResponse], error) {
	return relay[bffmailv1.RetryProvisionResponse](ctx, req, h.client.RetryProvision)
}

func (h *adminHandler) ListDomainUsage(ctx context.Context, req *connect.Request[bffmailv1.ListDomainUsageRequest]) (*connect.Response[bffmailv1.ListDomainUsageResponse], error) {
	return relay[bffmailv1.ListDomainUsageResponse](ctx, req, h.client.ListDomainUsage)
}

func (h *adminHandler) ListHostedDomains(ctx context.Context, req *connect.Request[bffmailv1.ListHostedDomainsRequest]) (*connect.Response[bffmailv1.ListHostedDomainsResponse], error) {
	return relay[bffmailv1.ListHostedDomainsResponse](ctx, req, h.client.ListHostedDomains)
}

func (h *adminHandler) CreateHostedDomain(ctx context.Context, req *connect.Request[bffmailv1.CreateHostedDomainRequest]) (*connect.Response[bffmailv1.CreateHostedDomainResponse], error) {
	if err := recent(ctx, h.now()); err != nil {
		return nil, err
	}
	return relay[bffmailv1.CreateHostedDomainResponse](ctx, req, h.client.CreateHostedDomain)
}

func (h *adminHandler) UpdateHostedDomain(ctx context.Context, req *connect.Request[bffmailv1.UpdateHostedDomainRequest]) (*connect.Response[bffmailv1.UpdateHostedDomainResponse], error) {
	if err := recent(ctx, h.now()); err != nil {
		return nil, err
	}
	return relay[bffmailv1.UpdateHostedDomainResponse](ctx, req, h.client.UpdateHostedDomain)
}

func (h *adminHandler) RemoveHostedDomain(ctx context.Context, req *connect.Request[bffmailv1.RemoveHostedDomainRequest]) (*connect.Response[bffmailv1.RemoveHostedDomainResponse], error) {
	if err := recent(ctx, h.now()); err != nil {
		return nil, err
	}
	return relay[bffmailv1.RemoveHostedDomainResponse](ctx, req, h.client.RemoveHostedDomain)
}

func (h *adminHandler) ListAuditLogs(ctx context.Context, req *connect.Request[bffmailv1.ListAuditLogsRequest]) (*connect.Response[bffmailv1.ListAuditLogsResponse], error) {
	return relay[bffmailv1.ListAuditLogsResponse](ctx, req, h.client.ListAuditLogs)
}

func (h *adminHandler) GrantDomain(ctx context.Context, req *connect.Request[bffmailv1.GrantDomainRequest]) (*connect.Response[bffmailv1.GrantDomainResponse], error) {
	if err := h.activeAccount(ctx, req.Msg.GetUserId()); err != nil {
		return nil, err
	}
	return relay[bffmailv1.GrantDomainResponse](ctx, req, h.client.GrantDomain)
}

func (h *adminHandler) ListAdminDomains(ctx context.Context, req *connect.Request[bffmailv1.ListAdminDomainsRequest]) (*connect.Response[bffmailv1.ListAdminDomainsResponse], error) {
	return relay[bffmailv1.ListAdminDomainsResponse](ctx, req, h.client.ListAdminDomains)
}

func (h *adminHandler) GetAdminDomain(ctx context.Context, req *connect.Request[bffmailv1.GetAdminDomainRequest]) (*connect.Response[bffmailv1.GetAdminDomainResponse], error) {
	return relay[bffmailv1.GetAdminDomainResponse](ctx, req, h.client.GetAdminDomain)
}

func (h *adminHandler) SuspendDomain(ctx context.Context, req *connect.Request[bffmailv1.SuspendDomainRequest]) (*connect.Response[bffmailv1.SuspendDomainResponse], error) {
	return relay[bffmailv1.SuspendDomainResponse](ctx, req, h.client.SuspendDomain)
}

func (h *adminHandler) ResumeDomain(ctx context.Context, req *connect.Request[bffmailv1.ResumeDomainRequest]) (*connect.Response[bffmailv1.ResumeDomainResponse], error) {
	return relay[bffmailv1.ResumeDomainResponse](ctx, req, h.client.ResumeDomain)
}

func (h *adminHandler) CancelDomain(ctx context.Context, req *connect.Request[bffmailv1.CancelDomainRequest]) (*connect.Response[bffmailv1.CancelDomainResponse], error) {
	return relay[bffmailv1.CancelDomainResponse](ctx, req, h.client.CancelDomain)
}

func (h *adminHandler) ConfirmDeleteDomain(ctx context.Context, req *connect.Request[bffmailv1.ConfirmDeleteDomainRequest]) (*connect.Response[bffmailv1.ConfirmDeleteDomainResponse], error) {
	return relay[bffmailv1.ConfirmDeleteDomainResponse](ctx, req, h.client.ConfirmDeleteDomain)
}

func (h *adminHandler) RetryDomain(ctx context.Context, req *connect.Request[bffmailv1.RetryDomainRequest]) (*connect.Response[bffmailv1.RetryDomainResponse], error) {
	return relay[bffmailv1.RetryDomainResponse](ctx, req, h.client.RetryDomain)
}
