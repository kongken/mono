package core

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/purchase"
)

// SettlementKind is what became of a payment.
type SettlementKind string

const (
	PaymentPaid     SettlementKind = "paid"
	PaymentClosed   SettlementKind = "closed"
	PaymentRefunded SettlementKind = "refunded"
)

// Settlement is the result of the payment of a purchase.
type Settlement struct {
	PurchaseID  string
	PaymentID   string
	Kind        SettlementKind
	AmountMinor int64
	Currency    string
	// PayerGone: the account that paid is closed or being closed.
	PayerGone bool
}

// Outcome is what was done about a settlement.
type Outcome string

const (
	// Delivered: nothing is left to do.
	Delivered Outcome = "delivered"
	// Rejected: it was paid but cannot be delivered; the money has to go back in full.
	Rejected Outcome = "rejected"
	// Deferred: the mailbox is still being made; it may yet turn out to be impossible.
	Deferred Outcome = "deferred"
	// Mismatch: the payment does not belong to the purchase. Nothing was done.
	Mismatch Outcome = "mismatch"
)

// SettlePurchase applies the result of a payment. Results can be repeated and come in any order: the
// lock and the state of the purchase make sure that it is delivered at most once, and never after
// its refund.
func (s *Service) SettlePurchase(ctx context.Context, in Settlement) (Outcome, string, error) {
	mismatch := func(reason string) (Outcome, string, error) {
		if in.Kind == PaymentClosed || in.Kind == PaymentRefunded {
			// The money never came or is gone again, and nothing was given for this payment.
			return Delivered, "", nil
		}
		slog.Error("mail: ALERT a payment does not match its purchase; nothing was delivered", "purchase", in.PurchaseID, "payment", in.PaymentID, "reason", reason)
		return Mismatch, reason, nil
	}
	if !validID(in.PurchaseID) || !validID(in.PaymentID) {
		return mismatch("purchase_not_found")
	}
	found, err := s.db.Purchase.Get(ctx, in.PurchaseID)
	if ent.IsNotFound(err) {
		return mismatch("purchase_not_found")
	}
	if err != nil {
		return "", "", err
	}
	if found.PaymentID != "" && found.PaymentID != in.PaymentID {
		return mismatch("payment_mismatch")
	}
	// Only a payment that arrived is held against the amount: one that was closed or refunded over
	// another amount still ends the purchase it was made for.
	if in.Kind != PaymentClosed && in.Kind != PaymentRefunded && (found.AmountMinor != in.AmountMinor || found.Currency != in.Currency) {
		return mismatch("amount_mismatch")
	}
	outcome, reason := Delivered, ""
	err = s.tx(ctx, func(tx *ent.Tx) error {
		p, o, err := s.lockForSettling(ctx, tx, found, in.Kind)
		if err != nil {
			return err
		}
		if p.PaymentID == "" {
			if err = tx.Purchase.UpdateOneID(p.ID).SetPaymentID(in.PaymentID).Exec(ctx); err != nil {
				return err
			}
		}
		switch in.Kind {
		case PaymentPaid:
			outcome, reason, err = s.deliver(ctx, tx, p, o, in.PayerGone)
		case PaymentClosed:
			if p.Status == purchase.StatusAwaitingPayment {
				err = s.endUnpaid(ctx, tx, system, p, reasonExpired)
			}
		case PaymentRefunded:
			err = s.takeBack(ctx, tx, p, o)
		default:
			err = invalid("invalid_settlement_kind", "the kind of the settlement is required")
		}
		return err
	})
	if err != nil {
		return "", "", err
	}
	return outcome, reason, nil
}

// lockForSettling takes the locks in the order everything else takes them: the domain, the order,
// then the purchase. The order is nil while there is none.
func (s *Service) lockForSettling(ctx context.Context, tx *ent.Tx, p *ent.Purchase, kind SettlementKind) (*ent.Purchase, *ent.Order, error) {
	if p.Kind == purchase.KindNew && kind == PaymentPaid {
		// A domain that was removed is refused later, with the purchase in hand.
		if _, err := lockHost(ctx, tx, p.Domain); err != nil && !errors.Is(err, errNotConfigured) {
			return nil, nil, err
		}
	}
	// A purchase gets its order under the lock of the domain, so read it again now.
	cur, err := tx.Purchase.Get(ctx, p.ID)
	if err != nil {
		return nil, nil, err
	}
	var o *ent.Order
	if cur.OrderID != nil {
		if o, err = tx.Order.Query().Where(order.ID(*cur.OrderID)).ForUpdate().Only(ctx); err != nil {
			return nil, nil, err
		}
	}
	locked, err := lockPurchase(ctx, tx, p.ID)
	if err != nil {
		return nil, nil, err
	}
	if (locked.OrderID == nil) != (o == nil) {
		return nil, nil, errors.New("the purchase was delivered at this moment; try again")
	}
	return locked, o, nil
}

