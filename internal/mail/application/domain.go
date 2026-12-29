package application

import (
	"context"

	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent/domain"
	"github.com/kongken/mono/internal/mail/limits"
	"github.com/kongken/mono/internal/mail/provider"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// DomainService implements mail.v1.DomainService for the owner of a custom domain.
type DomainService struct {
	mailv1.UnimplementedDomainServiceServer
	core  *core.Service
	limit Limiter
	boxes *MailboxService
}

func NewDomainService(c *core.Service, l Limiter) *DomainService {
	return &DomainService{core: c, limit: l, boxes: NewMailboxService(c, l)}
}

var domainStatusOut = map[domain.Status]mailv1.DomainStatus{
	domain.StatusProvisioning: mailv1.DomainStatus_DOMAIN_STATUS_PROVISIONING,
	domain.StatusFailed:       mailv1.DomainStatus_DOMAIN_STATUS_FAILED,
	domain.StatusPendingDNS:   mailv1.DomainStatus_DOMAIN_STATUS_PENDING_DNS,
	domain.StatusActive:       mailv1.DomainStatus_DOMAIN_STATUS_ACTIVE,
	domain.StatusSuspended:    mailv1.DomainStatus_DOMAIN_STATUS_SUSPENDED,
	domain.StatusExpired:      mailv1.DomainStatus_DOMAIN_STATUS_EXPIRED,
	domain.StatusCancelled:    mailv1.DomainStatus_DOMAIN_STATUS_CANCELLED,
	domain.StatusDeleted:      mailv1.DomainStatus_DOMAIN_STATUS_DELETED,
}

// Google's mail server for every Workspace domain.
const (
	mailServer         = "smtp.google.com"
	mailServerPriority = 1
)

func (s *DomainService) out(d core.DomainInfo) *mailv1.Domain {
	st := core.EffectiveDomainStatus(d.Domain, s.core.Now())
	out := &mailv1.Domain{Id: d.ID, Name: d.Name, Status: domainStatusOut[st], ExpiresAt: timestamppb.New(d.Edges.Order.ExpiresAt),
		MailboxesUsed: int32(d.Used), MailboxesMax: int32(d.Max), CreatedAt: timestamppb.New(d.CreatedAt)}
	if (st == domain.StatusPendingDNS || st == domain.StatusActive) && d.VerificationToken != "" {
		out.DnsRecords = []*mailv1.DnsRecord{
			{Type: "TXT", Name: "@", Value: d.VerificationToken},
			{Type: "MX", Name: "@", Value: mailServer, Priority: mailServerPriority},
		}
	}
	return out
}

func (s *DomainService) ListDomains(ctx context.Context, _ *mailv1.ListDomainsRequest) (*mailv1.ListDomainsResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.core.ListOwnedDomains(ctx, user)
	if err != nil {
		return nil, toStatus(ctx, "ListDomains", err)
	}
	res := &mailv1.ListDomainsResponse{}
	for _, d := range list {
		res.Domains = append(res.Domains, s.out(d))
	}
	return res, nil
}

func (s *DomainService) GetDomain(ctx context.Context, req *mailv1.GetDomainRequest) (*mailv1.GetDomainResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.core.OwnedDomain(ctx, user, req.GetDomainId())
	if err != nil {
		return nil, toStatus(ctx, "GetDomain", err)
	}
	return &mailv1.GetDomainResponse{Domain: s.out(d)}, nil
}

func (s *DomainService) VerifyDomain(ctx context.Context, req *mailv1.VerifyDomainRequest) (*mailv1.VerifyDomainResponse, error) {
	user, err := reader(ctx, s.limit, limits.Verify)
	if err != nil {
		return nil, err
	}
	if err = s.core.VerifyDomain(ctx, user, req.GetDomainId()); err != nil {
		return nil, toStatus(ctx, "VerifyDomain", err)
	}
	d, err := s.core.OwnedDomain(ctx, user, req.GetDomainId())
	if err != nil {
		return nil, toStatus(ctx, "VerifyDomain", err)
	}
	return &mailv1.VerifyDomainResponse{Domain: s.out(d)}, nil
}

func (s *DomainService) ListDomainMailboxes(ctx context.Context, req *mailv1.ListDomainMailboxesRequest) (*mailv1.ListDomainMailboxesResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.core.DomainMailboxes(ctx, user, req.GetDomainId())
	if err != nil {
		return nil, toStatus(ctx, "ListDomainMailboxes", err)
	}
	res := &mailv1.ListDomainMailboxesResponse{}
	for _, m := range list {
		res.Mailboxes = append(res.Mailboxes, s.boxes.out(m))
	}
	return res, nil
}

func (s *DomainService) CreateDomainMailbox(ctx context.Context, req *mailv1.CreateDomainMailboxRequest) (*mailv1.CreateDomainMailboxResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	id, err := s.core.CreateDomainMailbox(ctx, user, req.GetMutationId(), core.NewMailbox{DomainID: req.GetDomainId(), LocalPart: req.GetLocalPart(), Given: req.GetGivenName(), Family: req.GetFamilyName()})
	if err != nil {
		return nil, toStatus(ctx, "CreateDomainMailbox", err)
	}
	m, err := s.core.Owned(ctx, user, id)
	if err != nil {
		return nil, toStatus(ctx, "CreateDomainMailbox", err)
	}
	return &mailv1.CreateDomainMailboxResponse{Mailbox: s.boxes.out(m)}, nil
}

func (s *DomainService) DeleteDomainMailbox(ctx context.Context, req *mailv1.DeleteDomainMailboxRequest) (*mailv1.DeleteDomainMailboxResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	if err = s.core.DeleteDomainMailbox(ctx, user, req.GetDomainId(), req.GetMailboxId()); err != nil {
		return nil, toStatus(ctx, "DeleteDomainMailbox", err)
	}
	m, err := s.core.Mailbox(ctx, req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "DeleteDomainMailbox", err)
	}
	return &mailv1.DeleteDomainMailboxResponse{Mailbox: s.boxes.out(m)}, nil
}

