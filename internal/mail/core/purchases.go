package core

import (
	"context"
	"errors"
	"time"

	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/hosteddomain"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/plan"
	"github.com/kongken/mono/internal/mail/ent/predicate"
	"github.com/kongken/mono/internal/mail/ent/purchase"
	"github.com/kongken/mono/internal/mail/provider"
	"github.com/kongken/mono/internal/platform/keyset"
	"google.golang.org/grpc/codes"
)

const (
	// MaxYears is the longest term sold at once.
	MaxYears = 3
	// ReservationTime is how long an unpaid purchase holds its address and place. The checkout page
	// ends well before it.
	ReservationTime = 60 * time.Minute
)

// The reasons a purchase was closed or rejected (reason_code), next to those of a refused grant.
const (
	reasonExpired   = "expired"
	reasonCancelled = "cancelled"
	reasonClosed    = "account_closed"
	// reasonNotProvisioned: an administrator gave up on a mailbox that could not be made.
	reasonNotProvisioned = "not_provisioned"
)

var (
	errPlanNotFound    = refuse(codes.NotFound, "plan_not_found", "the plan does not exist")
	errNotForSale      = refuse(codes.FailedPrecondition, "plan_not_for_sale", "the plan is not for sale")
	errNotRenewable    = refuse(codes.FailedPrecondition, "not_renewable", "this mailbox cannot be renewed")
	errPurchasePending = refuse(codes.FailedPrecondition, "purchase_pending", "there is an unpaid purchase; finish or cancel it first")
	errPriceChanged    = refuse(codes.FailedPrecondition, "price_changed", "the price has changed")
	errTermTooLong     = refuse(codes.FailedPrecondition, "term_too_long", "the mailbox would run for more than ten years")
)

// addYears adds calendar years in UTC. 29 February becomes 28 February in a year that has none.
func addYears(t time.Time, years int) time.Time {
	t = t.UTC()
	out := t.AddDate(years, 0, 0)
	if out.Month() != t.Month() { // 29 February rolled over into March
		out = out.AddDate(0, 0, -out.Day())
	}
	return out
}

// later is the moment a renewal counts from: the end of the order, or now when that has passed.
func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Term is one length on offer.
type Term struct {
	Years       int
	AmountMinor int64
	ExpiresAt   time.Time
}

// Offer is something the user can pay for. Unavailable says why not now.
type Offer struct {
	Plan        *ent.Plan
	Unavailable string
	Terms       []Term
}

func (s *Service) terms(p *ent.Plan, from time.Time) []Term {
	limit := s.time().Add(maxTerm)
	var out []Term
	for y := 1; y <= MaxYears; y++ {
		if end := addYears(from, y); !end.After(limit) {
			out = append(out, Term{Years: y, AmountMinor: p.PriceMinor * int64(y), ExpiresAt: end})
		}
	}
	return out
}