// deliver turns a paid purchase into an order, or more years of one.
func (s *Service) deliver(ctx context.Context, tx *ent.Tx, p *ent.Purchase, o *ent.Order, payerGone bool) (Outcome, string, error) {
	switch p.Status {
	case purchase.StatusRefunded:
		return Delivered, "", nil
	case purchase.StatusRejected:
		return Rejected, p.ReasonCode, nil
	case purchase.StatusFulfilled:
		return s.progress(ctx, tx, p)
	}
	// Unpaid until now, or closed because its reservation had ended.
	var err error
	switch {
	case p.UserID == nil || payerGone:
		return s.reject(ctx, tx, p, reasonClosed)
	case p.Kind == purchase.KindNew:
		err = s.deliverNew(ctx, tx, p)
	default:
		err = s.deliverRenewal(ctx, tx, p, o)
	}
	var refusal *Error
	if errors.As(err, &refusal) {
		return s.reject(ctx, tx, p, refusal.Reason)
	}
	if err != nil {
		return "", "", err
	}
	if p.Kind == purchase.KindNew {
		return Deferred, "provisioning", nil
	}
	return Delivered, "", nil
}

// progress reports how far a delivered purchase is. A new mailbox is settled only when its account
// exists: until then the address can still turn out to be taken, and the money has to go back.
func (s *Service) progress(ctx context.Context, tx *ent.Tx, p *ent.Purchase) (Outcome, string, error) {
	if p.Kind == purchase.KindRenew {
		return Delivered, "", nil
	}
	m, err := tx.Mailbox.Query().Where(mailbox.OrderID(*p.OrderID)).Only(ctx)
	if err != nil {
		return "", "", err
	}
	switch m.Status {
	case mailbox.StatusProvisioning:
		return Deferred, "provisioning", nil
	case mailbox.StatusFailed:
		return Deferred, "provisioning_failed", nil
	}
	return Delivered, "", nil
}

func (s *Service) reject(ctx context.Context, tx *ent.Tx, p *ent.Purchase, reason string) (Outcome, string, error) {
	slog.Warn("mail: a paid purchase cannot be delivered; it is refunded", "purchase", p.ID, "reason", reason)
	if err := tx.Purchase.UpdateOneID(p.ID).SetStatus(purchase.StatusRejected).SetReasonCode(reason).AddRevision(1).Exec(ctx); err != nil {
		return "", "", err
	}
	return Rejected, reason, writeAudit(ctx, tx.AuditLog, s.time(), system, "purchase.reject", purchaseTarget(p.ID), reason)
}

// deliverNew makes the order and the mailbox of a new purchase. While the purchase still holds its
// place nothing can be in the way, not even a domain that was disabled or made smaller meanwhile;
// afterwards it needs a free one like everybody else. It changes nothing when it refuses. The caller
// holds the lock of the domain.
func (s *Service) deliverNew(ctx context.Context, tx *ent.Tx, p *ent.Purchase) error {
	now := s.time()
	lock, held := lockHost, p.Status == purchase.StatusAwaitingPayment && p.ReservedUntil.After(now)
	if !held {
		lock = lockOpenHost
	}
	host, err := lock(ctx, tx, p.Domain)
	if err != nil {
		return err
	}
	if !held {
		if err = s.room(ctx, tx, host, p.ID); err != nil {
			return err
		}
	}
	if err = s.addressFree(ctx, tx, p.LocalPart, p.Domain, p.ID); err != nil {
		return err
	}
	pl, err := tx.Plan.Get(ctx, p.PlanID)
	if err != nil {
		return err
	}
	orderID, mailboxID, ends := newID(), newID(), addYears(now, p.Years)
	if err = createOrder(ctx, tx, orderID, *p.UserID, pl, p.AmountMinor/int64(p.Years), now, ends); err != nil {
		return err
	}
	if err = s.registerMailbox(ctx, tx, newMailbox(tx, orderID, *p.UserID, p.LocalPart), mailboxID, p.LocalPart, p.Domain); err != nil {
		return err
	}
	return s.fulfil(ctx, tx, p, orderID, now, now, ends)
}

