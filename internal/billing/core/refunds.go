package core

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/refund"
	"github.com/kongken/mono/internal/billing/ent/settlement"
	"github.com/kongken/mono/internal/billing/provider"
	"google.golang.org/grpc/codes"
)

const (
	reasonAdmin = "admin"
	// reasonExternal: refunded in the Stripe dashboard, not by this service.
	reasonExternal = "external"
	maxNote        = 500
)

var (
	errSettled       = refuse(codes.FailedPrecondition, "already_settled", "the product has already taken this result")
	errNotRefundable = refuse(codes.FailedPrecondition, "not_refundable", "only a paid payment can be refunded")
)

// activeRefund returns the refund of a payment that has not failed, or nil.
func activeRefund(ctx context.Context, tx *ent.Tx, paymentID string) (*ent.Refund, error) {
	r, err := tx.Refund.Query().Where(refund.PaymentID(paymentID), refund.StatusNEQ(refund.StatusFailed)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return r, err
}

// requestRefund registers the full refund of a payment unless one is there already. The caller holds
// the lock of the payment; the worker carries the refund out.
func (s *Service) requestRefund(ctx context.Context, tx *ent.Tx, p *ent.Payment, a Actor, reason, note string) error {
	if p.Status != payment.StatusPaid && p.Status != payment.StatusRefunded {
		return errNotRefundable
	}
	existing, err := activeRefund(ctx, tx, p.ID)
	if err != nil || existing != nil {
		return err
	}
	now := s.time()
	if err = tx.Refund.Create().SetPaymentID(p.ID).SetAmountMinor(p.AmountMinor).SetReasonCode(reason).SetNote(note).SetRequestedBy(a.ID).
		SetCreatedAt(now).Exec(ctx); err != nil {
		return err
	}
	s.wakeAfter(tx)
	return tx.Payment.UpdateOneID(p.ID).SetNextCheckAt(now).AddRevision(1).Exec(ctx)
}

// RefundPayment is an administrator's full refund. Clicking twice finds the first refund.
func (s *Service) RefundPayment(ctx context.Context, a Actor, id string, expected int64, note string) error {
	if !validID(id) {
		return s.refused(ctx, a, "payment.refund", "", ErrNotFound)
	}
	note = strings.TrimSpace(note)
	err := s.tx(ctx, func(tx *ent.Tx) error {
		if n := utf8.RuneCountInString(note); n < 1 || n > maxNote {
			return invalid("invalid_note", "say why, in 1-500 characters")
		}
		p, err := lockPayment(ctx, tx, id)
		if ent.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if existing, err := activeRefund(ctx, tx, id); err != nil || existing != nil {
			return err
		}
		if p.Revision != expected {
			return conflictAt(p.Revision)
		}
		if err = s.requestRefund(ctx, tx, p, a, reasonAdmin, note); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), a, "payment.refund", paymentTarget(id), "ok")
	})
	return s.refused(ctx, a, "payment.refund", paymentTarget(id), err)
}

// reconcile brings the refunds and the dispute of a paid payment to what Stripe reports, and
// submits a requested refund that Stripe does not know yet. It always looks before it creates, so
// neither a lost answer nor a refund made in the dashboard leads to a second one. Only the holder
// of the payment's lease runs it.
func (s *Service) reconcile(ctx context.Context, p *ent.Payment) error {
	list, err := s.pay.Refunds(ctx, p.ProviderPaymentID)
	if err != nil {
		return err
	}
	disputes, err := s.pay.Disputes(ctx, p.ProviderPaymentID)
	if err != nil {
		return err
	}
	var todo *ent.Refund
	err = s.tx(ctx, func(tx *ent.Tx) error {
		cur, err := lockPayment(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		if err = s.applyDisputes(ctx, tx, cur, disputes); err != nil {
			return err
		}
		if err = s.applyRefunds(ctx, tx, cur, list); err != nil {
			return err
		}
		if todo, err = activeRefund(ctx, tx, p.ID); err != nil {
			return err
		}
		if todo != nil && todo.Status != refund.StatusRequested {
			todo = nil
		}
		return nil
	})
	if err != nil || todo == nil {
		return err
	}
	made, err := s.pay.CreateRefund(ctx, provider.NewRefund{RefundID: todo.ID, ProviderPaymentID: p.ProviderPaymentID, AmountMinor: todo.AmountMinor})
	if errors.Is(err, provider.ErrAlreadyRefunded) {
		// Refunded elsewhere since the look: the next look finds it.
		return provider.ErrTemporary
	}
	if errors.Is(err, provider.ErrInvalid) || errors.Is(err, provider.ErrNotFound) {
		slog.Error("billing: ALERT the refund was refused; nothing was taken back from the user", "payment", p.ID, "refund", todo.ID, "error", err)
		return s.tx(ctx, func(tx *ent.Tx) error { return s.failRefund(ctx, tx, p.ID, todo, errorCode(err)) })
	}
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *ent.Tx) error {
		cur, err := lockPayment(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		return s.applyRefunds(ctx, tx, cur, append(list, made))
	})
}

func (s *Service) failRefund(ctx context.Context, tx *ent.Tx, paymentID string, r *ent.Refund, code string) error {
	if err := tx.Refund.UpdateOneID(r.ID).SetStatus(refund.StatusFailed).SetLastErrorCode(code).Exec(ctx); err != nil {
		return err
	}
	if err := tx.Payment.UpdateOneID(paymentID).AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	return writeAudit(ctx, tx.AuditLog, s.time(), system, "refund.failed", paymentTarget(paymentID), code)
}

