package core

import (
	"context"
	"log/slog"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/predicate"
	"github.com/kongken/mono/internal/billing/ent/refund"
	"github.com/kongken/mono/internal/billing/ent/settlement"
)

const (
	// settlementLease is how long a claimed result belongs to its claimer.
	settlementLease = 2 * time.Minute
	maxClaim        = 50
	// overdueAfter is when a result the product has not taken needs an administrator.
	overdueAfter = 15 * time.Minute
)

// Outcome is what a product did with a result.
type Outcome string

const (
	Delivered Outcome = "delivered"
	// Rejected: what was paid for cannot be delivered; the payment is refunded in full.
	Rejected Outcome = "rejected"
	// Deferred: not final yet.
	Deferred Outcome = "deferred"
	// Mismatch: amount, currency or reference are wrong. It waits for an administrator.
	Mismatch Outcome = "mismatch"
	// superseded: the payment was refunded before the product had taken it.
	superseded = "superseded"
)

// settle queues a result for the product in the transaction that decided it. Each kind exists once
// per payment.
func (s *Service) settle(ctx context.Context, tx *ent.Tx, paymentID string, kind settlement.Kind) error {
	now := s.time()
	return tx.Settlement.Create().SetPaymentID(paymentID).SetKind(kind).SetNextRunAt(now).SetCreatedAt(now).
		OnConflictColumns(settlement.FieldPaymentID, settlement.FieldKind).Ignore().Exec(ctx)
}

// ClaimSettlements leases the due results of the given products, oldest first.
func (s *Service) ClaimSettlements(ctx context.Context, products []string, limit int) ([]*ent.Settlement, error) {
	if len(products) == 0 {
		return nil, invalid("invalid_product", "name the products to deliver to")
	}
	if limit <= 0 || limit > maxClaim {
		limit = maxClaim
	}
	var ids []string
	err := s.tx(ctx, func(tx *ent.Tx) error {
		now := s.time()
		list, err := tx.Settlement.Query().Where(settlement.AckedAtIsNil(), settlement.NextRunAtLTE(now),
			settlement.Or(settlement.LeaseUntilIsNil(), settlement.LeaseUntilLT(now)), settlement.HasPaymentWith(payment.ProductIn(products...))).
			Order(ent.Asc(settlement.FieldNextRunAt)).Limit(limit).ForUpdate(sql.WithLockAction(sql.SkipLocked)).All(ctx)
		if err != nil || len(list) == 0 {
			return err
		}
		for _, r := range list {
			ids = append(ids, r.ID)
		}
		return tx.Settlement.Update().Where(settlement.IDIn(ids...)).SetLeaseUntil(now.Add(settlementLease)).AddAttempts(1).Exec(ctx)
	})
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return s.db.Settlement.Query().Where(settlement.IDIn(ids...)).WithPayment().Order(ent.Asc(settlement.FieldCreatedAt), ent.Asc(settlement.FieldID)).All(ctx)
}

