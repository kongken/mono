// Package core holds the rules of billing: payments and their states, webhooks, reconciling with
// Stripe, refunds, and the results products have to confirm.
//
// Stripe is the only source of what was paid. A payment changes to paid, closed or refunded only
// from an answer Stripe gave to a question of ours; a webhook merely causes the question to be
// asked now. No transaction calls Stripe.
package core

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/auditlog"
	"github.com/kongken/mono/internal/billing/provider"
	"google.golang.org/grpc/codes"
)

// CheckoutWindow is how long a checkout page takes a payment. Stripe allows 30 minutes to 24 hours
// counted from its own clock; the margin covers a repeated request.
const CheckoutWindow = 35 * time.Minute

// Provider is everything the core needs from the payment processor.
type Provider interface {
	CreateSession(ctx context.Context, in provider.NewSession) (provider.Session, error)
	GetSession(ctx context.Context, id string) (provider.Session, error)
	ExpireSession(ctx context.Context, id string) (provider.Session, error)
	CreateRefund(ctx context.Context, in provider.NewRefund) (provider.Refund, error)
	Refunds(ctx context.Context, providerPaymentID string) ([]provider.Refund, error)
	Disputes(ctx context.Context, providerPaymentID string) ([]provider.Dispute, error)
	Event(payload []byte, signature string, now time.Time) (provider.Event, error)
}

// Service is the billing core.
type Service struct {
	db   *ent.Client
	pay  Provider
	live bool
	now  func() time.Time
	wake chan struct{}
	// overdueLogged is when results nobody took were last reported; only the worker touches it.
	overdueLogged time.Time
}

// Option adjusts a Service in tests.
type Option func(*Service)

// WithClock replaces the clock.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// New builds the core. live is the mode of the Stripe key; everything of the other mode is refused.
func New(db *ent.Client, pay Provider, live bool, opts ...Option) *Service {
	s := &Service{db: db, pay: pay, live: live, now: time.Now, wake: make(chan struct{}, 1)}
	for _, o := range opts {
		o(s)
	}
	return s
}

func (s *Service) time() time.Time { return s.now().UTC().Truncate(time.Microsecond) }

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.time() }

// Error is a refusal the caller can act on. Reason is stable; Message is for people reading logs.
type Error struct {
	Code            codes.Code
	Reason          string
	Message         string
	CurrentRevision int64
}

func (e *Error) Error() string { return e.Message }

func refuse(code codes.Code, reason, message string) *Error {
	return &Error{Code: code, Reason: reason, Message: message}
}

func invalid(reason, message string) *Error { return refuse(codes.InvalidArgument, reason, message) }

func conflictAt(revision int64) *Error {
	e := refuse(codes.FailedPrecondition, "revision_conflict", "the record was changed by somebody else")
	e.CurrentRevision = revision
	return e
}

// ErrNotFound is the one answer for a payment that does not exist and for one of somebody else.
var ErrNotFound = refuse(codes.NotFound, "not_found", "not found")

// ReasonOf returns the reason of a refusal, or "error" for anything else.
func ReasonOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason
	}
	return "error"
}

// errorCode is what a failed provider call leaves on the record: the kind of failure only.
func errorCode(err error) string {
	switch {
	case errors.Is(err, provider.ErrUnauthorized):
		return "provider_unauthorized"
	case errors.Is(err, provider.ErrInvalid):
		return "provider_refused"
	case errors.Is(err, provider.ErrNotFound):
		return "provider_not_found"
	case errors.Is(err, provider.ErrTemporary):
		return "provider_unavailable"
	}
	return "internal"
}

// providerError turns a failed provider call into a refusal for the caller.
func providerError(err error) error {
	switch {
	case errors.Is(err, provider.ErrUnauthorized):
		slog.Error("billing: ALERT the payment processor refused the key", "error", err)
		return refuse(codes.Unavailable, "provider_unavailable", "the payment processor is unavailable")
	case errors.Is(err, provider.ErrTemporary), errors.Is(err, provider.ErrNotFound), errors.Is(err, provider.ErrInvalid):
		return refuse(codes.Unavailable, "provider_unavailable", "the payment processor is unavailable")
	}
	return err
}

// Actor is who asked for a change.
type Actor struct {
	ID   string
	Kind auditlog.ActorKind
}

func Admin(id string) Actor { return Actor{ID: id, Kind: auditlog.ActorKindAdmin} }
func User(id string) Actor  { return Actor{ID: id, Kind: auditlog.ActorKindUser} }

var system = Actor{Kind: auditlog.ActorKindSystem}

func (s *Service) tx(ctx context.Context, fn func(tx *ent.Tx) error) error {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func writeAudit(ctx context.Context, c *ent.AuditLogClient, at time.Time, a Actor, action, target, result string) error {
	return c.Create().SetActorID(a.ID).SetActorKind(a.Kind).SetAction(action).SetTarget(target).SetResult(result).SetCreatedAt(at).Exec(ctx)
}

// Audit records an action outside a transaction. A failure to record is logged, not returned: the
// action has already happened.
func (s *Service) Audit(ctx context.Context, a Actor, action, target, result string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := writeAudit(ctx, s.db.AuditLog, s.time(), a, action, target, result); err != nil {
		slog.Error("billing: audit record lost", "action", action, "target", target, "error", err)
	}
}

// refused records an administrator's change that was not carried out and returns err.
func (s *Service) refused(ctx context.Context, a Actor, action, target string, err error) error {
	if err != nil {
		s.Audit(ctx, a, action, target, ReasonOf(err))
	}
	return err
}

func paymentTarget(id string) string    { return "payment:" + id }
func settlementTarget(id string) string { return "settlement:" + id }

func validID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u.String() == id
}

var codePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// cleanCode keeps a reason of a product only when it looks like one.
func cleanCode(code, fallback string) string {
	if codePattern.MatchString(code) {
		return code
	}
	return fallback
}

// Wake makes the worker look at the queue now.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// wakeAfter wakes the worker once the transaction is committed.
func (s *Service) wakeAfter(tx *ent.Tx) {
	tx.OnCommit(func(next ent.Committer) ent.Committer {
		return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
			err := next.Commit(ctx, tx)
			if err == nil {
				s.Wake()
			}
			return err
		})
	})
}