// Offers lists the mailboxes that can be bought. A full domain stays on the list with the reason, a
// disabled one does not.
func (s *Service) Offers(ctx context.Context) ([]Offer, error) {
	plans, err := s.db.Plan.Query().Where(plan.Active(true), plan.Purchasable(true), plan.KindEQ(plan.KindMailbox)).
		Order(ent.Asc(plan.FieldPriceMinor), ent.Asc(plan.FieldCreatedAt), ent.Asc(plan.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	usage, err := s.DomainUsage(ctx)
	if err != nil {
		return nil, err
	}
	var out []Offer
	for _, p := range plans {
		for _, u := range usage {
			if u.Domain != p.Domain || !u.Enabled {
				continue
			}
			o := Offer{Plan: p, Terms: s.terms(p, s.time())}
			if u.Used >= u.MaxAccounts {
				o.Unavailable = errDomainFull.Reason
			}
			out = append(out, o)
		}
	}
	return out, nil
}

// renewable refuses a mailbox its owner cannot renew: one on a custom domain, or one that an
// administrator stopped, that was cancelled or that never came into use.
func (s *Service) renewable(m *ent.Mailbox, o *ent.Order) error {
	if m.DomainID != nil || o.Kind != order.KindMailbox || o.Status == order.StatusCancelled {
		return errNotRenewable
	}
	if m.Status != mailbox.StatusActive && m.Status != mailbox.StatusExpired {
		return errNotRenewable
	}
	return nil
}

func waitingRenewal(orderID string) []predicate.Purchase {
	return []predicate.Purchase{purchase.OrderID(orderID), purchase.KindEQ(purchase.KindRenew), purchase.StatusEQ(purchase.StatusAwaitingPayment)}
}

// RenewalOffer returns what renewing a mailbox of the user costs, or nothing when it cannot be renewed.
func (s *Service) RenewalOffer(ctx context.Context, userID, mailboxID string) ([]Offer, error) {
	m, err := s.Owned(ctx, userID, mailboxID)
	if err != nil {
		return nil, err
	}
	if s.renewable(m, m.Edges.Order) != nil {
		return nil, nil
	}
	p, err := s.db.Plan.Get(ctx, m.Edges.Order.PlanID)
	if err != nil || !p.Renewable {
		return nil, err
	}
	out := Offer{Plan: p, Terms: s.terms(p, later(m.Edges.Order.ExpiresAt, s.time()))}
	if len(out.Terms) == 0 {
		out.Unavailable = errTermTooLong.Reason
	}
	open, err := s.db.Purchase.Query().Where(waitingRenewal(m.OrderID)...).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if open {
		out.Unavailable = errPurchasePending.Reason
	}
	return []Offer{out}, nil
}

// PurchaseInput describes what a user wants to buy. ExpectedAmount is what they were shown: it is
// compared, never used.
type PurchaseInput struct {
	Kind           purchase.Kind
	PlanID         string
	LocalPart      string
	MailboxID      string
	Years          int
	ExpectedAmount int64
}

// CreatePurchase registers a purchase and returns its ID. The amount is the plan's price at this
// moment and stays what it is. For a new mailbox the address and one place of the domain are held
// until the purchase is paid or its reservation ends.
func (s *Service) CreatePurchase(ctx context.Context, userID, mutationID string, in PurchaseInput) (string, error) {
	a := User(userID)
	id, err := s.createPurchase(ctx, a, mutationID, in)
	return id, s.refused(ctx, a, "purchase.create", "", err)
}

func (s *Service) createPurchase(ctx context.Context, a Actor, mutationID string, in PurchaseInput) (string, error) {
	if !validID(a.ID) {
		return "", invalid("invalid_user_id", "user_id must be the UUID of an OzID account")
	}
	if in.Years < 1 || in.Years > MaxYears {
		return "", invalid("invalid_years", "choose 1 to 3 years")
	}
	const operation = "purchase.create"
	switch in.Kind {
	case purchase.KindRenew:
		if !validID(in.MailboxID) {
			return "", ErrNotFound
		}
		return s.once(ctx, a, mutationID, operation, requestHash(in.Kind, in.MailboxID, in.Years), func(tx *ent.Tx, id string) error {
			return s.registerRenewal(ctx, tx, a, id, in)
		})
	case purchase.KindNew:
	default:
		return "", invalid("invalid_purchase_kind", "say whether this is a new mailbox or a renewal")
	}
	if !validID(in.PlanID) {
		return "", errPlanNotFound
	}
	local, err := normalizeLocalPart(in.LocalPart)
	if err != nil {
		return "", err
	}
	in.LocalPart = local
	hash := requestHash(in.Kind, in.PlanID, local, in.Years)
	if id, found, err := s.replayed(ctx, a, mutationID, operation, hash); found || err != nil {
		return id, err
	}
	if err = s.addressUnknown(ctx, in.PlanID, local); err != nil {
		return "", err
	}
	return s.once(ctx, a, mutationID, operation, hash, func(tx *ent.Tx, id string) error { return s.registerPurchase(ctx, tx, a, id, in) })
}

// addressUnknown looks, before anything is reserved, whether Workspace has an account on the
// address already. The answer can be outdated a moment later; provisioning checks again.
func (s *Service) addressUnknown(ctx context.Context, planID, local string) error {
	p, err := s.db.Plan.Get(ctx, planID)
	if ent.IsNotFound(err) {
		return errPlanNotFound
	}
	if err != nil {
		return err
	}
	if !p.Active || !p.Purchasable {
		return errNotForSale
	}
	// The answer below tells whether somebody has the address, so it is only for what is on sale.
	switch host, err := s.host(ctx, p.Domain); {
	case errors.Is(err, ErrNotFound):
		return errNotConfigured
	case err != nil:
		return err
	case host.Status != hosteddomain.StatusEnabled:
		return errNotForSale
	}
	_, err = s.dir.GetUser(ctx, provider.Account{Email: local + "@" + p.Domain})
	switch {
	case err == nil:
		return errAddressInUse
	case errors.Is(err, provider.ErrNotFound):
		return nil
	}
	return ProviderError(err)
}

func (s *Service) registerPurchase(ctx context.Context, tx *ent.Tx, a Actor, id string, in PurchaseInput) error {
	p, err := tx.Plan.Query().Where(plan.ID(in.PlanID)).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return errPlanNotFound
	}
	if err != nil {
		return err
	}
	if p.Kind != plan.KindMailbox || !p.Active || !p.Purchasable {
		return errNotForSale
	}
	amount := p.PriceMinor * int64(in.Years)
	if amount != in.ExpectedAmount {
		return errPriceChanged
	}
	host, err := lockOpenHost(ctx, tx, p.Domain)
	if errors.Is(err, errHostDisabled) {
		return errNotForSale
	}
	if err != nil {
		return err
	}
	// Reservations that have ended make way now, not only when the sweeper comes by.
	now := s.time()
	ended, err := tx.Purchase.Query().Where(purchase.StatusEQ(purchase.StatusAwaitingPayment), purchase.ReservedUntilLTE(now),
		purchase.Or(purchase.UserID(a.ID), purchase.And(purchase.Domain(p.Domain), purchase.LocalPart(in.LocalPart)))).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, e := range ended {
		if err = s.endUnpaid(ctx, tx, system, e, reasonExpired); err != nil {
			return err
		}
	}
	if open, err := tx.Purchase.Query().Where(purchase.UserID(a.ID), purchase.KindEQ(purchase.KindNew), purchase.StatusEQ(purchase.StatusAwaitingPayment)).Exist(ctx); err != nil {
		return err
	} else if open {
		return errPurchasePending
	}
	if err = s.addressFree(ctx, tx, in.LocalPart, p.Domain, ""); err != nil {
		return err
	}
	if err = s.room(ctx, tx, host, ""); err != nil {
		return err
	}
	return s.savePurchase(ctx, tx, a, tx.Purchase.Create().SetID(id).SetKind(purchase.KindNew).SetLocalPart(in.LocalPart).SetDomain(p.Domain), p, in.Years, amount)
}

func (s *Service) registerRenewal(ctx context.Context, tx *ent.Tx, a Actor, id string, in PurchaseInput) error {
	m, o, err := lockMailbox(ctx, tx, in.MailboxID)
	if err != nil {
		return err
	}
	if m.UserID == nil || *m.UserID != a.ID || m.Status == mailbox.StatusDeleted {
		return ErrNotFound
	}
	if err = s.renewable(m, o); err != nil {
		return err
	}
	p, err := tx.Plan.Query().Where(plan.ID(o.PlanID)).ForShare().Only(ctx)
	if err != nil {
		return err
	}
	if !p.Renewable || p.Kind != plan.KindMailbox {
		return errNotRenewable
	}
	amount := p.PriceMinor * int64(in.Years)
	if amount != in.ExpectedAmount {
		return errPriceChanged
	}
	now := s.time()
	if addYears(later(o.ExpiresAt, now), in.Years).After(now.Add(maxTerm)) {
		return errTermTooLong
	}
	open, err := tx.Purchase.Query().Where(waitingRenewal(o.ID)...).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, e := range open {
		if e.ReservedUntil.After(now) {
			return errPurchasePending
		}
		if err = s.endUnpaid(ctx, tx, system, e, reasonExpired); err != nil {
			return err
		}
	}
	local := m.Email[:len(m.Email)-len(m.Domain)-1]
	return s.savePurchase(ctx, tx, a, tx.Purchase.Create().SetID(id).SetKind(purchase.KindRenew).SetOrderID(o.ID).SetLocalPart(local).SetDomain(m.Domain), p, in.Years, amount)
}

func (s *Service) savePurchase(ctx context.Context, tx *ent.Tx, a Actor, c *ent.PurchaseCreate, p *ent.Plan, years int, amount int64) error {
	now := s.time()
	made, err := c.SetUserID(a.ID).SetPlanID(p.ID).SetYears(years).SetAmountMinor(amount).SetCurrency(p.Currency).
		SetReservedUntil(now.Add(ReservationTime)).SetCreatedAt(now).Save(ctx)
	if ent.IsConstraintError(err) { // the same user, at the same moment, on another domain
		return errPurchasePending
	}
	if err != nil {
		return err
	}
	return writeAudit(ctx, tx.AuditLog, now, a, "purchase.create", purchaseTarget(made.ID), "ok")
}

// endUnpaid closes a purchase nobody has paid for, which frees what it held. The caller holds its lock.
func (s *Service) endUnpaid(ctx context.Context, tx *ent.Tx, a Actor, p *ent.Purchase, reason string) error {
	if err := tx.Purchase.UpdateOneID(p.ID).SetStatus(purchase.StatusClosed).SetReasonCode(reason).AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	return writeAudit(ctx, tx.AuditLog, s.time(), a, "purchase.close", purchaseTarget(p.ID), reason)
}

func lockPurchase(ctx context.Context, tx *ent.Tx, id string) (*ent.Purchase, error) {
	return tx.Purchase.Query().Where(purchase.ID(id)).ForUpdate().Only(ctx)
}

// CloseUnpaid ends the reservations whose time is over. A payment that arrives later is still taken
// care of: it gets the place if it is free, and its money back otherwise.
func (s *Service) CloseUnpaid(ctx context.Context) (int, error) {
	ids, err := s.db.Purchase.Query().Where(purchase.StatusEQ(purchase.StatusAwaitingPayment), purchase.ReservedUntilLTE(s.time())).
		Order(ent.Asc(purchase.FieldReservedUntil)).Limit(sweepBatch).IDs(ctx)
	if err != nil {
		return 0, err
	}
	for i, id := range ids {
		err = s.tx(ctx, func(tx *ent.Tx) error {
			p, err := lockPurchase(ctx, tx, id)
			if err != nil || p.Status != purchase.StatusAwaitingPayment {
				return err
			}
			return s.endUnpaid(ctx, tx, system, p, reasonExpired)
		})
		if err != nil {
			return i, err
		}
	}
	return len(ids), nil
}

func withPurchaseDetails(q *ent.PurchaseQuery) *ent.PurchaseQuery {
	return q.WithPlan().WithOrder(func(q *ent.OrderQuery) {
		q.WithMailboxes(func(q *ent.MailboxQuery) { q.WithOrder().WithOwnDomain() })
	})
}

// OwnedPurchase returns a purchase of the user with plan, order and mailbox. Somebody else's is
// ErrNotFound like one that never existed.
func (s *Service) OwnedPurchase(ctx context.Context, userID, id string) (*ent.Purchase, error) {
	if userID == "" || !validID(id) {
		return nil, ErrNotFound
	}
	p, err := withPurchaseDetails(s.db.Purchase.Query().Where(purchase.ID(id), purchase.UserID(userID))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	return p, err
}

// ListPurchases lists the purchases of a user, newest first.
func (s *Service) ListPurchases(ctx context.Context, userID string, size int32, token string) ([]*ent.Purchase, string, error) {
	q := s.db.Purchase.Query().Where(purchase.UserID(userID))
	if token != "" {
		at, id, err := keyset.Parse(token)
		if err != nil {
			return nil, "", err
		}
		q = q.Where(keyset.Older(at, id))
	}
	n := keyset.Size(size)
	list, err := withPurchaseDetails(q).Order(ent.Desc(purchase.FieldCreatedAt), ent.Desc(purchase.FieldID)).Limit(n + 1).All(ctx)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(list) > n {
		list = list[:n]
		next = keyset.Cursor(list[n-1].CreatedAt, list[n-1].ID)
	}
	return list, next, nil
}

// CancelPurchase releases an unpaid purchase of the user. A purchase in any other state is left as
// it is.
func (s *Service) CancelPurchase(ctx context.Context, userID, id string) error {
	if _, err := s.OwnedPurchase(ctx, userID, id); err != nil {
		return err
	}
	return s.tx(ctx, func(tx *ent.Tx) error {
		p, err := lockPurchase(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.UserID == nil || *p.UserID != userID {
			return ErrNotFound
		}
		if p.Status != purchase.StatusAwaitingPayment {
			return nil
		}
		return s.endUnpaid(ctx, tx, User(userID), p, reasonCancelled)
	})
}