var refundStatus = map[provider.RefundState]refund.Status{
	provider.RefundPending: refund.StatusSubmitted, provider.RefundSucceeded: refund.StatusSucceeded, provider.RefundFailed: refund.StatusFailed,
}

// applyRefunds records what Stripe reports about the refunds of a payment. Once Stripe has accepted
// the full amount the payment is refunded and the product is told to take back what was bought.
// The caller holds the lock of the payment.
func (s *Service) applyRefunds(ctx context.Context, tx *ent.Tx, p *ent.Payment, list []provider.Refund) error {
	own, err := tx.Refund.Query().Where(refund.PaymentID(p.ID)).All(ctx)
	if err != nil {
		return err
	}
	var total int64
	var latest *provider.Refund // the newest refund that has not failed
	for i, r := range list {
		if r.State != provider.RefundFailed {
			total += r.AmountMinor
			if latest == nil || r.CreatedAt.After(latest.CreatedAt) {
				latest = &list[i]
			}
		}
		for _, o := range own {
			if r.ID == "" || (r.RefundID != o.ID && r.ID != o.ProviderRefundID) {
				continue
			}
			if o, err = s.updateRefund(ctx, tx, p, o, r); err != nil {
				return err
			}
		}
	}
	total = min(total, p.AmountMinor)
	accepted := total == p.AmountMinor
	if accepted {
		active, err := activeRefund(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		switch {
		case active == nil:
			if err = tx.Refund.Create().SetPaymentID(p.ID).SetAmountMinor(p.AmountMinor).SetReasonCode(reasonExternal).SetStatus(refundStatus[latest.State]).
				SetProviderRefundID(latest.ID).SetCreatedAt(s.time()).Exec(ctx); err != nil {
				return err
			}
			slog.Warn("billing: a payment was refunded outside this service", "payment", p.ID)
			if err = writeAudit(ctx, tx.AuditLog, s.time(), system, "refund.external", paymentTarget(p.ID), "ok"); err != nil {
				return err
			}
		case active.Status == refund.StatusRequested:
			// Ours was requested, but the money already went back another way.
			if _, err = s.updateRefund(ctx, tx, p, active, *latest); err != nil {
				return err
			}
		}
	}
	if total != p.RefundedMinor {
		if err = tx.Payment.UpdateOneID(p.ID).SetRefundedMinor(total).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		if total > 0 && !accepted {
			slog.Error("billing: ALERT a payment was refunded in part; nothing was taken back", "payment", p.ID)
			if err = writeAudit(ctx, tx.AuditLog, s.time(), system, "refund.partial", paymentTarget(p.ID), "ok"); err != nil {
				return err
			}
		}
	}
	if !accepted || p.Status != payment.StatusPaid {
		return nil
	}
	if err = tx.Payment.UpdateOneID(p.ID).SetStatus(payment.StatusRefunded).AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	if err = s.supersede(ctx, tx, p.ID); err != nil {
		return err
	}
	if err = s.settle(ctx, tx, p.ID, settlement.KindRefunded); err != nil {
		return err
	}
	return writeAudit(ctx, tx.AuditLog, s.time(), system, "payment.refunded", paymentTarget(p.ID), "ok")
}

// updateRefund moves a refund to the state Stripe reports. A refund can fail weeks after it was
// accepted, when the bank sends the money back; the product does not get back what it returned.
func (s *Service) updateRefund(ctx context.Context, tx *ent.Tx, p *ent.Payment, o *ent.Refund, r provider.Refund) (*ent.Refund, error) {
	next := refundStatus[r.State]
	if o.Status == refund.StatusFailed || (next == o.Status && o.ProviderRefundID != "") || (next == refund.StatusSubmitted && o.Status == refund.StatusSucceeded) {
		return o, nil
	}
	if next == refund.StatusFailed {
		slog.Error("billing: ALERT a refund failed", "payment", p.ID, "refund", o.ID)
		if err := s.failRefund(ctx, tx, p.ID, o, "refund_failed"); err != nil {
			return nil, err
		}
		o.Status = refund.StatusFailed
		return o, tx.Refund.UpdateOneID(o.ID).SetProviderRefundID(r.ID).Exec(ctx)
	}
	return tx.Refund.UpdateOneID(o.ID).SetStatus(next).SetProviderRefundID(r.ID).SetLastErrorCode("").Save(ctx)
}

// settledDisputes are the states in which a dispute needs nobody: there is none, or it is over.
var settledDisputes = []string{"", "won", "lost", "warning_closed", "prevented"}

// openDispute reports whether a dispute still needs somebody.
func openDispute(status string) bool { return !slices.Contains(settledDisputes, status) }

// applyDisputes records the latest dispute. Nothing is taken from the user because of it.
func (s *Service) applyDisputes(ctx context.Context, tx *ent.Tx, p *ent.Payment, list []provider.Dispute) error {
	var latest *provider.Dispute
	for i, d := range list {
		if latest == nil || d.CreatedAt.After(latest.CreatedAt) {
			latest = &list[i]
		}
	}
	if latest == nil || latest.Status == p.DisputeStatus {
		return nil
	}
	if openDispute(latest.Status) {
		slog.Error("billing: ALERT a payment is disputed", "payment", p.ID, "status", latest.Status)
	}
	if err := tx.Payment.UpdateOneID(p.ID).SetDisputeStatus(latest.Status).AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	return writeAudit(ctx, tx.AuditLog, s.time(), system, "payment.dispute", paymentTarget(p.ID), latest.Status)
}
