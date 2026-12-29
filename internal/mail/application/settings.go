package application

import (
	"context"
	"time"

	"github.com/kongken/mono/internal/mail/limits"
	"github.com/kongken/mono/internal/mail/provider"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (s *MailboxService) UpdateName(ctx context.Context, req *mailv1.UpdateNameRequest) (*mailv1.UpdateNameResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	m, err := s.core.UpdateName(ctx, user, req.GetMailboxId(), req.GetGivenName(), req.GetFamilyName())
	if err != nil {
		return nil, toStatus(ctx, "UpdateName", err)
	}
	return &mailv1.UpdateNameResponse{Mailbox: s.out(m)}, nil
}

func (s *MailboxService) ListAliases(ctx context.Context, req *mailv1.ListAliasesRequest) (*mailv1.ListAliasesResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	aliases, err := s.core.Aliases(ctx, user, req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "ListAliases", err)
	}
	return &mailv1.ListAliasesResponse{Aliases: aliases}, nil
}

var dispositionOut = map[provider.Disposition]mailv1.ForwardingDisposition{
	provider.DispositionKeep:     mailv1.ForwardingDisposition_FORWARDING_DISPOSITION_KEEP,
	provider.DispositionMarkRead: mailv1.ForwardingDisposition_FORWARDING_DISPOSITION_MARK_READ,
	provider.DispositionArchive:  mailv1.ForwardingDisposition_FORWARDING_DISPOSITION_ARCHIVE,
	provider.DispositionTrash:    mailv1.ForwardingDisposition_FORWARDING_DISPOSITION_TRASH,
}

func dispositionIn(d mailv1.ForwardingDisposition) provider.Disposition {
	for k, v := range dispositionOut {
		if v == d {
			return k
		}
	}
	return ""
}

func forwardingOut(f provider.Forwarding) *mailv1.Forwarding {
	out := &mailv1.Forwarding{Enabled: f.Enabled, Address: f.Address, Disposition: dispositionOut[f.Disposition]}
	for _, a := range f.Addresses {
		out.Addresses = append(out.Addresses, &mailv1.ForwardingAddress{Email: a.Email, Verified: a.Verified})
	}
	return out
}

func (s *MailboxService) GetForwarding(ctx context.Context, req *mailv1.GetForwardingRequest) (*mailv1.GetForwardingResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	f, err := s.core.Forwarding(ctx, user, req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "GetForwarding", err)
	}
	return &mailv1.GetForwardingResponse{Forwarding: forwardingOut(f)}, nil
}

func (s *MailboxService) UpdateForwarding(ctx context.Context, req *mailv1.UpdateForwardingRequest) (*mailv1.UpdateForwardingResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	f, err := s.core.SetForwarding(ctx, user, req.GetMailboxId(), provider.Forwarding{Enabled: req.GetEnabled(), Address: req.GetAddress(), Disposition: dispositionIn(req.GetDisposition())})
	if err != nil {
		return nil, toStatus(ctx, "UpdateForwarding", err)
	}
	return &mailv1.UpdateForwardingResponse{Forwarding: forwardingOut(f)}, nil
}

func optionalStamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func optionalTime(t *timestamppb.Timestamp) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.AsTime()
}

func vacationOut(v provider.Vacation) *mailv1.Vacation {
	return &mailv1.Vacation{Enabled: v.Enabled, Subject: v.Subject, Body: v.Body, Formatted: v.Formatted, StartsAt: optionalStamp(v.Start), EndsAt: optionalStamp(v.End),
		ContactsOnly: v.ContactsOnly, DomainOnly: v.DomainOnly}
}

func (s *MailboxService) GetVacation(ctx context.Context, req *mailv1.GetVacationRequest) (*mailv1.GetVacationResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	v, err := s.core.Vacation(ctx, user, req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "GetVacation", err)
	}
	return &mailv1.GetVacationResponse{Vacation: vacationOut(v)}, nil
}

func (s *MailboxService) UpdateVacation(ctx context.Context, req *mailv1.UpdateVacationRequest) (*mailv1.UpdateVacationResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	in := req.GetVacation()
	v, err := s.core.SetVacation(ctx, user, req.GetMailboxId(), provider.Vacation{Enabled: in.GetEnabled(), Subject: in.GetSubject(), Body: in.GetBody(),
		Start: optionalTime(in.GetStartsAt()), End: optionalTime(in.GetEndsAt()), ContactsOnly: in.GetContactsOnly(), DomainOnly: in.GetDomainOnly()})
	if err != nil {
		return nil, toStatus(ctx, "UpdateVacation", err)
	}
	return &mailv1.UpdateVacationResponse{Vacation: vacationOut(v)}, nil
}

func (s *MailboxService) GetTwoStepStatus(ctx context.Context, req *mailv1.GetTwoStepStatusRequest) (*mailv1.GetTwoStepStatusResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	p, err := s.core.Profile(ctx, user, req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "GetTwoStepStatus", err)
	}
	return &mailv1.GetTwoStepStatusResponse{Enrolled: p.TwoStepEnrolled, Enforced: p.TwoStepEnforced}, nil
}

func (s *MailboxService) SignOut(ctx context.Context, req *mailv1.SignOutRequest) (*mailv1.SignOutResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	if err = s.core.SignOut(ctx, user, req.GetMailboxId()); err != nil {
		return nil, toStatus(ctx, "SignOut", err)
	}
	return &mailv1.SignOutResponse{}, nil
}

func (s *MailboxService) ListAppTokens(ctx context.Context, req *mailv1.ListAppTokensRequest) (*mailv1.ListAppTokensResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	tokens, err := s.core.AppTokens(ctx, user, req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "ListAppTokens", err)
	}
	res := &mailv1.ListAppTokensResponse{}
	for _, t := range tokens {
		res.Tokens = append(res.Tokens, &mailv1.AppToken{ClientId: t.ClientID, Name: t.Name, Scopes: t.Scopes})
	}
	return res, nil
}

func (s *MailboxService) RevokeAppToken(ctx context.Context, req *mailv1.RevokeAppTokenRequest) (*mailv1.RevokeAppTokenResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	if err = s.core.RevokeAppToken(ctx, user, req.GetMailboxId(), req.GetClientId()); err != nil {
		return nil, toStatus(ctx, "RevokeAppToken", err)
	}
	return &mailv1.RevokeAppTokenResponse{}, nil
}

func (s *MailboxService) GetStorageUsage(ctx context.Context, req *mailv1.GetStorageUsageRequest) (*mailv1.GetStorageUsageResponse, error) {
	user, err := reader(ctx, s.limit, limits.Settings)
	if err != nil {
		return nil, err
	}
	u, err := s.core.Storage(ctx, user, req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "GetStorageUsage", err)
	}
	return &mailv1.GetStorageUsageResponse{UsedBytes: u.Used, MailBytes: u.Mail, TotalBytes: u.Total, AsOf: u.AsOf.Format(time.DateOnly)}, nil
}
