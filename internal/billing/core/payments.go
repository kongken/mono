package core

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/auditlog"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/settlement"
	"github.com/kongken/mono/internal/billing/provider"
	"google.golang.org/grpc/codes"
)

// Currency is the only one this version takes.
const Currency = "USD"

// maxAmount is the largest amount Stripe takes in USD (eight digits).
const maxAmount = 99_999_999

// Why a payment was closed (close_reason).
const (
	closedExpired   = "expired"
	closedCancelled = "cancelled"
	closedAccount   = "account_closed"
	closedFailed    = "failed"
	// closedNotOpened: the checkout page was never handed out.
	closedNotOpened = "not_opened"
)

// codeMismatch: what Stripe reports does not belong to this payment.
const codeMismatch = "provider_mismatch"

var (
	productPattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	referencePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

// PaymentInput describes a payment to take.
type PaymentInput struct {
	Product     string
	Reference   string
	AmountMinor int64
	Currency    string
	Description string
	SuccessURL  string
	CancelURL   string
	// PayBy is the latest moment the checkout page may end.
	PayBy time.Time
}

func (in PaymentInput) check() error {
	switch {
	case !productPattern.MatchString(in.Product):
		return invalid("invalid_product", "the product name is not valid")
	case !referencePattern.MatchString(in.Reference):
		return invalid("invalid_reference", "the reference is not valid")
	case in.AmountMinor <= 0 || in.AmountMinor > maxAmount:
		return invalid("invalid_amount", "the amount is out of range")
	case in.Currency != Currency:
		return invalid("invalid_currency", "only USD is supported")
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(in.Description)); n < 1 || n > 80 {
		return invalid("invalid_description", "the description must be 1-80 characters")
	}
	for _, raw := range []string{in.SuccessURL, in.CancelURL} {
		if u, err := url.Parse(raw); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
			return invalid("invalid_return_url", "the return addresses must be absolute web addresses")
		}
	}
	return nil
}

func (s *Service) byReference(ctx context.Context, product, reference string) (*ent.Payment, error) {
	return s.db.Payment.Query().Where(payment.Product(product), payment.Reference(reference)).Only(ctx)
}

// Owned returns the user's payment of a reference. Somebody else's is ErrNotFound.
func (s *Service) Owned(ctx context.Context, userID, product, reference string) (*ent.Payment, error) {
	p, err := s.byReference(ctx, product, reference)
	if ent.IsNotFound(err) || (err == nil && (userID == "" || p.UserID == nil || *p.UserID != userID)) {
		return nil, ErrNotFound
	}
	return p, err
}

// lockPayment loads a payment for a change. Every change of a payment, its refunds and its
// settlements happens under this lock.
func lockPayment(ctx context.Context, tx *ent.Tx, id string) (*ent.Payment, error) {
	return tx.Payment.Query().Where(payment.ID(id)).ForUpdate().Only(ctx)
}

// CreatePayment registers the payment of a reference and opens its checkout page. The page's address
// is returned only while the payment can be paid.
func (s *Service) CreatePayment(ctx context.Context, userID string, in PaymentInput) (*ent.Payment, string, error) {
	if !validID(userID) {
		return nil, "", invalid("invalid_user_id", "user_id must be a UUID")
	}
	if err := in.check(); err != nil {
		return nil, "", err
	}
	p, err := s.byReference(ctx, in.Product, in.Reference)
	if ent.IsNotFound(err) {
		if p, err = s.register(ctx, userID, in); err != nil {
			return nil, "", err
		}
	}
	if err != nil {
		return nil, "", err
	}
	if p.UserID == nil || *p.UserID != userID {
		return nil, "", ErrNotFound
	}
	if p.AmountMinor != in.AmountMinor || p.Currency != in.Currency {
		return nil, "", refuse(codes.FailedPrecondition, "payment_conflict", "the reference has a payment over another amount")
	}
	if p.CloseRequested != "" {
		return p, "", nil
	}
	switch p.Status {
	case payment.StatusCreated:
		return s.open(ctx, p, in)
	case payment.StatusOpen:
		sess, err := s.pay.GetSession(ctx, p.ProviderSessionID)
		if err != nil {
			return nil, "", providerError(err)
		}
		if p, err = s.apply(ctx, p.ID, sess); err != nil {
			return nil, "", err
		}
		if p.Status == payment.StatusOpen && p.LastErrorCode != codeMismatch {
			return p, sess.URL, nil
		}
	}
	return p, "", nil
}

func (s *Service) register(ctx context.Context, userID string, in PaymentInput) (*ent.Payment, error) {
	now := s.time()
	expires := now.Add(CheckoutWindow).Truncate(time.Second)
	if expires.After(in.PayBy) {
		return nil, refuse(codes.FailedPrecondition, "checkout_window_closed", "there is not enough time left to pay")
	}
	err := s.tx(ctx, func(tx *ent.Tx) error {
		p, err := tx.Payment.Create().SetUserID(userID).SetProduct(in.Product).SetReference(in.Reference).SetAmountMinor(in.AmountMinor).
			SetCurrency(in.Currency).SetLivemode(s.live).SetExpiresAt(expires).SetNextCheckAt(expires).SetCreatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, now, User(userID), "payment.create", paymentTarget(p.ID), "ok")
	})
	if err != nil && !ent.IsConstraintError(err) {
		return nil, err
	}
	// Whoever was first, there is one payment for the reference now.
	return s.byReference(ctx, in.Product, in.Reference)
}

