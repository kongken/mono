package application

import (
	"context"

	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent/domain"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (s *AdminService) domainOut(d core.DomainInfo, pending bool) *mailv1.AdminDomain {
	now := s.core.Now()
	return &mailv1.AdminDomain{
		Id: d.ID, Name: d.Name, Status: domainStatusOut[core.EffectiveDomainStatus(d.Domain, now)], UserId: deref(d.UserID), Order: orderOut(d.Edges.Order, now), HostDomain: d.HostDomain,
		MailboxesUsed: int32(d.Used), MailboxesMax: int32(d.Max), VerifiedAt: stamp(d.VerifiedAt), SuspendedAt: stamp(d.SuspendedAt), DeleteAfter: stamp(d.DeleteAfter),
		Deletable: core.DomainDeletable(d.Domain, now), AutoDelete: d.AutoDelete, LastErrorCode: d.LastErrorCode, Pending: pending, Revision: d.Revision, CreatedAt: timestamppb.New(d.CreatedAt),
	}
}

func (s *AdminService) domain(ctx context.Context, id string) (*mailv1.AdminDomain, error) {
	d, err := s.core.Domain(ctx, id)
	if err != nil {
		return nil, err
	}
	pending, err := s.core.Pending(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.domainOut(d, pending[id]), nil
}

func (s *AdminService) GrantDomain(ctx context.Context, req *mailv1.GrantDomainRequest) (*mailv1.GrantDomainResponse, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	id, err := s.core.GrantDomain(ctx, core.Admin(admin), req.GetMutationId(), core.GrantDomainInput{UserID: req.GetUserId(), PlanID: req.GetPlanId(), Name: req.GetName(), ExpiresAt: req.GetExpiresAt().AsTime()})
	if err != nil {
		return nil, toStatus(ctx, "GrantDomain", err)
	}
	d, err := s.domain(ctx, id)
	if err != nil {
		return nil, toStatus(ctx, "GrantDomain", err)
	}
	return &mailv1.GrantDomainResponse{Domain: d}, nil
}

var domainStatusIn = func() map[mailv1.DomainStatus]domain.Status {
	out := map[mailv1.DomainStatus]domain.Status{}
	for k, v := range domainStatusOut {
		out[v] = k
	}
	return out
}()

func (s *AdminService) ListAdminDomains(ctx context.Context, req *mailv1.ListAdminDomainsRequest) (*mailv1.ListAdminDomainsResponse, error) {
	list, next, err := s.core.ListDomains(ctx, core.DomainFilter{Status: domainStatusIn[req.GetStatus()], Query: req.GetQuery(), AwaitingDeletion: req.GetAwaitingDeletion(),
		PageSize: req.GetPageSize(), PageToken: req.GetPageToken()})
	if err != nil {
		return nil, toStatus(ctx, "ListAdminDomains", err)
	}
	ids := make([]string, len(list))
	for i, d := range list {
		ids[i] = d.ID
	}
	pending, err := s.core.Pending(ctx, ids...)
	if err != nil {
		return nil, toStatus(ctx, "ListAdminDomains", err)
	}
	res := &mailv1.ListAdminDomainsResponse{NextPageToken: next}
	for _, d := range list {
		res.Domains = append(res.Domains, s.domainOut(d, pending[d.ID]))
	}
	return res, nil
}

func (s *AdminService) GetAdminDomain(ctx context.Context, req *mailv1.GetAdminDomainRequest) (*mailv1.GetAdminDomainResponse, error) {
	d, err := s.domain(ctx, req.GetDomainId())
	if err != nil {
		return nil, toStatus(ctx, "GetAdminDomain", err)
	}
	return &mailv1.GetAdminDomainResponse{Domain: d}, nil
}

// changeDomain runs one lifecycle change and returns the domain as it is afterwards.
func (s *AdminService) changeDomain(ctx context.Context, method, id string, revision int64, do func(context.Context, core.Actor, string, int64) error) (*mailv1.AdminDomain, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err = do(ctx, core.Admin(admin), id, revision); err != nil {
		return nil, toStatus(ctx, method, err)
	}
	d, err := s.domain(ctx, id)
	return d, toStatus(ctx, method, err)
}

func (s *AdminService) SuspendDomain(ctx context.Context, req *mailv1.SuspendDomainRequest) (*mailv1.SuspendDomainResponse, error) {
	d, err := s.changeDomain(ctx, "SuspendDomain", req.GetDomainId(), req.GetExpectedRevision(), s.core.SuspendDomain)
	if err != nil {
		return nil, err
	}
	return &mailv1.SuspendDomainResponse{Domain: d}, nil
}

func (s *AdminService) ResumeDomain(ctx context.Context, req *mailv1.ResumeDomainRequest) (*mailv1.ResumeDomainResponse, error) {
	d, err := s.changeDomain(ctx, "ResumeDomain", req.GetDomainId(), req.GetExpectedRevision(), s.core.ResumeDomain)
	if err != nil {
		return nil, err
	}
	return &mailv1.ResumeDomainResponse{Domain: d}, nil
}

func (s *AdminService) CancelDomain(ctx context.Context, req *mailv1.CancelDomainRequest) (*mailv1.CancelDomainResponse, error) {
	d, err := s.changeDomain(ctx, "CancelDomain", req.GetDomainId(), req.GetExpectedRevision(), s.core.CancelDomain)
	if err != nil {
		return nil, err
	}
	return &mailv1.CancelDomainResponse{Domain: d}, nil
}

func (s *AdminService) ConfirmDeleteDomain(ctx context.Context, req *mailv1.ConfirmDeleteDomainRequest) (*mailv1.ConfirmDeleteDomainResponse, error) {
	d, err := s.changeDomain(ctx, "ConfirmDeleteDomain", req.GetDomainId(), req.GetExpectedRevision(), s.core.ConfirmDeleteDomain)
	if err != nil {
		return nil, err
	}
	return &mailv1.ConfirmDeleteDomainResponse{Domain: d}, nil
}

func (s *AdminService) RetryDomain(ctx context.Context, req *mailv1.RetryDomainRequest) (*mailv1.RetryDomainResponse, error) {
	d, err := s.changeDomain(ctx, "RetryDomain", req.GetDomainId(), req.GetExpectedRevision(), s.core.RetryDomain)
	if err != nil {
		return nil, err
	}
	return &mailv1.RetryDomainResponse{Domain: d}, nil
}
