package core

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/provider"
	"google.golang.org/grpc/codes"
)

// ErrNotActive refuses to use a mailbox that is not active.
var ErrNotActive = refuse(codes.FailedPrecondition, "mailbox_not_active", "the mailbox is not active")

// ListOwned returns the mailboxes of a user, without the deleted ones, with their orders.
func (s *Service) ListOwned(ctx context.Context, userID string) ([]*ent.Mailbox, error) {
	return s.db.Mailbox.Query().Where(mailbox.UserID(userID), mailbox.StatusNEQ(mailbox.StatusDeleted)).
		WithOrder().WithOwnDomain().Order(ent.Asc(mailbox.FieldCreatedAt), ent.Asc(mailbox.FieldID)).All(ctx)
}

// Owned returns a mailbox of the user in any state. Somebody else's mailbox, a deleted one and
// one that never existed are the same ErrNotFound.
func (s *Service) Owned(ctx context.Context, userID, id string) (*ent.Mailbox, error) {
	if userID == "" || !validID(id) {
		return nil, ErrNotFound
	}
	m, err := s.db.Mailbox.Query().Where(mailbox.ID(id), mailbox.UserID(userID), mailbox.StatusNEQ(mailbox.StatusDeleted)).WithOrder().WithOwnDomain().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	return m, err
}

// Active returns a mailbox of the user that can be used right now. Every operation on the
// Workspace account of a mailbox goes through it: it is where an ID becomes an address.
func (s *Service) Active(ctx context.Context, userID, id string) (*ent.Mailbox, error) {
	m, err := s.Owned(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if EffectiveStatus(m, s.time()) != mailbox.StatusActive || m.ProviderUserID == "" {
		return nil, ErrNotActive
	}
	return m, nil
}

// verifiedFor is how long reading trusts the last look at an account. Changes always look again.
const verifiedFor = time.Minute

// verify compares the Workspace account with the record of m before anything is done to it for its
// owner, unless that was done within maxAge. An account somebody renamed by hand may be on a domain
// this service must not touch, and one made anew on the address holds somebody else's mail.
func (s *Service) verify(ctx context.Context, m *ent.Mailbox, maxAge time.Duration) error {
	if at, ok := s.verified.Load(m.ID); ok && s.time().Sub(at.(time.Time)) < maxAge {
		return nil
	}
	u, err := s.dir.GetUser(ctx, account(m))
	switch {
	case errors.Is(err, provider.ErrNotFound):
		return refuse(codes.FailedPrecondition, codeMissing, "the Workspace account of this mailbox was not found")
	case err != nil:
		return ProviderError(err)
	case !matches(m, u):
		s.verified.Delete(m.ID)
		slog.Error("mail: the account does not match its mailbox; it was not used", "mailbox", m.ID)
		return refuse(codes.FailedPrecondition, codeMismatch, "the Workspace account is not the one of this mailbox")
	}
	s.verified.Store(m.ID, s.time())
	return nil
}

// Status is the state callers see now.
func (s *Service) Status(m *ent.Mailbox) mailbox.Status {
	return EffectiveStatus(m, s.time())
}

// ProviderError turns a failed provider call into a refusal the user can understand.
func ProviderError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, provider.ErrUnmanaged):
		return refuse(codes.FailedPrecondition, "unmanaged_domain", "the mail domain is not managed by this service")
	case errors.Is(err, provider.ErrUnauthorized):
		return refuse(codes.FailedPrecondition, "provider_unauthorized", "the mail host has not authorized this function")
	case errors.Is(err, provider.ErrNotReady):
		return refuse(codes.FailedPrecondition, "provider_not_ready", "the mail host is still preparing this mailbox")
	case errors.Is(err, provider.ErrInvalid):
		return refuse(codes.InvalidArgument, "provider_refused", "the mail host refused the values")
	case errors.Is(err, provider.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, provider.ErrConflict):
		return refuse(codes.AlreadyExists, "address_in_use", "the address is already in use")
	case errors.Is(err, provider.ErrTooLarge):
		return refuse(codes.FailedPrecondition, "too_large", "the content is over the size limit")
	case errors.Is(err, provider.ErrTemporary):
		return refuse(codes.Unavailable, "provider_unavailable", "the mail host is unavailable")
	}
	return err
}

// checkPassword applies the rules Workspace has for passwords.
func checkPassword(p string) error {
	if len(p) < 8 || len(p) > 100 {
		return invalid("invalid_password", "the password must be 8 to 100 characters")
	}
	for i := range len(p) {
		if p[i] < 0x20 || p[i] > 0x7e {
			return invalid("invalid_password", "the password may only use ASCII letters, digits and symbols")
		}
	}
	return nil
}

// SetPassword hands a new password to Workspace. The password is a parameter and nothing else: it
// is not stored, logged, hashed for the receipt or put into an error.
func (s *Service) SetPassword(ctx context.Context, userID, id, password string) (*ent.Mailbox, error) {
	m, err := s.Active(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if err = checkPassword(password); err != nil {
		return nil, err
	}
	if err = s.verify(ctx, m, 0); err != nil {
		return nil, s.refused(ctx, User(userID), "mailbox.set_password", mailboxTarget(id), err)
	}
	if err = s.dir.SetPassword(ctx, account(m), password); err != nil {
		if errors.Is(err, provider.ErrInvalid) {
			err = refuse(codes.InvalidArgument, "password_rejected", "the mail host refused this password; choose a stronger one")
		} else {
			err = ProviderError(err)
		}
		return nil, s.refused(ctx, User(userID), "mailbox.set_password", mailboxTarget(id), err)
	}
	if err = s.db.Mailbox.UpdateOneID(id).SetPasswordSetAt(s.time()).Exec(ctx); err != nil {
		return nil, err
	}
	s.Audit(ctx, User(userID), "mailbox.set_password", mailboxTarget(id), "ok")
	return s.Owned(ctx, userID, id)
}
