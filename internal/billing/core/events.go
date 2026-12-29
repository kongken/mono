package core

import (
	"context"
	"errors"
	"log/slog"

	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/predicate"
	"github.com/kongken/mono/internal/billing/ent/providerevent"
	"github.com/kongken/mono/internal/billing/provider"
)

// Ingest takes a webhook: it checks the signature, remembers the event and asks for the payment to
// be checked now. It does not act on the content, so events may repeat and arrive in any order. An
// error means the event was not stored and Stripe should send it again; a refusal writes nothing.
func (s *Service) Ingest(ctx context.Context, payload []byte, signature string) error {
	ev, err := s.pay.Event(payload, signature, s.now())
	switch {
	case errors.Is(err, provider.ErrSignature):
		return invalid("invalid_signature", "the webhook signature is not valid")
	case err != nil:
		return invalid("invalid_payload", "the webhook cannot be read")
	case ev.Livemode != s.live:
		slog.Error("billing: ALERT a webhook of the other mode was refused; check the webhook endpoint", "type", ev.Type)
		return invalid("livemode_mismatch", "the webhook belongs to the other mode")
	}
	var match predicate.Payment
	switch {
	case ev.SessionID != "" && validID(ev.PaymentID):
		match = payment.Or(payment.ProviderSessionID(ev.SessionID), payment.ID(ev.PaymentID))
	case ev.SessionID != "":
		match = payment.ProviderSessionID(ev.SessionID)
	case ev.ProviderPaymentID != "":
		// A refund or dispute that overtakes the payment's own event finds nothing here; both are
		// looked up as well when the payment is found to be paid.
		match = payment.ProviderPaymentID(ev.ProviderPaymentID)
	default:
		return nil
	}
	p, err := s.db.Payment.Query().Where(match).First(ctx)
	if ent.IsNotFound(err) {
		return nil // of something else in the same Stripe account
	}
	if err != nil {
		return err
	}
	if seen, err := s.db.ProviderEvent.Query().Where(providerevent.ID(ev.ID)).Exist(ctx); err != nil || seen {
		return err
	}
	err = s.tx(ctx, func(tx *ent.Tx) error {
		p, err := lockPayment(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		if err = tx.ProviderEvent.Create().SetID(ev.ID).SetType(ev.Type).SetPaymentID(p.ID).SetCreatedAt(s.time()).Exec(ctx); err != nil {
			return err
		}
		u := tx.Payment.UpdateOneID(p.ID).SetNextCheckAt(s.time())
		if p.ProviderSessionID == "" && ev.SessionID != "" {
			// The answer that carried the page's ID was lost; the signed event names it.
			u.SetProviderSessionID(ev.SessionID)
		}
		s.wakeAfter(tx)
		return u.Exec(ctx)
	})
	if ent.IsConstraintError(err) {
		return nil // the same event was stored at this moment
	}
	return err
}
