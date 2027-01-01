package application

import (
	"context"

	"github.com/kongken/mono/internal/mail/core"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
)

func hostedOut(d core.HostedDomain) *mailv1.HostedDomain {
	status := mailv1.HostedDomainStatus_HOSTED_DOMAIN_STATUS_DISABLED
	if d.Enabled {
		status = mailv1.HostedDomainStatus_HOSTED_DOMAIN_STATUS_ENABLED
	}
	return &mailv1.HostedDomain{Domain: d.Domain, Status: status, AdminSubject: d.AdminSubject, MaxAccounts: int32(d.MaxAccounts), Used: int32(d.Used), Reserved: int32(d.Reserved),
		ActivePlans: int32(d.ActivePlans), ActiveOrders: int32(d.ActiveOrders), CustomDomains: int32(d.CustomDomains), Revision: d.Revision}
}

func (s *AdminService) ListHostedDomains(ctx context.Context, _ *mailv1.ListHostedDomainsRequest) (*mailv1.ListHostedDomainsResponse, error) {
	list, err := s.core.HostedDomains(ctx)
	if err != nil {
		return nil, toStatus(ctx, "ListHostedDomains", err)
	}
	res := &mailv1.ListHostedDomainsResponse{}
	for _, d := range list {
		res.Domains = append(res.Domains, hostedOut(d))
	}
	return res, nil
}

func (s *AdminService) CreateHostedDomain(ctx context.Context, req *mailv1.CreateHostedDomainRequest) (*mailv1.CreateHostedDomainResponse, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.core.CreateHostedDomain(ctx, core.Admin(admin), req.GetMutationId(), req.GetDomain(),
		core.HostedDomainInput{AdminSubject: req.GetAdminSubject(), MaxAccounts: int(req.GetMaxAccounts())})
	if err != nil {
		return nil, toStatus(ctx, "CreateHostedDomain", err)
	}
	return &mailv1.CreateHostedDomainResponse{Domain: hostedOut(d)}, nil
}

func (s *AdminService) UpdateHostedDomain(ctx context.Context, req *mailv1.UpdateHostedDomainRequest) (*mailv1.UpdateHostedDomainResponse, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.core.UpdateHostedDomain(ctx, core.Admin(admin), req.GetDomain(), req.GetExpectedRevision(),
		core.HostedDomainInput{AdminSubject: req.GetAdminSubject(), MaxAccounts: int(req.GetMaxAccounts()), Enabled: req.GetEnabled()})
	if err != nil {
		return nil, toStatus(ctx, "UpdateHostedDomain", err)
	}
	return &mailv1.UpdateHostedDomainResponse{Domain: hostedOut(d)}, nil
}

func (s *AdminService) RemoveHostedDomain(ctx context.Context, req *mailv1.RemoveHostedDomainRequest) (*mailv1.RemoveHostedDomainResponse, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.core.RemoveHostedDomain(ctx, core.Admin(admin), req.GetDomain(), req.GetExpectedRevision()); err != nil {
		return nil, toStatus(ctx, "RemoveHostedDomain", err)
	}
	return &mailv1.RemoveHostedDomainResponse{}, nil
}
