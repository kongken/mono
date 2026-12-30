package application

import (
	"context"

	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/limits"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// MailboxService implements mail.v1.MailboxService for the owner of a mailbox.
type MailboxService struct {
	mailv1.UnimplementedMailboxServiceServer
	core  *core.Service
	limit Limiter
}

func NewMailboxService(c *core.Service, l Limiter) *MailboxService {
	return &MailboxService{core: c, limit: l}
}

var statusOut = map[mailbox.Status]mailv1.MailboxStatus{
	mailbox.StatusProvisioning: mailv1.MailboxStatus_MAILBOX_STATUS_PROVISIONING,
	mailbox.StatusFailed:       mailv1.MailboxStatus_MAILBOX_STATUS_FAILED,
	mailbox.StatusActive:       mailv1.MailboxStatus_MAILBOX_STATUS_ACTIVE,
	mailbox.StatusSuspended:    mailv1.MailboxStatus_MAILBOX_STATUS_SUSPENDED,
	mailbox.StatusExpired:      mailv1.MailboxStatus_MAILBOX_STATUS_EXPIRED,
	mailbox.StatusCancelled:    mailv1.MailboxStatus_MAILBOX_STATUS_CANCELLED,
	mailbox.StatusDeleted:      mailv1.MailboxStatus_MAILBOX_STATUS_DELETED,
}

func (s *MailboxService) out(m *ent.Mailbox) *mailv1.Mailbox {
	return &mailv1.Mailbox{
		Id: m.ID, Email: m.Email, Status: statusOut[s.core.Status(m)], ExpiresAt: timestamppb.New(m.Edges.Order.ExpiresAt),
		PasswordSet: m.PasswordSetAt != nil, CreatedAt: timestamppb.New(m.CreatedAt), GivenName: m.GivenName, FamilyName: m.FamilyName, DeleteAfter: stamp(m.DeleteAfter),
	}
}

func (s *MailboxService) ListMailboxes(ctx context.Context, _ *mailv1.ListMailboxesRequest) (*mailv1.ListMailboxesResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.core.ListOwned(ctx, user)
	if err != nil {
		return nil, toStatus(ctx, "ListMailboxes", err)
	}
	res := &mailv1.ListMailboxesResponse{}
	for _, m := range list {
		res.Mailboxes = append(res.Mailboxes, s.out(m))
	}
	return res, nil
}

func (s *MailboxService) GetMailbox(ctx context.Context, req *mailv1.GetMailboxRequest) (*mailv1.GetMailboxResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	m, err := s.core.Owned(ctx, user, req.GetMailboxId())
	if err != nil {
		return nil, toStatus(ctx, "GetMailbox", err)
	}
	return &mailv1.GetMailboxResponse{Mailbox: s.out(m)}, nil
}

func (s *MailboxService) SetPassword(ctx context.Context, req *mailv1.SetPasswordRequest) (*mailv1.SetPasswordResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err = spend(ctx, s.limit, limits.Password, user); err != nil {
		return nil, toStatus(ctx, "SetPassword", err)
	}
	m, err := s.core.SetPassword(ctx, user, req.GetMailboxId(), req.GetPassword())
	if err != nil {
		return nil, toStatus(ctx, "SetPassword", err)
	}
	return &mailv1.SetPasswordResponse{Mailbox: s.out(m)}, nil
}
