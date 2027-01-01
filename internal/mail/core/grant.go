package core

import (
	"context"
	"time"

	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/hosteddomain"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/plan"
	"github.com/kongken/mono/internal/mail/ent/predicate"
	"github.com/kongken/mono/internal/mail/ent/providerjob"
	"github.com/kongken/mono/internal/mail/ent/purchase"
	"google.golang.org/grpc/codes"
)

// defaultFamilyName fills the family name Workspace requires until the owner chooses a name.
const defaultFamilyName = "OzMail"

var (
	errDomainFull   = refuse(codes.ResourceExhausted, "domain_full", "the mail domain has reached its account limit")
	errAddressInUse = refuse(codes.AlreadyExists, "address_in_use", "the address is already registered")

	errNotConfigured = refuse(codes.FailedPrecondition, "domain_not_configured", "the plan's domain is not a hosted mail domain")
	errHostDisabled  = refuse(codes.FailedPrecondition, "hosted_domain_disabled", "the mail domain is disabled and takes nothing new")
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

// createOrder registers how long something runs. price is that of one year.
func createOrder(ctx context.Context, tx *ent.Tx, id, userID string, p *ent.Plan, price int64, starts, expires time.Time) error {
	return tx.Order.Create().SetID(id).SetUserID(userID).SetPlanID(p.ID).SetKind(order.Kind(p.Kind)).SetPriceMinor(price).
		SetCurrency(p.Currency).SetStartsAt(starts).SetExpiresAt(expires).Exec(ctx)
}

// occupied counts the mailboxes that still hold a Workspace account on domain, whatever their
// state: only a confirmed deletion frees the place.
func occupied(ctx context.Context, c *ent.MailboxClient, domain string) (int, error) {
	return c.Query().Where(mailbox.Domain(domain), mailbox.ReleasedAtIsNil()).Count(ctx)
}

// holding selects the purchases that hold an address and a place at now.
func holding(now time.Time) predicate.Purchase {
	return purchase.And(purchase.KindEQ(purchase.KindNew), purchase.StatusEQ(purchase.StatusAwaitingPayment), purchase.ReservedUntilGT(now))
}

// reserved counts the places of a domain held by unpaid purchases other than except.
func (s *Service) reserved(ctx context.Context, c *ent.PurchaseClient, domain, except string) (int, error) {
	return c.Query().Where(purchase.Domain(domain), holding(s.time()), purchase.IDNEQ(except)).Count(ctx)
}

// room refuses when a hosted domain has no place left. Administrators' grants and purchases go
// through it under the same row lock, so together they cannot exceed the limit. host was read under
// that lock, so a limit an administrator changed meanwhile counts. except is the purchase that asks
// for its own place.
func (s *Service) room(ctx context.Context, tx *ent.Tx, host *ent.HostedDomain, except string) error {
	used, err := occupied(ctx, tx.Mailbox, host.ID)
	if err != nil {
		return err
	}
	held, err := s.reserved(ctx, tx.Purchase, host.ID, except)
	if err != nil {
		return err
	}
	if used+held >= host.MaxAccounts {
		return errDomainFull
	}
	return nil
}

// addressFree refuses an address that has a mailbox or is held by a purchase other than except.
func (s *Service) addressFree(ctx context.Context, tx *ent.Tx, local, domain, except string) error {
	taken, err := tx.Mailbox.Query().Where(mailbox.Email(local+"@"+domain), mailbox.ReleasedAtIsNil()).Exist(ctx)
	if err == nil && !taken {
		taken, err = tx.Purchase.Query().Where(purchase.Domain(domain), purchase.LocalPart(local), holding(s.time()), purchase.IDNEQ(except)).Exist(ctx)
	}
	if err == nil && taken {
		return errAddressInUse
	}
	return err
}

// lockHost takes the row lock of a hosted domain, which serializes counting and registering on it
// with each other and with every change of its settings, and returns the settings as they are now.
func lockHost(ctx context.Context, tx *ent.Tx, domain string) (*ent.HostedDomain, error) {
	d, err := tx.HostedDomain.Query().Where(hosteddomain.ID(domain)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) || err == nil && d.Status == hosteddomain.StatusUnmanaged {
		return nil, errNotConfigured
	}
	return d, err
}

// lockOpenHost is lockHost for something new, which a disabled domain does not take.
func lockOpenHost(ctx context.Context, tx *ent.Tx, domain string) (*ent.HostedDomain, error) {
	d, err := lockHost(ctx, tx, domain)
	if err == nil && d.Status != hosteddomain.StatusEnabled {
		return nil, errHostDisabled
	}
	return d, err
}

// registerMailbox adds the row and its provisioning job. The caller holds the lock of the domain
// and has checked the limit and the address.
func (s *Service) registerMailbox(ctx context.Context, tx *ent.Tx, m *ent.MailboxCreate, id, local, domain string) error {
	if err := m.SetID(id).SetEmail(local + "@" + domain).SetDomain(domain).Exec(ctx); err != nil {
		return err
	}
	return s.enqueue(ctx, tx, providerjob.TargetKindMailbox, id, providerjob.ActionProvision)
}

// newMailbox starts the row of a mailbox on a hosted domain; the owner chooses a name later.
func newMailbox(tx *ent.Tx, orderID, userID, local string) *ent.MailboxCreate {
	return tx.Mailbox.Create().SetOrderID(orderID).SetUserID(userID).SetGivenName(local[:min(len(local), 60)]).SetFamilyName(defaultFamilyName)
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
		host, err := lockOpenHost(ctx, tx, p.Domain)
		if err != nil {
			return err
		}
		if err = s.room(ctx, tx, host, ""); err != nil {
			return err
		}
		if err = s.addressFree(ctx, tx, local, p.Domain, ""); err != nil {
			return err
		}
		now := s.time()
		orderID := newID()
		if err = createOrder(ctx, tx, orderID, in.UserID, p, p.PriceMinor, now, expires); err != nil {
			return err
		}
		if err = s.registerMailbox(ctx, tx, newMailbox(tx, orderID, in.UserID, local), id, local, p.Domain); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, now, a, "mailbox.grant", mailboxTarget(id), "ok")
	})
}