// open makes the checkout page of a registered payment. The request carries the payment ID as its
// idempotency key: when an earlier answer was lost, this returns the page made then.
func (s *Service) open(ctx context.Context, p *ent.Payment, in PaymentInput) (*ent.Payment, string, error) {
	if !p.ExpiresAt.After(s.time()) {
		p, err := s.close(ctx, p.ID, closedNotOpened)
		return p, "", err
	}
	sess, err := s.pay.CreateSession(ctx, provider.NewSession{PaymentID: p.ID, Description: strings.TrimSpace(in.Description), AmountMinor: p.AmountMinor,
		Currency: p.Currency, ExpiresAt: p.ExpiresAt, SuccessURL: in.SuccessURL, CancelURL: in.CancelURL})
	if errors.Is(err, provider.ErrInvalid) {
		// Refused for good, or too late to repeat. Nobody ever saw a page of this payment.
		slog.Error("billing: ALERT the checkout page was refused", "payment", p.ID, "error", err)
		if _, cerr := s.close(ctx, p.ID, closedNotOpened); cerr != nil {
			return nil, "", cerr
		}
		return nil, "", refuse(codes.FailedPrecondition, "payment_refused", "the payment processor refused this payment")
	}
	if err != nil {
		return nil, "", providerError(err)
	}
	if p, err = s.apply(ctx, p.ID, sess); err != nil {
		return nil, "", err
	}
	if p.Status == payment.StatusOpen && p.ProviderSessionID == sess.ID && p.LastErrorCode != codeMismatch && p.CloseRequested == "" {
		return p, sess.URL, nil
	}
	if p.Status == payment.StatusClosed {
		// Cancelled while the page was being made: end the page nobody will see.
		if _, err = s.pay.ExpireSession(ctx, sess.ID); err != nil {
			slog.Warn("billing: a checkout page that was never shown could not be ended; it expires by itself", "payment", p.ID, "error", err)
		}
	}
	return p, "", nil
}

// belongs reports whether what Stripe returned is the checkout page of p: the same page, payment,
// mode, amount and currency.
func belongs(p *ent.Payment, sess provider.Session) bool {
	return sess.ID != "" && (p.ProviderSessionID == "" || p.ProviderSessionID == sess.ID) && sess.PaymentID == p.ID &&
		sess.Livemode == p.Livemode && sess.AmountMinor == p.AmountMinor && sess.Currency == p.Currency
}

// apply brings a payment to what Stripe reported about its checkout page and returns it.
func (s *Service) apply(ctx context.Context, id string, sess provider.Session) (*ent.Payment, error) {
	err := s.tx(ctx, func(tx *ent.Tx) error {
		p, err := lockPayment(ctx, tx, id)
		if err != nil {
			return err
		}
		return s.applySession(ctx, tx, p, sess)
	})
	if err != nil {
		return nil, err
	}
	return s.db.Payment.Get(ctx, id)
}

func (s *Service) applySession(ctx context.Context, tx *ent.Tx, p *ent.Payment, sess provider.Session) error {
	now := s.time()
	if !belongs(p, sess) || (sess.State == provider.SessionPaid && sess.ProviderPaymentID == "") {
		if p.LastErrorCode == codeMismatch {
			return nil
		}
		slog.Error("billing: ALERT the checkout page does not match its payment; nothing was changed", "payment", p.ID)
		if err := tx.Payment.UpdateOneID(p.ID).SetLastErrorCode(codeMismatch).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, now, system, "payment.check", paymentTarget(p.ID), codeMismatch)
	}
	switch sess.State {
	case provider.SessionPaid:
		switch p.Status {
		case payment.StatusPaid, payment.StatusRefunded:
			return nil
		case payment.StatusClosed:
			// Must not happen: a payment is closed only when its page can no longer be paid. If it does, the
			// money is there and the product decides like for any other late payment.
			slog.Error("billing: ALERT a closed payment was paid", "payment", p.ID)
		}
		if err := tx.Payment.UpdateOneID(p.ID).SetStatus(payment.StatusPaid).SetProviderSessionID(sess.ID).SetProviderPaymentID(sess.ProviderPaymentID).
			SetPaidAt(now).SetCloseReason("").SetLastErrorCode("").SetNextCheckAt(now.Add(paidRecheck)).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		if err := s.settle(ctx, tx, p.ID, settlement.KindPaid); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, now, system, "payment.paid", paymentTarget(p.ID), "ok")
	case provider.SessionExpired, provider.SessionFailed:
		if p.Status != payment.StatusCreated && p.Status != payment.StatusOpen {
			return nil
		}
		reason := closedExpired
		if sess.State == provider.SessionFailed {
			reason = closedFailed
		} else if p.CloseRequested != "" {
			reason = p.CloseRequested
		}
		if p.ProviderSessionID == "" {
			if err := tx.Payment.UpdateOneID(p.ID).SetProviderSessionID(sess.ID).Exec(ctx); err != nil {
				return err
			}
		}
		return s.closeLocked(ctx, tx, p, reason)
	default:
		if p.Status != payment.StatusCreated {
			return nil
		}
		return tx.Payment.UpdateOneID(p.ID).SetStatus(payment.StatusOpen).SetProviderSessionID(sess.ID).SetLastErrorCode("").
			SetNextCheckAt(now.Add(firstCheck)).AddRevision(1).Exec(ctx)
	}
}

