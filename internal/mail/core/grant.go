package core

import (
	"context"
	"time"

	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/hosteddomain"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/plan"
	"github.com/kongken/mono/internal/mail/ent/providerjob"
	"google.golang.org/grpc/codes"
)

// defaultFamilyName fills the family name Workspace requires until the owner chooses a name.
const defaultFamilyName = "OzMail"

var (
	errDomainFull   = refuse(codes.ResourceExhausted, "domain_full", "the mail domain has reached its account limit")
	errAddressInUse = refuse(codes.AlreadyExists, "address_in_use", "the address is already registered")
)

// GrantInput describes one mailbox to grant.
type GrantInput struct {
	UserID    string
	PlanID    string
	LocalPart string
	ExpiresAt time.Time
}

// checkTerm accepts an end between now and maxTerm.
func (s *Service) checkTerm(expires time.Time) error {
	now := s.time()
	if !expires.After(now) || expires.After(now.Add(maxTerm)) {
		return invalid("invalid_expiry", "the end must be in the future and within ten years")
	}
	return nil
}

// grantablePlan loads an active plan of the wanted kind under a share lock.
func grantablePlan(ctx context.Context, tx *ent.Tx, id string, kind plan.Kind) (*ent.Plan, error) {
	p, err := tx.Plan.Query().Where(plan.ID(id)).ForShare().Only(ctx)
	switch {
	case ent.IsNotFound(err):
		return nil, refuse(codes.NotFound, "plan_not_found", "the plan does not exist")
	case err != nil:
		return nil, err
	case p.Kind != kind:
		return nil, refuse(codes.FailedPrecondition, "plan_kind_mismatch", "this plan cannot be granted as "+string(kind))
	case !p.Active:
		return nil, refuse(codes.FailedPrecondition, "plan_inactive", "the plan is no longer offered")
	}
	return p, nil
}

func createOrder(ctx context.Context, tx *ent.Tx, id, userID string, p *ent.Plan, starts, expires time.Time) error {
	return tx.Order.Create().SetID(id).SetUserID(userID).SetPlanID(p.ID).SetKind(order.Kind(p.Kind)).SetPriceMinor(p.PriceMinor).
		SetCurrency(p.Currency).SetStartsAt(starts).SetExpiresAt(expires).Exec(ctx)
}

// occupied counts the mailboxes that still hold a Workspace account on domain, whatever their
// state: only a confirmed deletion frees the place.
func occupied(ctx context.Context, c *ent.MailboxClient, domain string) (int, error) {
	return c.Query().Where(mailbox.Domain(domain), mailbox.ReleasedAtIsNil()).Count(ctx)
}

// lockHostedDomain takes the row lock that serializes counting and registering on a configured domain.
func lockHostedDomain(ctx context.Context, tx *ent.Tx, domain string) error {
	if err := tx.HostedDomain.Create().SetID(domain).OnConflictColumns(hosteddomain.FieldID).Ignore().Exec(ctx); err != nil {
		return err
	}
	_, err := tx.HostedDomain.Query().Where(hosteddomain.ID(domain)).ForUpdate().Only(ctx)
	return err
}

// registerMailbox adds the row and its provisioning job. The caller holds the lock of the domain
// and has checked the limit.
func (s *Service) registerMailbox(ctx context.Context, tx *ent.Tx, m *ent.MailboxCreate, id, local, domain string) error {
	email := local + "@" + domain
	taken, err := tx.Mailbox.Query().Where(mailbox.Email(email), mailbox.ReleasedAtIsNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if taken {
		return errAddressInUse
	}
	if err = m.SetID(id).SetEmail(email).SetDomain(domain).Exec(ctx); err != nil {
		return err
	}
	return s.enqueue(ctx, tx, providerjob.TargetKindMailbox, id, providerjob.ActionProvision)
}

// GrantMailbox registers an order and its mailbox and queues the Workspace account. Counting
// the domain's accounts and registering happen in one transaction under the domain's lock, so
// concurrent grants cannot exceed the limit; a refusal leaves no order.
func (s *Service) GrantMailbox(ctx context.Context, a Actor, mutationID string, in GrantInput) (string, error) {
	id, err := s.grantMailbox(ctx, a, mutationID, in)
	return id, s.refused(ctx, a, "mailbox.grant", "", err)
}

func (s *Service) grantMailbox(ctx context.Context, a Actor, mutationID string, in GrantInput) (string, error) {
	if !validID(in.UserID) {
		return "", invalid("invalid_user_id", "user_id must be the UUID of an OzID account")
	}
	if !validID(in.PlanID) {
		return "", refuse(codes.NotFound, "plan_not_found", "the plan does not exist")
	}
	local, err := normalizeLocalPart(in.LocalPart)
	if err != nil {
		return "", err
	}
	expires := in.ExpiresAt.UTC().Truncate(time.Microsecond)
	hash := requestHash(in.UserID, in.PlanID, local, expires)
	return s.once(ctx, a, mutationID, "mailbox.grant", hash, func(tx *ent.Tx, id string) error {
		// Inside the receipt, so a repeated request is answered even after the term has passed.
		if err := s.checkTerm(expires); err != nil {
			return err
		}
		p, err := grantablePlan(ctx, tx, in.PlanID, plan.KindMailbox)
		if err != nil {
			return err
		}
		host, ok := s.domains.Configured(p.Domain)
		if !ok {
			return refuse(codes.FailedPrecondition, "domain_not_configured", "the plan's domain is not a configured mail domain")
		}
		if err = lockHostedDomain(ctx, tx, p.Domain); err != nil {
			return err
		}
		used, err := occupied(ctx, tx.Mailbox, p.Domain)
		if err != nil {
			return err
		}
		if used >= host.MaxAccounts {
			return errDomainFull
		}
		now := s.time()
		orderID := newID()
		if err = createOrder(ctx, tx, orderID, in.UserID, p, now, expires); err != nil {
			return err
		}
		m := tx.Mailbox.Create().SetOrderID(orderID).SetUserID(in.UserID).SetGivenName(local[:min(len(local), 60)]).SetFamilyName(defaultFamilyName)
		if err = s.registerMailbox(ctx, tx, m, id, local, p.Domain); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, now, a, "mailbox.grant", mailboxTarget(id), "ok")
	})
}
