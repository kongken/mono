package application

import (
	"context"
	"time"

	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/plan"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// AdminService implements mail.v1.MailAdminService. The mail-admin role is checked from the
// signed credential before any method runs (rpcauth, required_role).
type AdminService struct {
	mailv1.UnimplementedMailAdminServiceServer
	core *core.Service
}

func NewAdminService(c *core.Service) *AdminService { return &AdminService{core: c} }

var planKindOut = map[plan.Kind]mailv1.PlanKind{
	plan.KindMailbox:      mailv1.PlanKind_PLAN_KIND_MAILBOX,
	plan.KindCustomDomain: mailv1.PlanKind_PLAN_KIND_CUSTOM_DOMAIN,
}

var planKindIn = map[mailv1.PlanKind]plan.Kind{
	mailv1.PlanKind_PLAN_KIND_MAILBOX:       plan.KindMailbox,
	mailv1.PlanKind_PLAN_KIND_CUSTOM_DOMAIN: plan.KindCustomDomain,
}

var orderStatusOut = map[order.Status]mailv1.OrderStatus{
	order.StatusActive:    mailv1.OrderStatus_ORDER_STATUS_ACTIVE,
	order.StatusExpired:   mailv1.OrderStatus_ORDER_STATUS_EXPIRED,
	order.StatusCancelled: mailv1.OrderStatus_ORDER_STATUS_CANCELLED,
}

func planOut(p *ent.Plan) *mailv1.Plan {
	return &mailv1.Plan{Id: p.ID, Kind: planKindOut[p.Kind], Name: p.Name, Domain: p.Domain, PriceMinor: p.PriceMinor, Currency: p.Currency,
		MaxMailboxes: int32(p.MaxMailboxes), Active: p.Active, Revision: p.Revision, Purchasable: p.Purchasable, Renewable: p.Renewable}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func orderOut(o *ent.Order, now time.Time) *mailv1.Order {
	st := o.Status
	if st == order.StatusActive && !o.ExpiresAt.After(now) {
		st = order.StatusExpired
	}
	out := &mailv1.Order{Id: o.ID, UserId: deref(o.UserID), PlanId: o.PlanID, Kind: planKindOut[plan.Kind(o.Kind)], Status: orderStatusOut[st],
		PriceMinor: o.PriceMinor, Currency: o.Currency, StartsAt: timestamppb.New(o.StartsAt), ExpiresAt: timestamppb.New(o.ExpiresAt), Revision: o.Revision}
	if p := o.Edges.Plan; p != nil {
		out.PlanName = p.Name
	}
	return out
}

func (s *AdminService) mailboxOut(m *ent.Mailbox, pending bool) *mailv1.AdminMailbox {
	now := s.core.Now()
	return &mailv1.AdminMailbox{
		Id: m.ID, Email: m.Email, Status: statusOut[s.core.Status(m)], UserId: deref(m.UserID), Order: orderOut(m.Edges.Order, now),
		SuspendedAt: stamp(m.SuspendedAt), DeleteAfter: stamp(m.DeleteAfter), Deletable: core.Deletable(m, now), AutoDelete: m.AutoDelete,
		LastErrorCode: m.LastErrorCode, Pending: pending, Revision: m.Revision, CreatedAt: timestamppb.New(m.CreatedAt), DomainId: deref(m.DomainID),
	}
}

func (s *AdminService) mailbox(ctx context.Context, id string) (*mailv1.AdminMailbox, error) {
	m, err := s.core.Mailbox(ctx, id)
	if err != nil {
		return nil, err
	}
	pending, err := s.core.Pending(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.mailboxOut(m, pending[id]), nil
}

func (s *AdminService) ListPlans(ctx context.Context, _ *mailv1.ListPlansRequest) (*mailv1.ListPlansResponse, error) {
	list, err := s.core.ListPlans(ctx)
	if err != nil {
		return nil, toStatus(ctx, "ListPlans", err)
	}
	domains, err := s.core.PlanDomains(ctx)
	if err != nil {
		return nil, toStatus(ctx, "ListPlans", err)
	}
	res := &mailv1.ListPlansResponse{Domains: domains}
	for _, p := range list {
		res.Plans = append(res.Plans, planOut(p))
	}
	return res, nil
}

func (s *AdminService) CreatePlan(ctx context.Context, req *mailv1.CreatePlanRequest) (*mailv1.CreatePlanResponse, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.core.CreatePlan(ctx, core.Admin(admin), req.GetMutationId(), core.PlanInput{Kind: planKindIn[req.GetKind()], Name: req.GetName(),
		Domain: req.GetDomain(), PriceMinor: req.GetPriceMinor(), Currency: req.GetCurrency(), MaxMailboxes: int(req.GetMaxMailboxes())})
	if err != nil {
		return nil, toStatus(ctx, "CreatePlan", err)
	}
	return &mailv1.CreatePlanResponse{Plan: planOut(p)}, nil
}

func (s *AdminService) UpdatePlan(ctx context.Context, req *mailv1.UpdatePlanRequest) (*mailv1.UpdatePlanResponse, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.core.UpdatePlan(ctx, core.Admin(admin), req.GetPlanId(), req.GetExpectedRevision(), core.PlanInput{Name: req.GetName(),
		PriceMinor: req.GetPriceMinor(), Currency: req.GetCurrency(), MaxMailboxes: int(req.GetMaxMailboxes()), Active: req.GetActive(),
		Purchasable: req.GetPurchasable(), Renewable: req.GetRenewable()})
	if err != nil {
		return nil, toStatus(ctx, "UpdatePlan", err)
	}
	return &mailv1.UpdatePlanResponse{Plan: planOut(p)}, nil
}

func (s *AdminService) GrantMailbox(ctx context.Context, req *mailv1.GrantMailboxRequest) (*mailv1.GrantMailboxResponse, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	id, err := s.core.GrantMailbox(ctx, core.Admin(admin), req.GetMutationId(), core.GrantInput{UserID: req.GetUserId(), PlanID: req.GetPlanId(),
		LocalPart: req.GetLocalPart(), ExpiresAt: req.GetExpiresAt().AsTime()})
	if err != nil {
		return nil, toStatus(ctx, "GrantMailbox", err)
	}
	m, err := s.mailbox(ctx, id)
	if err != nil {
		return nil, toStatus(ctx, "GrantMailbox", err)
	}
	return &mailv1.GrantMailboxResponse{Mailbox: m}, nil
}

var statusIn = func() map[mailv1.MailboxStatus]mailbox.Status {
	out := map[mailv1.MailboxStatus]mailbox.Status{}
	for k, v := range statusOut {
		out[v] = k
	}
	return out
}()

func (s *AdminService) ListAdminMailboxes(ctx context.Context, req *mailv1.ListAdminMailboxesRequest) (*mailv1.ListAdminMailboxesResponse, error) {
	list, next, err := s.core.ListMailboxes(ctx, core.MailboxFilter{Status: statusIn[req.GetStatus()], Query: req.GetQuery(), Domain: req.GetDomain(),
		AwaitingDeletion: req.GetAwaitingDeletion(), PageSize: req.GetPageSize(), PageToken: req.GetPageToken()})
	if err != nil {
		return nil, toStatus(ctx, "ListAdminMailboxes", err)
	}
	ids := make([]string, len(list))
	for i, m := range list {
		ids[i] = m.ID
	}
	pending, err := s.core.Pending(ctx, ids...)
	if err != nil {
		return nil, toStatus(ctx, "ListAdminMailboxes", err)
	}
	res := &mailv1.ListAdminMailboxesResponse{NextPageToken: next}
	for _, m := range list {
		res.Mailboxes = append(res.Mailboxes, s.mailboxOut(m, pending[m.ID]))
	}
	return res, nil
}

func (s *AdminService) GetAdminMailbox(ctx context.Context, req *mailv1.GetAdminMailboxRequest) (*mailv1.GetAdminMailboxResponse, error) {
	m, err := s.mailbox(ctx, req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "GetAdminMailbox", err)
	}
	return &mailv1.GetAdminMailboxResponse{Mailbox: m}, nil
}

func (s *AdminService) ExtendOrder(ctx context.Context, req *mailv1.ExtendOrderRequest) (*mailv1.ExtendOrderResponse, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.core.ExtendOrder(ctx, core.Admin(admin), req.GetOrderId(), req.GetExpectedRevision(), req.GetExpiresAt().AsTime()); err != nil {
		return nil, toStatus(ctx, "ExtendOrder", err)
	}
	o, err := s.core.Order(ctx, req.GetOrderId())
	if err != nil {
		return nil, toStatus(ctx, "ExtendOrder", err)
	}
	return &mailv1.ExtendOrderResponse{Order: orderOut(o, s.core.Now())}, nil
}

// change runs one lifecycle change and returns the mailbox as it is afterwards.
func (s *AdminService) change(ctx context.Context, method, id string, revision int64, do func(context.Context, core.Actor, string, int64) error) (*mailv1.AdminMailbox, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err = do(ctx, core.Admin(admin), id, revision); err != nil {
		return nil, toStatus(ctx, method, err)
	}
	m, err := s.mailbox(ctx, id)
	return m, toStatus(ctx, method, err)
}

func (s *AdminService) SuspendMailbox(ctx context.Context, req *mailv1.SuspendMailboxRequest) (*mailv1.SuspendMailboxResponse, error) {
	m, err := s.change(ctx, "SuspendMailbox", req.GetMailboxId(), req.GetExpectedRevision(), s.core.Suspend)
	if err != nil {
		return nil, err
	}
	return &mailv1.SuspendMailboxResponse{Mailbox: m}, nil
}

func (s *AdminService) ResumeMailbox(ctx context.Context, req *mailv1.ResumeMailboxRequest) (*mailv1.ResumeMailboxResponse, error) {
	m, err := s.change(ctx, "ResumeMailbox", req.GetMailboxId(), req.GetExpectedRevision(), s.core.Resume)
	if err != nil {
		return nil, err
	}
	return &mailv1.ResumeMailboxResponse{Mailbox: m}, nil
}

func (s *AdminService) CancelMailbox(ctx context.Context, req *mailv1.CancelMailboxRequest) (*mailv1.CancelMailboxResponse, error) {
	m, err := s.change(ctx, "CancelMailbox", req.GetMailboxId(), req.GetExpectedRevision(), s.core.Cancel)
	if err != nil {
		return nil, err
	}
	return &mailv1.CancelMailboxResponse{Mailbox: m}, nil
}

func (s *AdminService) ConfirmDeleteMailbox(ctx context.Context, req *mailv1.ConfirmDeleteMailboxRequest) (*mailv1.ConfirmDeleteMailboxResponse, error) {
	m, err := s.change(ctx, "ConfirmDeleteMailbox", req.GetMailboxId(), req.GetExpectedRevision(), s.core.ConfirmDelete)
	if err != nil {
		return nil, err
	}
	return &mailv1.ConfirmDeleteMailboxResponse{Mailbox: m}, nil
}

func (s *AdminService) RetryProvision(ctx context.Context, req *mailv1.RetryProvisionRequest) (*mailv1.RetryProvisionResponse, error) {
	m, err := s.change(ctx, "RetryProvision", req.GetMailboxId(), req.GetExpectedRevision(), s.core.RetryProvision)
	if err != nil {
		return nil, err
	}
	return &mailv1.RetryProvisionResponse{Mailbox: m}, nil
}

func (s *AdminService) ListDomainUsage(ctx context.Context, _ *mailv1.ListDomainUsageRequest) (*mailv1.ListDomainUsageResponse, error) {
	list, err := s.core.DomainUsage(ctx)
	if err != nil {
		return nil, toStatus(ctx, "ListDomainUsage", err)
	}
	res := &mailv1.ListDomainUsageResponse{}
	for _, u := range list {
		res.Domains = append(res.Domains, &mailv1.DomainUsage{Domain: u.Domain, Used: int32(u.Used), MaxAccounts: int32(u.MaxAccounts), Reserved: int32(u.Reserved)})
	}
	return res, nil
}

func (s *AdminService) ListAuditLogs(ctx context.Context, req *mailv1.ListAuditLogsRequest) (*mailv1.ListAuditLogsResponse, error) {
	list, next, err := s.core.ListAudit(ctx, core.AuditFilter{Target: req.GetTarget(), Action: req.GetAction(), PageSize: req.GetPageSize(), PageToken: req.GetPageToken()})
	if err != nil {
		return nil, toStatus(ctx, "ListAuditLogs", err)
	}
	res := &mailv1.ListAuditLogsResponse{NextPageToken: next}
	for _, a := range list {
		log := &mailv1.AuditLog{Id: a.ID, ActorId: a.ActorID, ActorKind: string(a.ActorKind), Action: a.Action, Target: a.Target,
			Result: a.Result, CreatedAt: timestamppb.New(a.CreatedAt)}
		for _, c := range a.Changes {
			log.Changes = append(log.Changes, &mailv1.AuditChange{Field: c.Field, Before: c.Before, After: c.After})
		}
		res.Logs = append(res.Logs, log)
	}
	return res, nil
}