// closeLocked ends a payment that has not taken money. The caller holds its lock and knows that its
// page can no longer be paid, or was never handed out.
func (s *Service) closeLocked(ctx context.Context, tx *ent.Tx, p *ent.Payment, reason string) error {
	if err := tx.Payment.UpdateOneID(p.ID).SetStatus(payment.StatusClosed).SetCloseReason(reason).SetCloseRequested("").SetLastErrorCode("").
		ClearNextCheckAt().AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	if err := s.settle(ctx, tx, p.ID, settlement.KindClosed); err != nil {
		return err
	}
	return writeAudit(ctx, tx.AuditLog, s.time(), system, "payment.closed", paymentTarget(p.ID), reason)
}

// close ends a payment whose page was never handed out.
func (s *Service) close(ctx context.Context, id, reason string) (*ent.Payment, error) {
	err := s.tx(ctx, func(tx *ent.Tx) error {
		p, err := lockPayment(ctx, tx, id)
		if err != nil || p.Status != payment.StatusCreated {
			return err
		}
		return s.closeLocked(ctx, tx, p, reason)
	})
	if err != nil {
		return nil, err
	}
	return s.db.Payment.Get(ctx, id)
}

// ClosePayment ends the checkout page of a payment and returns the payment afterwards. Stripe
// decides the race with the payer: the page either ended without money, or the payment is paid.
// While Stripe cannot be reached the wish is kept and the worker carries it out.
func (s *Service) ClosePayment(ctx context.Context, userID, product, reference string) (*ent.Payment, error) {
	p, err := s.Owned(ctx, userID, product, reference)
	if err != nil {
		return nil, err
	}
	if p.Status == payment.StatusCreated {
		if p, err = s.close(ctx, p.ID, closedCancelled); err != nil {
			return nil, err
		}
	}
	if p.Status != payment.StatusOpen {
		return p, nil
	}
	if err = s.db.Payment.Update().Where(payment.ID(p.ID), payment.StatusEQ(payment.StatusOpen), payment.CloseRequested("")).
		SetCloseRequested(closedCancelled).SetNextCheckAt(s.time().Add(baseBackoff)).AddRevision(1).Exec(ctx); err != nil {
		return nil, err
	}
	if p, err = s.end(ctx, p); err != nil {
		return nil, providerError(err)
	}
	return p, nil
}

// end asks Stripe to end an open page, and looks at what became of it when that is refused.
func (s *Service) end(ctx context.Context, p *ent.Payment) (*ent.Payment, error) {
	sess, err := s.pay.ExpireSession(ctx, p.ProviderSessionID)
	if errors.Is(err, provider.ErrInvalid) || errors.Is(err, provider.ErrNotFound) {
		sess, err = s.pay.GetSession(ctx, p.ProviderSessionID)
	}
	if err != nil {
		return nil, err
	}
	return s.apply(ctx, p.ID, sess)
}

// CloseAccount is the billing step of closing an OzID account: the user is removed from every
// payment, and pages that can still be paid are queued to be ended. A payment that arrives anyway has
// no user, so the product refuses it and it is refunded. It does not call Stripe and can be repeated.
func (s *Service) CloseAccount(ctx context.Context, userID string) error {
	if !validID(userID) {
		return invalid("invalid_user_id", "user_id must be a UUID")
	}
	return s.tx(ctx, func(tx *ent.Tx) error {
		list, err := tx.Payment.Query().Where(payment.UserID(userID)).Order(ent.Asc(payment.FieldID)).ForUpdate().All(ctx)
		if err != nil {
			return err
		}
		now := s.time()
		for _, p := range list {
			u := tx.Payment.UpdateOneID(p.ID).ClearUserID().AddRevision(1)
			if p.Status == payment.StatusOpen {
				u.SetCloseRequested(closedAccount).SetNextCheckAt(now)
			}
			if err = u.Exec(ctx); err != nil {
				return err
			}
			if p.Status == payment.StatusCreated {
				if err = s.closeLocked(ctx, tx, p, closedAccount); err != nil {
					return err
				}
			}
		}
		if len(list) > 0 {
			s.wakeAfter(tx)
		}
		// What the user did stays on record without the user; an administrator's actions keep their actor.
		return tx.AuditLog.Update().Where(auditlog.ActorID(userID), auditlog.ActorKindEQ(auditlog.ActorKindUser)).SetActorID("").Exec(ctx)
	})
}