// deliverRenewal adds the years to the order and brings an expired mailbox back. The caller holds
// the lock of the order.
func (s *Service) deliverRenewal(ctx context.Context, tx *ent.Tx, p *ent.Purchase, o *ent.Order) error {
	m, err := tx.Mailbox.Query().Where(mailbox.OrderID(o.ID)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if err = s.renewable(m, o); err != nil {
		return err
	}
	now := s.time()
	starts := later(o.ExpiresAt, now)
	ends := addYears(starts, p.Years)
	if ends.After(now.Add(maxTerm)) {
		return errTermTooLong
	}
	if err = s.moveEnd(ctx, tx, o.ID, ends); err != nil {
		return err
	}
	return s.fulfil(ctx, tx, p, o.ID, now, starts, ends)
}

// fulfil records at now that p was delivered and which years it added.
func (s *Service) fulfil(ctx context.Context, tx *ent.Tx, p *ent.Purchase, orderID string, now, starts, ends time.Time) error {
	if err := tx.Purchase.UpdateOneID(p.ID).SetStatus(purchase.StatusFulfilled).SetReasonCode("").SetOrderID(orderID).SetFulfilledAt(now).
		SetPeriodStartsAt(starts).SetPeriodEndsAt(ends).AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	return writeAudit(ctx, tx.AuditLog, now, system, "purchase.fulfil", purchaseTarget(p.ID), "ok")
}

// undelivered is the purchase that led to an order whose mailbox never came into use, or nil when an
// administrator granted it. Its settlement is still open, so once the purchase is rejected billing
// hears about it and sends the money back. The caller holds the lock of the order.
func undelivered(ctx context.Context, tx *ent.Tx, orderID string) (*ent.Purchase, error) {
	p, err := tx.Purchase.Query().Where(purchase.OrderID(orderID), purchase.KindEQ(purchase.KindNew), purchase.StatusEQ(purchase.StatusFulfilled)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return p, err
}

// undeliverable ends what a paid purchase led to after its address turned out to be somebody
// else's: the mailbox and the order are cancelled and the purchase is rejected, so that the open
// settlement reports it and the money goes back. A mailbox an administrator granted has no
// purchase and just stays failed. The caller holds the locks of the order and the mailbox.
func (s *Service) undeliverable(ctx context.Context, tx *ent.Tx, o *ent.Order, mailboxID, reason string) error {
	p, err := undelivered(ctx, tx, o.ID)
	if err != nil || p == nil {
		return err
	}
	m, err := tx.Mailbox.Get(ctx, mailboxID)
	if err != nil || m.Status != mailbox.StatusFailed {
		return err
	}
	if err = s.cancelMailbox(ctx, tx, m); err != nil {
		return err
	}
	if err = cancelOwnOrder(ctx, tx, o); err != nil {
		return err
	}
	_, _, err = s.reject(ctx, tx, p, reason)
	return err
}

// takeBack ends what a refunded purchase had given. Refunding a new mailbox cancels it, and it is
// kept for the usual 30 days; refunding a renewal takes its years off the order. The caller holds
// the lock of the order.
func (s *Service) takeBack(ctx context.Context, tx *ent.Tx, p *ent.Purchase, o *ent.Order) error {
	if p.Status == purchase.StatusRefunded {
		return nil
	}
	if p.Status == purchase.StatusFulfilled {
		last, err := s.lastDelivered(ctx, tx.Purchase, o.ID)
		if err != nil {
			return err
		}
		if p.Kind == purchase.KindNew && last.ID == p.ID {
			err = s.endOrder(ctx, tx, o)
		} else {
			// Also for the first purchase of an order that was renewed meanwhile: the owner paid for
			// the rest and keeps it.
			err = s.shorten(ctx, tx, p, o)
		}
		if err != nil {
			return err
		}
	}
	if err := tx.Purchase.UpdateOneID(p.ID).SetStatus(purchase.StatusRefunded).AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	return writeAudit(ctx, tx.AuditLog, s.time(), system, "purchase.refunded", purchaseTarget(p.ID), "ok")
}

// lastDelivered is the most recent purchase of an order that is delivered and not refunded.
func (s *Service) lastDelivered(ctx context.Context, c *ent.PurchaseClient, orderID string) (*ent.Purchase, error) {
	return c.Query().Where(purchase.OrderID(orderID), purchase.StatusEQ(purchase.StatusFulfilled)).
		Order(ent.Desc(purchase.FieldFulfilledAt), ent.Desc(purchase.FieldCreatedAt)).First(ctx)
}

// endOrder cancels an order with its mailbox.
func (s *Service) endOrder(ctx context.Context, tx *ent.Tx, o *ent.Order) error {
	m, err := tx.Mailbox.Query().Where(mailbox.OrderID(o.ID)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if m.Status != mailbox.StatusCancelled && m.Status != mailbox.StatusDeleted {
		if err = s.cancelMailbox(ctx, tx, m); err != nil {
			return err
		}
		if err = writeAudit(ctx, tx.AuditLog, s.time(), system, "mailbox.refunded", mailboxTarget(m.ID), "ok"); err != nil {
			return err
		}
	}
	return cancelOwnOrder(ctx, tx, o)
}

// shorten takes the years of a purchase off its order. When the order still ends where the purchase
// put it, it goes back to where it was; otherwise the same number of calendar years is taken off. An
// order that has then ended stops at once.
func (s *Service) shorten(ctx context.Context, tx *ent.Tx, p *ent.Purchase, o *ent.Order) error {
	if o.Status == order.StatusCancelled {
		return nil
	}
	ends := addYears(o.ExpiresAt, -p.Years)
	if p.PeriodEndsAt != nil && p.PeriodStartsAt != nil && p.PeriodEndsAt.Equal(o.ExpiresAt) {
		ends = *p.PeriodStartsAt
	}
	ends = later(ends, o.StartsAt.Add(time.Microsecond)) // an order never ends before it starts
	if err := tx.Order.UpdateOneID(o.ID).SetExpiresAt(ends).AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	if err := writeAudit(ctx, tx.AuditLog, s.time(), system, "order.shorten", orderTarget(o.ID), "ok"); err != nil {
		return err
	}
	if ends.After(s.time()) {
		return nil
	}
	return s.expireOrder(ctx, tx, o)
}

// closePurchases is the part of closing an account that concerns purchases. What is unpaid ends and
// frees its place. What was paid but never came into use is rejected, so that the money goes back.
// Everything stays on record without the user. neverUsed are the orders whose mailbox was still being
// made; the caller holds the locks of the orders.
func (s *Service) closePurchases(ctx context.Context, tx *ent.Tx, userID string, neverUsed map[string]bool) error {
	list, err := tx.Purchase.Query().Where(purchase.UserID(userID)).Order(ent.Asc(purchase.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, p := range list {
		switch {
		case p.Status == purchase.StatusAwaitingPayment:
			err = s.endUnpaid(ctx, tx, system, p, reasonClosed)
		case p.Status == purchase.StatusFulfilled && p.Kind == purchase.KindNew && neverUsed[*p.OrderID]:
			_, _, err = s.reject(ctx, tx, p, reasonClosed)
		}
		if err != nil {
			return err
		}
	}
	return tx.Purchase.Update().Where(purchase.UserID(userID)).ClearUserID().AddRevision(1).Exec(ctx)
}

// refundWindow is how long after its delivery a new mailbox can be refunded as a matter of course.
const refundWindow = 7 * 24 * time.Hour

// RefundTerms is what the refund policy says about a purchase. The administrator decides; this only
// tells them where they stand.
type RefundTerms struct {
	Delivered bool
	Renewal   bool
	// Refundable is false for a delivered purchase that is not the latest one of its order: taking back
	// years in the middle would leave a later payment without what it paid for.
	Refundable   bool
	WithinPolicy bool
	PolicyEndsAt *time.Time
	MailboxID    string
}

// RefundTerms returns the terms of a purchase in any state. Seven days from the delivery for a new
// mailbox, until the new period begins for a renewal; one that never was delivered can always go back.
func (s *Service) RefundTerms(ctx context.Context, id string) (RefundTerms, error) {
	if !validID(id) {
		return RefundTerms{}, ErrNotFound
	}
	p, err := withPurchaseDetails(s.db.Purchase.Query().Where(purchase.ID(id))).Only(ctx)
	if ent.IsNotFound(err) {
		return RefundTerms{}, ErrNotFound
	}
	if err != nil {
		return RefundTerms{}, err
	}
	out := RefundTerms{Renewal: p.Kind == purchase.KindRenew, Refundable: true, WithinPolicy: true}
	if o := p.Edges.Order; o != nil {
		for _, m := range o.Edges.Mailboxes {
			out.MailboxID = m.ID
		}
	}
	if p.Status != purchase.StatusFulfilled {
		return out, nil
	}
	out.Delivered = true
	last, err := s.lastDelivered(ctx, s.db.Purchase, *p.OrderID)
	if err != nil {
		return RefundTerms{}, err
	}
	ends := p.FulfilledAt.Add(refundWindow)
	if out.Renewal {
		ends = *p.PeriodStartsAt
	}
	out.Refundable, out.PolicyEndsAt, out.WithinPolicy = last.ID == p.ID, &ends, s.time().Before(ends)
	return out, nil
}