// AckSettlement records what the product did. A rejected payment gets its refund in the same
// transaction, so there is no moment at which the money is kept without anybody owing it back.
// Repeating an answer changes nothing.
func (s *Service) AckSettlement(ctx context.Context, id string, outcome Outcome, reason string) error {
	if !validID(id) {
		return ErrNotFound
	}
	found, err := s.db.Settlement.Get(ctx, id)
	if ent.IsNotFound(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *ent.Tx) error {
		p, err := lockPayment(ctx, tx, found.PaymentID)
		if err != nil {
			return err
		}
		r, err := tx.Settlement.Query().Where(settlement.ID(id)).ForUpdate().Only(ctx)
		if err != nil || r.AckedAt != nil {
			return err
		}
		now := s.time()
		if reason != "" {
			reason = cleanCode(reason, "unknown")
		}
		u := tx.Settlement.UpdateOneID(id).SetResult(string(outcome)).SetReason(reason).ClearLeaseUntil()
		switch outcome {
		case Delivered:
			u.SetAckedAt(now).ClearNextRunAt()
		case Rejected:
			if r.Kind != settlement.KindPaid {
				return invalid("invalid_outcome", "only a payment can be rejected")
			}
			u.SetAckedAt(now).ClearNextRunAt()
			if err = s.requestRefund(ctx, tx, p, system, cleanCode(reason, "rejected"), ""); err != nil {
				return err
			}
			if err = writeAudit(ctx, tx.AuditLog, now, system, "payment.rejected", paymentTarget(p.ID), cleanCode(reason, "rejected")); err != nil {
				return err
			}
		case Deferred:
			u.SetNextRunAt(now.Add(settlementBackoff(r.Attempts)))
			if now.Sub(r.CreatedAt) > overdueAfter {
				slog.Error("billing: ALERT a result is not delivered", "settlement", id, "payment", p.ID, "kind", r.Kind, "attempts", r.Attempts, "reason", reason)
			}
		case Mismatch:
			u.ClearNextRunAt()
			slog.Error("billing: ALERT the product does not recognize the payment; it waits for an administrator", "settlement", id, "payment", p.ID, "reason", reason)
			if err = writeAudit(ctx, tx.AuditLog, now, system, "payment.mismatch", paymentTarget(p.ID), cleanCode(reason, "mismatch")); err != nil {
				return err
			}
		default:
			return invalid("invalid_outcome", "the outcome is required")
		}
		return u.Exec(ctx)
	})
}

func settlementBackoff(attempts int) time.Duration {
	return min(5*time.Second<<min(max(attempts-1, 0), 10), maxBackoff)
}

// supersede drops the undelivered "paid" result of a payment that is being refunded: the product
// only has to learn about the refund.
func (s *Service) supersede(ctx context.Context, tx *ent.Tx, paymentID string) error {
	return tx.Settlement.Update().Where(settlement.PaymentID(paymentID), settlement.KindEQ(settlement.KindPaid), settlement.AckedAtIsNil()).
		SetResult(superseded).SetAckedAt(s.time()).ClearNextRunAt().ClearLeaseUntil().Exec(ctx)
}

// RetrySettlement puts a result back to the front of the queue.
func (s *Service) RetrySettlement(ctx context.Context, a Actor, id string) (string, error) {
	paymentID := ""
	err := s.tx(ctx, func(tx *ent.Tx) error {
		if !validID(id) {
			return ErrNotFound
		}
		r, err := tx.Settlement.Query().Where(settlement.ID(id)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		paymentID = r.PaymentID
		if r.AckedAt != nil {
			return refuseSettled
		}
		if err = tx.Settlement.UpdateOneID(id).SetNextRunAt(s.time()).Exec(ctx); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), a, "settlement.retry", settlementTarget(id), "ok")
	})
	if err != nil {
		target := ""
		if validID(id) {
			target = settlementTarget(id)
		}
		return "", s.refused(ctx, a, "settlement.retry", target, err)
	}
	return paymentID, nil
}

// reportOverdue raises the alert for results nobody has taken, also when nobody asks for them.
func (s *Service) reportOverdue(ctx context.Context) error {
	now := s.time()
	if now.Sub(s.overdueLogged) < overdueAfter {
		return nil
	}
	n, err := s.db.Settlement.Query().Where(settlement.AckedAtIsNil(), settlement.CreatedAtLT(now.Add(-overdueAfter))).Count(ctx)
	if err != nil {
		return err
	}
	failed, err := s.db.Payment.Query().Where(refundFailed()).Count(ctx)
	if err != nil {
		return err
	}
	if n > 0 || failed > 0 {
		s.overdueLogged = now
		slog.Error("billing: ALERT payments wait for an administrator", "undelivered", n, "failed_refunds", failed)
	}
	return nil
}

// refundFailed selects payments whose refund failed and was not replaced by another one.
func refundFailed() predicate.Payment {
	return payment.And(payment.HasRefundsWith(refund.StatusEQ(refund.StatusFailed)), payment.Not(payment.HasRefundsWith(refund.StatusNEQ(refund.StatusFailed))))
}