func (s *DomainService) ListMailboxAliases(ctx context.Context, req *mailv1.ListMailboxAliasesRequest) (*mailv1.ListMailboxAliasesResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	aliases, err := s.core.MailboxAliases(ctx, user, req.GetDomainId(), req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "ListMailboxAliases", err)
	}
	return &mailv1.ListMailboxAliasesResponse{Aliases: aliases}, nil
}

func (s *DomainService) CreateMailboxAlias(ctx context.Context, req *mailv1.CreateMailboxAliasRequest) (*mailv1.CreateMailboxAliasResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	alias, err := s.core.CreateAlias(ctx, user, req.GetMutationId(), req.GetDomainId(), req.GetMailboxId(), req.GetLocalPart())
	if err != nil {
		return nil, toStatus(ctx, "CreateMailboxAlias", err)
	}
	return &mailv1.CreateMailboxAliasResponse{Alias: alias}, nil
}

func (s *DomainService) DeleteMailboxAlias(ctx context.Context, req *mailv1.DeleteMailboxAliasRequest) (*mailv1.DeleteMailboxAliasResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	if err = s.core.DeleteAlias(ctx, user, req.GetDomainId(), req.GetMailboxId(), req.GetAlias()); err != nil {
		return nil, toStatus(ctx, "DeleteMailboxAlias", err)
	}
	return &mailv1.DeleteMailboxAliasResponse{}, nil
}

func groupOut(g provider.Group) *mailv1.Group {
	return &mailv1.Group{Id: g.ID, Email: g.Email, Name: g.Name, MemberCount: int32(g.Members)}
}

func (s *DomainService) ListGroups(ctx context.Context, req *mailv1.ListGroupsRequest) (*mailv1.ListGroupsResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	groups, err := s.core.Groups(ctx, user, req.GetDomainId())
	if err != nil {
		return nil, toStatus(ctx, "ListGroups", err)
	}
	res := &mailv1.ListGroupsResponse{MaxGroups: core.MaxGroups}
	for _, g := range groups {
		res.Groups = append(res.Groups, groupOut(g))
	}
	return res, nil
}

func (s *DomainService) CreateGroup(ctx context.Context, req *mailv1.CreateGroupRequest) (*mailv1.CreateGroupResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	g, err := s.core.CreateGroup(ctx, user, req.GetMutationId(), req.GetDomainId(), req.GetLocalPart(), req.GetName())
	if err != nil {
		return nil, toStatus(ctx, "CreateGroup", err)
	}
	return &mailv1.CreateGroupResponse{Group: groupOut(g)}, nil
}

func (s *DomainService) DeleteGroup(ctx context.Context, req *mailv1.DeleteGroupRequest) (*mailv1.DeleteGroupResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	if err = s.core.DeleteGroup(ctx, user, req.GetDomainId(), req.GetGroupId()); err != nil {
		return nil, toStatus(ctx, "DeleteGroup", err)
	}
	return &mailv1.DeleteGroupResponse{}, nil
}

func (s *DomainService) ListGroupMembers(ctx context.Context, req *mailv1.ListGroupMembersRequest) (*mailv1.ListGroupMembersResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	members, err := s.core.GroupMembers(ctx, user, req.GetDomainId(), req.GetGroupId())
	if err != nil {
		return nil, toStatus(ctx, "ListGroupMembers", err)
	}
	res := &mailv1.ListGroupMembersResponse{}
	for _, m := range members {
		res.Members = append(res.Members, &mailv1.GroupMember{Id: m.ID, Email: m.Email})
	}
	return res, nil
}

func (s *DomainService) AddGroupMember(ctx context.Context, req *mailv1.AddGroupMemberRequest) (*mailv1.AddGroupMemberResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	m, err := s.core.AddGroupMember(ctx, user, req.GetMutationId(), req.GetDomainId(), req.GetGroupId(), req.GetEmail())
	if err != nil {
		return nil, toStatus(ctx, "AddGroupMember", err)
	}
	return &mailv1.AddGroupMemberResponse{Member: &mailv1.GroupMember{Id: m.ID, Email: m.Email}}, nil
}

func (s *DomainService) RemoveGroupMember(ctx context.Context, req *mailv1.RemoveGroupMemberRequest) (*mailv1.RemoveGroupMemberResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	if err = s.core.RemoveGroupMember(ctx, user, req.GetDomainId(), req.GetGroupId(), req.GetMemberId()); err != nil {
		return nil, toStatus(ctx, "RemoveGroupMember", err)
	}
	return &mailv1.RemoveGroupMemberResponse{}, nil
}
