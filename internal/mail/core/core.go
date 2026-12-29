// Package core holds the rules of the mail business: granting, the mailbox state machine, the
// queue of changes Workspace still has to see, retention and closing an account.
//
// No transaction calls Google. A change commits the wanted state together with a provider job;
// a worker brings Workspace to that state afterwards, repeating until it succeeded.
package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/auditlog"
	"github.com/kongken/mono/internal/mail/ent/providerjob"
	"github.com/kongken/mono/internal/mail/ent/receipt"
	"github.com/kongken/mono/internal/mail/managed"
	"github.com/kongken/mono/internal/mail/provider"
	"google.golang.org/grpc/codes"
)

// Retention is how long a stopped mailbox is kept before its Workspace account may be deleted.
const Retention = 30 * 24 * time.Hour

// maxTerm bounds how far ahead an order may end.
const maxTerm = 10 * 366 * 24 * time.Hour

// Provider is everything the core needs from the mail host.
type Provider interface {
	provider.Directory
	provider.Reader
	provider.Settings
	provider.Domains
}

// Locks are short locks shared by all instances of the service.
type Locks interface {
	Lock(ctx context.Context, name string, ttl time.Duration) (release func(), ok bool, err error)
}

// Service is the mail core.
type Service struct {
	db      *ent.Client
	dir     Provider
	domains *managed.Domains
	locks   Locks
	now     func() time.Time
	wake    chan struct{}
	// verified holds, by mailbox ID, when its Workspace account was last seen to match.
	verified sync.Map
}

// Option adjusts a Service in tests.
type Option func(*Service)

// WithClock replaces the clock.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

func New(db *ent.Client, dir Provider, domains *managed.Domains, locks Locks, opts ...Option) *Service {
	s := &Service{db: db, dir: dir, domains: domains, locks: locks, now: time.Now, wake: make(chan struct{}, 1)}
	for _, o := range opts {
		o(s)
	}
	return s
}

func (s *Service) time() time.Time { return s.now().UTC().Truncate(time.Microsecond) }

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.time() }

// Error is a refusal the caller can act on. Reason is stable; Message is for people reading logs
// and carries no address.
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

// ErrNotFound is the one answer for a record that does not exist and for one of somebody else.
var ErrNotFound = refuse(codes.NotFound, "not_found", "not found")

// ReasonOf returns the reason of a refusal, or "error" for anything else.
func ReasonOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason
	}
	return "error"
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
		slog.Error("mail: audit record lost", "action", action, "target", target, "error", err)
	}
}

// refused records an administrator's change that was not carried out and returns err.
func (s *Service) refused(ctx context.Context, a Actor, action, target string, err error) error {
	if err != nil {
		s.Audit(ctx, a, action, target, ReasonOf(err))
	}
	return err
}

func mailboxTarget(id string) string  { return "mailbox:" + id }
func orderTarget(id string) string    { return "order:" + id }
func planTarget(id string) string     { return "plan:" + id }
func domainTarget(id string) string   { return "domain:" + id }
func purchaseTarget(id string) string { return "purchase:" + id }

func validID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u.String() == id
}

var (
	mutationPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	localPartPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,62}[a-z0-9])?$`)
)

// reservedLocalParts belong to the operator of a domain; Google refuses the first two itself.
var reservedLocalParts = map[string]bool{"abuse": true, "postmaster": true, "admin": true, "administrator": true, "hostmaster": true, "webmaster": true, "root": true}

// normalizeLocalPart checks the part of an address before the @.
func normalizeLocalPart(raw string) (string, error) {
	l := strings.ToLower(strings.TrimSpace(raw))
	if !localPartPattern.MatchString(l) || strings.Contains(l, "..") {
		return "", invalid("invalid_local_part", "the address name may use a-z, 0-9, dot, hyphen and underscore, 1 to 64 characters")
	}
	if reservedLocalParts[l] {
		return "", invalid("reserved_local_part", "this address name is reserved")
	}
	return l, nil
}

func requestHash(parts ...any) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%q", parts))
	return hex.EncodeToString(sum[:])
}

// once runs a creating change under a mutation ID. The first request stores its receipt in the
// same transaction; a repetition gets the ID of the record it made, and a different request under
// the same mutation ID is refused. create gets the ID the new record must use.
func (s *Service) once(ctx context.Context, a Actor, mutationID, operation, hash string, create func(tx *ent.Tx, id string) error) (string, error) {
	replay := func() (string, bool, error) { return s.replayed(ctx, a, mutationID, operation, hash) }
	if id, found, err := replay(); found || err != nil {
		return id, err
	}
	id := uuid.NewString()
	duplicate := false
	err := s.tx(ctx, func(tx *ent.Tx) error {
		// The unique index makes a concurrent repetition wait here for the first one.
		if err := tx.Receipt.Create().SetActorID(a.ID).SetMutationID(mutationID).SetOperation(operation).SetRequestHash(hash).SetTargetID(id).Exec(ctx); err != nil {
			duplicate = ent.IsConstraintError(err)
			return err
		}
		return create(tx, id)
	})
	if duplicate {
		if id, found, rerr := replay(); found || rerr != nil {
			return id, rerr
		}
	}
	if err != nil {
		return "", err
	}
	return id, nil
}

// replayed looks up what an earlier request with the same mutation ID made.
func (s *Service) replayed(ctx context.Context, a Actor, mutationID, operation, hash string) (id string, found bool, err error) {
	if !mutationPattern.MatchString(mutationID) {
		return "", false, invalid("invalid_mutation_id", "mutation_id must be 1-64 characters of A-Z a-z 0-9 . _ -")
	}
	r, err := s.db.Receipt.Query().Where(receipt.ActorID(a.ID), receipt.MutationID(mutationID)).Only(ctx)
	switch {
	case ent.IsNotFound(err):
		return "", false, nil
	case err != nil:
		return "", false, err
	case r.Operation != operation || r.RequestHash != hash:
		return "", true, refuse(codes.FailedPrecondition, "mutation_reused", "mutation_id was already used for another request")
	}
	return r.TargetID, true, nil
}

// enqueue asks for a job in the transaction that decided on it. A job that already waits is
// moved to now and its generation grows, so a runner that is busy with it does not swallow the
// new request.
func (s *Service) enqueue(ctx context.Context, tx *ent.Tx, kind providerjob.TargetKind, targetID string, action providerjob.Action) error {
	now := s.time()
	err := tx.ProviderJob.Create().SetTargetKind(kind).SetTargetID(targetID).SetAction(action).SetNextRunAt(now).
		OnConflictColumns(providerjob.FieldTargetKind, providerjob.FieldTargetID, providerjob.FieldAction).
		Update(func(u *ent.ProviderJobUpsert) {
			u.AddGeneration(1).SetAttempts(0).SetNextRunAt(now).SetUpdatedAt(now)
		}).Exec(ctx)
	if err == nil {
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
	return err
}

// Wake makes the worker look at the queue now.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
