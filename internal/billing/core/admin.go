package core

import (
	"context"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/auditlog"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/predicate"
	"github.com/kongken/mono/internal/billing/ent/refund"
	"github.com/kongken/mono/internal/billing/ent/settlement"
	"github.com/kongken/mono/internal/platform/keyset"
)

// What an administrator has to look at.
const (
	// AttentionMismatch: Stripe's answer does not match the payment.
	AttentionMismatch = "provider_mismatch"
	// AttentionUnreachable: Stripe could not be asked several times in a row.
	AttentionUnreachable = "provider_unreachable"
	AttentionDispute     = "disputed"
	AttentionPartial     = "partial_refund"
	// AttentionRefundFailed: the money was not sent back; what was bought may already be taken back.
	AttentionRefundFailed = "refund_failed"
	// AttentionRejected: the product did not recognize the payment.
	AttentionRejected = "delivery_mismatch"
	// AttentionOverdue: the product has not taken a result for a while.
	AttentionOverdue = "delivery_overdue"
)

// Attention lists the open problems of a payment loaded with its refunds and settlements.
// needsAttention selects the same payments in the database.
func Attention(p *ent.Payment, now time.Time) []string {
	var out []string
	if p.LastErrorCode == codeMismatch {
		out = append(out, AttentionMismatch)
	}
	if p.CheckAttempts >= unreachableAfter {
		out = append(out, AttentionUnreachable)
	}
	if openDispute(p.DisputeStatus) {
		out = append(out, AttentionDispute)
	}
	if p.RefundedMinor > 0 && p.RefundedMinor < p.AmountMinor {
		out = append(out, AttentionPartial)
	}
	failed, active := false, false
	for _, r := range p.Edges.Refunds {
		failed = failed || r.Status == refund.StatusFailed
		active = active || r.Status != refund.StatusFailed
	}
	if failed && !active {
		out = append(out, AttentionRefundFailed)
	}
	mismatch, overdue := false, false
	for _, r := range p.Edges.Settlements {
		if r.AckedAt != nil {
			continue
		}
		if r.Result == string(Mismatch) {
			mismatch = true
		} else if r.CreatedAt.Before(now.Add(-overdueAfter)) {
			overdue = true
		}
	}
	if mismatch {
		out = append(out, AttentionRejected)
	}
	if overdue {
		out = append(out, AttentionOverdue)
	}
	return out
}

func needsAttention(now time.Time) predicate.Payment {
	return payment.Or(
		payment.LastErrorCode(codeMismatch),
		payment.CheckAttemptsGTE(unreachableAfter),
		payment.DisputeStatusNotIn(settledDisputes...),
		payment.And(payment.RefundedMinorGT(0), func(s *sql.Selector) {
			s.Where(sql.ColumnsLT(s.C(payment.FieldRefundedMinor), s.C(payment.FieldAmountMinor)))
		}),
		refundFailed(),
		payment.HasSettlementsWith(settlement.AckedAtIsNil(), settlement.Or(settlement.Result(string(Mismatch)), settlement.CreatedAtLT(now.Add(-overdueAfter)))),
	)
}

// PaymentFilter narrows ListPayments.
type PaymentFilter struct {
	Query          string
	Status         payment.Status
	NeedsAttention bool
	PageSize       int32
	PageToken      string
}

func withDetails(q *ent.PaymentQuery) *ent.PaymentQuery {
	return q.WithRefunds(func(q *ent.RefundQuery) { q.Order(ent.Desc(refund.FieldCreatedAt), ent.Desc(refund.FieldID)) }).
		WithSettlements(func(q *ent.SettlementQuery) {
			q.Order(ent.Asc(settlement.FieldCreatedAt), ent.Asc(settlement.FieldID))
		})
}

// ListPayments lists payments for administrators, newest first, with refunds and settlements.
func (s *Service) ListPayments(ctx context.Context, f PaymentFilter) ([]*ent.Payment, string, error) {
	var where []predicate.Payment
	if q := strings.TrimSpace(f.Query); q != "" {
		where = append(where, payment.Or(payment.ID(q), payment.Reference(q), payment.UserID(q), payment.ProviderSessionID(q), payment.ProviderPaymentID(q)))
	}
	if f.Status != "" {
		where = append(where, payment.StatusEQ(f.Status))
	}
	if f.NeedsAttention {
		where = append(where, needsAttention(s.time()))
	}
	if f.PageToken != "" {
		at, id, err := keyset.Parse(f.PageToken)
		if err != nil {
			return nil, "", err
		}
		where = append(where, keyset.Older(at, id))
	}
	size := keyset.Size(f.PageSize)
	list, err := withDetails(s.db.Payment.Query().Where(where...)).Order(ent.Desc(payment.FieldCreatedAt), ent.Desc(payment.FieldID)).Limit(size + 1).All(ctx)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(list) > size {
		list = list[:size]
		next = keyset.Cursor(list[size-1].CreatedAt, list[size-1].ID)
	}
	return list, next, nil
}

// Payment returns one payment with refunds and settlements, for administrators.
func (s *Service) Payment(ctx context.Context, id string) (*ent.Payment, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	p, err := withDetails(s.db.Payment.Query().Where(payment.ID(id))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	return p, err
}

// AuditFilter narrows ListAudit.
type AuditFilter struct {
	Target    string
	Action    string
	PageSize  int32
	PageToken string
}

func (s *Service) ListAudit(ctx context.Context, f AuditFilter) ([]*ent.AuditLog, string, error) {
	var where []predicate.AuditLog
	if f.Target != "" {
		where = append(where, auditlog.Target(f.Target))
	}
	if f.Action != "" {
		where = append(where, auditlog.Action(f.Action))
	}
	if f.PageToken != "" {
		at, id, err := keyset.Parse(f.PageToken)
		if err != nil {
			return nil, "", err
		}
		where = append(where, keyset.Older(at, id))
	}
	size := keyset.Size(f.PageSize)
	list, err := s.db.AuditLog.Query().Where(where...).Order(ent.Desc(auditlog.FieldCreatedAt), ent.Desc(auditlog.FieldID)).Limit(size + 1).All(ctx)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(list) > size {
		list = list[:size]
		next = keyset.Cursor(list[size-1].CreatedAt, list[size-1].ID)
	}
	return list, next, nil
}
