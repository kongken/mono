package core

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/kongken/mono/internal/mail/config"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/domain"
	"github.com/kongken/mono/internal/mail/ent/hosteddomain"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/plan"
	"github.com/kongken/mono/internal/mail/ent/predicate"
	"github.com/kongken/mono/internal/mail/ent/providerjob"
	"github.com/kongken/mono/internal/mail/provider"
	"github.com/kongken/mono/internal/platform/keyset"
	"google.golang.org/grpc/codes"
)

const (
	// codeDomainTaken: the domain is in the Workspace already and was not added by this service.
	codeDomainTaken = "domain_taken"
	// codeWaiting: the domain waits until its mailboxes are gone.
	codeWaiting = "waiting_for_mailboxes"
	// claimSlack allows for clock differences between Google and this service.
	claimSlack = 10 * time.Minute
)

var errDomainInUse = refuse(codes.AlreadyExists, "domain_in_use", "the domain is already registered")

// expiringDomain are the states an ended order stops.
var expiringDomain = []domain.Status{domain.StatusPendingDNS, domain.StatusActive}

func wrongDomainState(status domain.Status) *Error {
	return refuse(codes.FailedPrecondition, "invalid_state", "not possible while the domain is "+string(status))
}

// GrantDomainInput describes a custom domain to grant.
type GrantDomainInput struct {
	UserID    string
	PlanID    string
	Name      string
	ExpiresAt time.Time
}

func normalizeDomain(raw string) (string, error) {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if !config.ValidDomain(name) {
		return "", invalid("invalid_domain", "the domain must be a name such as example.org")
	}
	return name, nil
}

// related says whether one of two domains is, contains or lies under the other.
func related(a, b string) bool {
	return a == b || strings.HasSuffix(a, "."+b) || strings.HasSuffix(b, "."+a)
}

// checkOwnDomain refuses names that are, contain or lie under a hosted mail domain. The caller holds
// the lock of one: adding a hosted domain takes them all.
func checkOwnDomain(ctx context.Context, tx *ent.Tx, name string) error {
	hosts, err := tx.HostedDomain.Query().Where(hosteddomain.StatusNEQ(hosteddomain.StatusUnmanaged)).IDs(ctx)
	if err != nil {
		return err
	}
	for _, h := range hosts {
		if related(name, h) {
			return invalid("domain_reserved", "the domain belongs to a mail domain of this service")
		}
	}
	return nil
}

// GrantDomain registers an order and the user's own domain and queues adding it to Workspace.
func (s *Service) GrantDomain(ctx context.Context, a Actor, mutationID string, in GrantDomainInput) (string, error) {
	id, err := s.grantDomain(ctx, a, mutationID, in)
	return id, s.refused(ctx, a, "domain.grant", "", err)
}

func (s *Service) grantDomain(ctx context.Context, a Actor, mutationID string, in GrantDomainInput) (string, error) {
	if !validID(in.UserID) {
		return "", invalid("invalid_user_id", "user_id must be the UUID of an OzID account")
	}
	if !validID(in.PlanID) {
		return "", refuse(codes.NotFound, "plan_not_found", "the plan does not exist")
	}
	name, err := normalizeDomain(in.Name)
	if err != nil {
		return "", err
	}
	expires := in.ExpiresAt.UTC().Truncate(time.Microsecond)
	return s.once(ctx, a, mutationID, "domain.grant", requestHash(in.UserID, in.PlanID, name, expires), func(tx *ent.Tx, id string) error {
		if err := s.checkTerm(expires); err != nil {
			return err
		}
		p, err := grantablePlan(ctx, tx, in.PlanID, plan.KindCustomDomain)
		if err != nil {
			return err
		}
		if _, err = lockOpenHost(ctx, tx, p.Domain); err != nil {
			return err
		}
		if err = checkOwnDomain(ctx, tx, name); err != nil {
			return err
		}
		taken, err := tx.Domain.Query().Where(domain.Name(name), domain.ReleasedAtIsNil()).Exist(ctx)
		if err != nil {
			return err
		}
		if taken {
			return errDomainInUse
		}
		now, orderID := s.time(), newID()
		if err = createOrder(ctx, tx, orderID, in.UserID, p, p.PriceMinor, now, expires); err != nil {
			return err
		}
		if err = tx.Domain.Create().SetID(id).SetOrderID(orderID).SetUserID(in.UserID).SetName(name).SetHostDomain(p.Domain).Exec(ctx); err != nil {
			if ent.IsConstraintError(err) { // another grant of the name was faster
				return errDomainInUse
			}
			return err
		}
		if err = s.enqueue(ctx, tx, providerjob.TargetKindDomain, id, providerjob.ActionProvision); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, now, a, "domain.grant", domainTarget(id), "ok")
	})
}

// lockDomain locks the order and then the domain, in the order every change takes them.
func lockDomain(ctx context.Context, tx *ent.Tx, id string) (*ent.Domain, *ent.Order, error) {
	if !validID(id) {
		return nil, nil, ErrNotFound
	}
	d, err := tx.Domain.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	o, err := tx.Order.Query().Where(order.ID(d.OrderID)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, nil, err
	}
	d, err = tx.Domain.Query().Where(domain.ID(id)).ForUpdate().Only(ctx)
	return d, o, err
}

func (s *Service) changeDomain(ctx context.Context, a Actor, action, id string, expected int64, fn func(tx *ent.Tx, d *ent.Domain, o *ent.Order) error) error {
	target := ""
	if validID(id) {
		target = domainTarget(id)
	}
	err := s.tx(ctx, func(tx *ent.Tx) error {
		d, o, err := lockDomain(ctx, tx, id)
		if err != nil {
			return err
		}
		if d.Revision != expected {
			return conflictAt(d.Revision)
		}
		if err = fn(tx, d, o); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), a, action, target, "ok")
	})
	return s.refused(ctx, a, action, target, err)
}

func (s *Service) stoppingDomain(u *ent.DomainUpdateOne, d *ent.Domain) *ent.DomainUpdateOne {
	if d.SuspendedAt == nil {
		now := s.time()
		u.SetSuspendedAt(now).SetDeleteAfter(now.Add(Retention))
	}
	return u
}

// syncDomainMailboxes makes Workspace follow a change of the domain for all its mailboxes in use.
func (s *Service) syncDomainMailboxes(ctx context.Context, tx *ent.Tx, id string) error {
	ids, err := tx.Mailbox.Query().Where(mailbox.DomainID(id), mailbox.StatusEQ(mailbox.StatusActive)).IDs(ctx)
	if err != nil {
		return err
	}
	for _, m := range ids {
		if err = s.syncMailbox(ctx, tx, m); err != nil {
			return err
		}
	}
	return nil
}

// SuspendDomain stops an active domain. Its mailboxes keep their own state and stop with it, so
// resuming brings back exactly those that were in use.
func (s *Service) SuspendDomain(ctx context.Context, a Actor, id string, expected int64) error {
	return s.changeDomain(ctx, a, "domain.suspend", id, expected, func(tx *ent.Tx, d *ent.Domain, _ *ent.Order) error {
		if d.Status != domain.StatusActive {
			return wrongDomainState(d.Status)
		}
		if err := s.stoppingDomain(tx.Domain.UpdateOneID(id), d).SetStatus(domain.StatusSuspended).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return s.syncDomainMailboxes(ctx, tx, id)
	})
}

func (s *Service) ResumeDomain(ctx context.Context, a Actor, id string, expected int64) error {
	return s.changeDomain(ctx, a, "domain.resume", id, expected, func(tx *ent.Tx, d *ent.Domain, o *ent.Order) error {
		if d.Status != domain.StatusSuspended {
			return wrongDomainState(d.Status)
		}
		if err := s.running(o); err != nil {
			return err
		}
		if err := tx.Domain.UpdateOneID(id).SetStatus(domain.StatusActive).ClearSuspendedAt().ClearDeleteAfter().AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return s.syncDomainMailboxes(ctx, tx, id)
	})
}

// expireDomain and restoreExpiredDomain follow the order of a domain. The caller holds its lock and
// handles the mailboxes itself.
func (s *Service) expireDomain(ctx context.Context, tx *ent.Tx, orderID string) error {
	list, err := tx.Domain.Query().Where(domain.OrderID(orderID), domain.StatusIn(expiringDomain...)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if err = s.stoppingDomain(tx.Domain.UpdateOneID(d.ID), d).SetStatus(domain.StatusExpired).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		if err = writeAudit(ctx, tx.AuditLog, s.time(), system, "domain.expire", domainTarget(d.ID), "ok"); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) restoreExpiredDomain(ctx context.Context, tx *ent.Tx, orderID string) error {
	list, err := tx.Domain.Query().Where(domain.OrderID(orderID), domain.StatusEQ(domain.StatusExpired)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		next := domain.StatusActive
		if d.VerifiedAt == nil {
			next = domain.StatusPendingDNS
		}
		if err = tx.Domain.UpdateOneID(d.ID).SetStatus(next).ClearSuspendedAt().ClearDeleteAfter().AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		if err = writeAudit(ctx, tx.AuditLog, s.time(), system, "domain.restore", domainTarget(d.ID), "ok"); err != nil {
			return err
		}
	}
	return nil
}

// CancelDomain ends a domain and all its mailboxes. One that was never verified was never in use
// and is cleaned up at once.
func (s *Service) CancelDomain(ctx context.Context, a Actor, id string, expected int64) error {
	return s.changeDomain(ctx, a, "domain.cancel", id, expected, func(tx *ent.Tx, d *ent.Domain, o *ent.Order) error {
		switch d.Status {
		case domain.StatusFailed, domain.StatusPendingDNS, domain.StatusActive, domain.StatusSuspended, domain.StatusExpired:
		default:
			return wrongDomainState(d.Status)
		}
		return s.endDomain(ctx, tx, d, o, false)
	})
}

// endDomain cancels a domain, its order and every mailbox that is still there. With confirmed the
// deletion needs no further decision.
func (s *Service) endDomain(ctx context.Context, tx *ent.Tx, d *ent.Domain, o *ent.Order, confirmed bool) error {
	u := s.stoppingDomain(tx.Domain.UpdateOneID(d.ID), d).SetStatus(domain.StatusCancelled).SetLastErrorCode("").AddRevision(1)
	unused := d.VerifiedAt == nil
	if unused {
		u.SetDeleteAfter(s.time())
	}
	if unused || confirmed {
		u.SetAutoDelete(true)
	}
	if err := u.Exec(ctx); err != nil {
		return err
	}
	if o.Status != order.StatusCancelled {
		if err := tx.Order.UpdateOneID(o.ID).SetStatus(order.StatusCancelled).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
	}
	boxes, err := tx.Mailbox.Query().Where(mailbox.DomainID(d.ID), mailbox.ReleasedAtIsNil()).Order(ent.Asc(mailbox.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, m := range boxes {
		if m.Status != mailbox.StatusCancelled {
			if m.SuspendedAt == nil && d.SuspendedAt != nil && d.Status == domain.StatusSuspended {
				// Its account has been out of use since the domain was suspended.
				if err = tx.Mailbox.UpdateOneID(m.ID).SetSuspendedAt(*d.SuspendedAt).SetDeleteAfter(*d.DeleteAfter).Exec(ctx); err != nil {
					return err
				}
				m.SuspendedAt = d.SuspendedAt
			}
			if err = s.cancelMailbox(ctx, tx, m); err != nil {
				return err
			}
			if err = writeAudit(ctx, tx.AuditLog, s.time(), system, "mailbox.domain_cancelled", mailboxTarget(m.ID), "ok"); err != nil {
				return err
			}
		}
		if confirmed {
			if err = tx.Mailbox.UpdateOneID(m.ID).SetAutoDelete(true).SetLastErrorCode("").AddRevision(1).Exec(ctx); err != nil {
				return err
			}
			if err = s.enqueue(ctx, tx, providerjob.TargetKindMailbox, m.ID, providerjob.ActionDelete); err != nil {
				return err
			}
		}
	}
	if err = s.dropGroups(ctx, tx, d); err != nil {
		return err
	}
	if unused || confirmed {
		return s.enqueue(ctx, tx, providerjob.TargetKindDomain, d.ID, providerjob.ActionDelete)
	}
	return nil
}

// dropGroups queues deleting the groups of a domain that has ended. A group cannot be suspended: it
// would go on passing mail to its members until the domain itself is deleted. Nothing brings such a
// domain back, so nothing is lost. A domain that is only suspended or expired keeps its groups.
func (s *Service) dropGroups(ctx context.Context, tx *ent.Tx, d *ent.Domain) error {
	if d.VerifiedAt == nil { // only a verified domain can have groups
		return nil
	}
	return s.enqueue(ctx, tx, providerjob.TargetKindDomain, d.ID, providerjob.ActionSync)
}

// DomainDeletable reports whether ConfirmDeleteDomain would be accepted as far as the domain itself
// is concerned.
func DomainDeletable(d *ent.Domain, now time.Time) bool {
	switch d.Status {
	case domain.StatusSuspended, domain.StatusExpired, domain.StatusCancelled:
		return d.DeleteAfter != nil && !d.DeleteAfter.After(now)
	}
	return false
}

// ConfirmDeleteDomain is the administrator's decision to delete a domain with everything in it. The
// domain and each of its mailboxes must have been out of use for the whole retention.
func (s *Service) ConfirmDeleteDomain(ctx context.Context, a Actor, id string, expected int64) error {
	return s.changeDomain(ctx, a, "domain.confirm_delete", id, expected, func(tx *ent.Tx, d *ent.Domain, o *ent.Order) error {
		switch d.Status {
		case domain.StatusSuspended, domain.StatusExpired, domain.StatusCancelled:
		default:
			return wrongDomainState(d.Status)
		}
		now := s.time()
		if !DomainDeletable(d, now) {
			return errRetention
		}
		boxes, err := tx.Mailbox.Query().Where(mailbox.DomainID(id), mailbox.ReleasedAtIsNil()).All(ctx)
		if err != nil {
			return err
		}
		for _, m := range boxes {
			stoppedWithDomain := m.SuspendedAt == nil && d.Status == domain.StatusSuspended && m.Status == mailbox.StatusActive
			neverUsed := m.Status == mailbox.StatusFailed
			if !stoppedWithDomain && !neverUsed && !Deletable(m, now) {
				return errRetention
			}
		}
		return s.endDomain(ctx, tx, d, o, true)
	})
}

// RetryDomain starts adding a failed domain again.
func (s *Service) RetryDomain(ctx context.Context, a Actor, id string, expected int64) error {
	return s.changeDomain(ctx, a, "domain.retry", id, expected, func(tx *ent.Tx, d *ent.Domain, o *ent.Order) error {
		if d.Status != domain.StatusFailed {
			return wrongDomainState(d.Status)
		}
		if err := s.running(o); err != nil {
			return err
		}
		if err := tx.Domain.UpdateOneID(id).SetStatus(domain.StatusProvisioning).SetLastErrorCode("").AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, providerjob.TargetKindDomain, id, providerjob.ActionProvision)
	})
}

// closeDomains is the part of closing an account that concerns custom domains; the mailboxes on
// them belong to the same user and are handled with the others.
func (s *Service) closeDomains(ctx context.Context, tx *ent.Tx, userID string) error {
	list, err := tx.Domain.Query().Where(domain.UserID(userID)).Order(ent.Asc(domain.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	now := s.time()
	for _, d := range list {
		u := tx.Domain.UpdateOneID(d.ID).ClearUserID().AddRevision(1)
		done := d.Status == domain.StatusDeleted || (d.Status == domain.StatusCancelled && d.AutoDelete)
		if !done {
			u.SetStatus(domain.StatusCancelled).SetSuspendedAt(now).SetDeleteAfter(now.Add(Retention)).SetAutoDelete(true)
		}
		if err = u.Exec(ctx); err != nil {
			return err
		}
		if done {
			continue
		}
		if err = s.dropGroups(ctx, tx, d); err != nil {
			return err
		}
		if err = writeAudit(ctx, tx.AuditLog, now, system, "domain.account_closed", domainTarget(d.ID), "ok"); err != nil {
			return err
		}
	}
	return nil
}

// ---- jobs ----

func (s *Service) attemptDomain(ctx context.Context, j *ent.ProviderJob) (outcome, error) {
	d, err := s.db.Domain.Get(ctx, j.TargetID)
	if ent.IsNotFound(err) {
		return done, nil
	}
	if err != nil {
		return done, err
	}
	switch j.Action {
	case providerjob.ActionProvision:
		return s.addDomain(ctx, d)
	case providerjob.ActionSync:
		return s.syncDomain(ctx, d)
	default:
		return s.removeDomain(ctx, d)
	}
}

// ours reports whether the domain found in Workspace is the one this service added for d.
func ours(d *ent.Domain, found provider.Domain) bool {
	return d.ProviderClaimedAt != nil && found.Name == d.Name && !found.Primary && !found.CreatedAt.Before(d.ProviderClaimedAt.Add(-claimSlack))
}

// addDomain adds a granted domain to Workspace and fetches the TXT value that proves control. Like
// an account, a domain that is there already without having been added by this service belongs to
// somebody else and is left alone. The claim is stored before the domain is added, so that a lost
// answer does not make the own domain look foreign.
func (s *Service) addDomain(ctx context.Context, d *ent.Domain) (outcome, error) {
	if d.Status != domain.StatusProvisioning {
		return done, nil
	}
	found, err := s.dir.GetDomain(ctx, d.Name)
	switch {
	case errors.Is(err, provider.ErrNotFound):
		now := s.time()
		if err = s.db.Domain.UpdateOneID(d.ID).SetProviderClaimedAt(now).Exec(ctx); err != nil {
			return done, err
		}
		if err = s.dir.AddDomain(ctx, d.Name); err != nil {
			code := errorCode(err)
			refused := errors.Is(err, provider.ErrInvalid) || errors.Is(err, provider.ErrConflict) || errors.Is(err, provider.ErrUnauthorized)
			if refused && d.ProviderClaimedAt == nil {
				// Nothing was added, now or by an earlier attempt: a domain that turns up later is
				// not this one, and must not be deleted as such.
				if err = s.db.Domain.UpdateOneID(d.ID).ClearProviderClaimedAt().Exec(ctx); err != nil {
					return done, err
				}
			}
			if code == codeRefused {
				return done, s.tx(ctx, func(tx *ent.Tx) error { return s.failDomain(ctx, tx, d.ID, code) })
			}
			// A conflict means another Workspace customer has it, or the look was outdated.
			return again(code), nil
		}
	case errors.Is(err, provider.ErrUnmanaged):
		return done, s.tx(ctx, func(tx *ent.Tx) error { return s.failDomain(ctx, tx, d.ID, codeUnmanaged) })
	case err != nil:
		return again(errorCode(err)), nil
	case !ours(d, found):
		return done, s.tx(ctx, func(tx *ent.Tx) error { return s.failDomain(ctx, tx, d.ID, codeDomainTaken) })
	}
	token, err := s.dir.VerificationToken(ctx, d.Name)
	if err != nil {
		return again(errorCode(err)), nil
	}
	return done, s.tx(ctx, func(tx *ent.Tx) error {
		// The status check keeps a domain cancelled meanwhile cancelled.
		n, err := tx.Domain.Update().Where(domain.ID(d.ID), domain.StatusEQ(domain.StatusProvisioning)).
			SetStatus(domain.StatusPendingDNS).SetVerificationToken(token).SetLastErrorCode("").AddRevision(1).Save(ctx)
		if err != nil || n == 0 {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), system, "domain.provision", domainTarget(d.ID), "ok")
	})
}

func (s *Service) failDomain(ctx context.Context, tx *ent.Tx, id, code string) error {
	n, err := tx.Domain.Update().Where(domain.ID(id), domain.StatusEQ(domain.StatusProvisioning)).SetStatus(domain.StatusFailed).SetLastErrorCode(code).AddRevision(1).Save(ctx)
	if err != nil || n == 0 {
		return err
	}
	slog.Error("mail: adding a domain failed", "domain", id, "code", code)
	return writeAudit(ctx, tx.AuditLog, s.time(), system, "domain.provision", domainTarget(id), code)
}

// syncDomain deletes the groups of a domain that has ended, long before the domain itself goes. The
// lock is the one CreateGroup takes, so a group that is being made at this moment is found as well.
func (s *Service) syncDomain(ctx context.Context, d *ent.Domain) (outcome, error) {
	if d.Status != domain.StatusCancelled || d.VerifiedAt == nil {
		return done, nil
	}
	found, err := s.dir.GetDomain(ctx, d.Name)
	switch {
	case errors.Is(err, provider.ErrNotFound):
		return done, nil
	case err != nil:
		return again(errorCode(err)), nil
	case !ours(d, found):
		slog.Error("mail: the Workspace domain does not match its record; its groups were not deleted", "domain", d.ID)
		return again(codeMismatch), nil
	}
	release, ok, err := s.locks.Lock(ctx, groupsOf(d.ID), groupLock)
	if err != nil || !ok {
		return again(codeBusy), nil
	}
	defer release()
	n, err := s.deleteGroups(ctx, d)
	if err != nil {
		return again(errorCode(err)), nil
	}
	if n > 0 {
		s.Audit(ctx, system, "domain.groups_delete", domainTarget(d.ID), "ok")
	}
	return done, s.db.Domain.Update().Where(domain.ID(d.ID), domain.LastErrorCodeNEQ("")).SetLastErrorCode("").Exec(ctx)
}

// deleteGroups deletes every group on the domain and returns how many there were.
func (s *Service) deleteGroups(ctx context.Context, d *ent.Domain) (int, error) {
	groups, err := s.dir.ListGroups(ctx, d.Name)
	if err != nil {
		return 0, err
	}
	for _, g := range groups {
		if err = s.dir.DeleteGroup(ctx, d.Name, g.ID); err != nil && !errors.Is(err, provider.ErrNotFound) {
			return 0, err
		}
	}
	return len(groups), nil
}

// removeDomain deletes a cancelled domain once its last mailbox is gone: first the groups that
// are still there, then the domain. An account in it that this service does not know is never deleted; Google then
// refuses to delete the domain, and the job stays visible until somebody looks at it.
func (s *Service) removeDomain(ctx context.Context, d *ent.Domain) (outcome, error) {
	if d.Status != domain.StatusCancelled || !d.AutoDelete || d.DeleteAfter == nil || d.DeleteAfter.After(s.time()) {
		return done, nil
	}
	left, err := s.db.Mailbox.Query().Where(mailbox.DomainID(d.ID), mailbox.ReleasedAtIsNil()).Exist(ctx)
	if err != nil {
		return done, err
	}
	if left {
		return again(codeWaiting), nil
	}
	if d.ProviderClaimedAt == nil {
		// It never got as far as Workspace; whoever has the domain there keeps it.
		return done, s.releaseDomain(ctx, d.ID)
	}
	found, err := s.dir.GetDomain(ctx, d.Name)
	switch {
	case errors.Is(err, provider.ErrNotFound):
		return done, s.releaseDomain(ctx, d.ID)
	case errors.Is(err, provider.ErrUnmanaged):
		return done, s.haltDomain(ctx, d.ID, codeUnmanaged)
	case err != nil:
		return again(errorCode(err)), nil
	case !ours(d, found):
		return done, s.haltDomain(ctx, d.ID, codeMismatch)
	}
	if d.VerifiedAt != nil { // only a verified domain can have groups
		if _, err = s.deleteGroups(ctx, d); err != nil {
			return again(errorCode(err)), nil
		}
	}
	if err = s.dir.DeleteDomain(ctx, d.Name); err != nil && !errors.Is(err, provider.ErrNotFound) {
		return again(errorCode(err)), nil
	}
	if _, err = s.dir.GetDomain(ctx, d.Name); err == nil {
		return again(codePresent), nil
	} else if !errors.Is(err, provider.ErrNotFound) {
		return again(errorCode(err)), nil
	}
	return done, s.releaseDomain(ctx, d.ID)
}

func (s *Service) haltDomain(ctx context.Context, id, code string) error {
	slog.Error("mail: ALERT the Workspace domain does not match its record; the deletion was halted", "domain", id, "code", code)
	return s.tx(ctx, func(tx *ent.Tx) error {
		if err := tx.Domain.UpdateOneID(id).SetLastErrorCode(code).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), system, "domain.delete", domainTarget(id), code)
	})
}

func (s *Service) releaseDomain(ctx context.Context, id string) error {
	return s.tx(ctx, func(tx *ent.Tx) error {
		now := s.time()
		if err := tx.Domain.UpdateOneID(id).SetStatus(domain.StatusDeleted).SetReleasedAt(now).SetVerificationToken("").SetLastErrorCode("").AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, now, system, "domain.delete", domainTarget(id), "ok")
	})
}

// ---- administrators' views ----

// DomainInfo is a domain with how full it is.
type DomainInfo struct {
	*ent.Domain
	Used int
	Max  int
}

func (s *Service) describe(ctx context.Context, d *ent.Domain) (DomainInfo, error) {
	used, err := occupiedOwn(ctx, s.db.Mailbox, d.ID)
	return DomainInfo{Domain: d, Used: used, Max: d.Edges.Order.Edges.Plan.MaxMailboxes}, err
}

// occupiedOwn counts the mailboxes of a custom domain that still hold a Workspace account.
func occupiedOwn(ctx context.Context, c *ent.MailboxClient, domainID string) (int, error) {
	return c.Query().Where(mailbox.DomainID(domainID), mailbox.ReleasedAtIsNil()).Count(ctx)
}

func withPlan(q *ent.DomainQuery) *ent.DomainQuery {
	return q.WithOrder(func(q *ent.OrderQuery) { q.WithPlan() })
}

func (s *Service) Domain(ctx context.Context, id string) (DomainInfo, error) {
	if !validID(id) {
		return DomainInfo{}, ErrNotFound
	}
	d, err := withPlan(s.db.Domain.Query().Where(domain.ID(id))).Only(ctx)
	if ent.IsNotFound(err) {
		return DomainInfo{}, ErrNotFound
	}
	if err != nil {
		return DomainInfo{}, err
	}
	return s.describe(ctx, d)
}

// DomainFilter narrows ListDomains.
type DomainFilter struct {
	Status           domain.Status
	Query            string
	AwaitingDeletion bool
	PageSize         int32
	PageToken        string
}

func (s *Service) ListDomains(ctx context.Context, f DomainFilter) ([]DomainInfo, string, error) {
	var where []predicate.Domain
	if f.Status != "" {
		where = append(where, domain.StatusEQ(f.Status))
	} else {
		where = append(where, domain.StatusNEQ(domain.StatusDeleted))
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		if validID(q) {
			where = append(where, domain.Or(domain.UserID(q), domain.ID(q)))
		} else {
			where = append(where, domain.NameHasPrefix(q))
		}
	}
	if f.AwaitingDeletion {
		where = append(where, domain.StatusIn(domain.StatusSuspended, domain.StatusExpired, domain.StatusCancelled), domain.DeleteAfterLTE(s.time()),
			domain.Or(domain.AutoDelete(false), domain.LastErrorCodeIn(codeMismatch, codeUnmanaged)))
	}
	if f.PageToken != "" {
		at, id, err := keyset.Parse(f.PageToken)
		if err != nil {
			return nil, "", err
		}
		where = append(where, keyset.Older(at, id))
	}
	size := keyset.Size(f.PageSize)
	list, err := withPlan(s.db.Domain.Query().Where(where...)).Order(ent.Desc(domain.FieldCreatedAt), ent.Desc(domain.FieldID)).Limit(size + 1).All(ctx)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(list) > size {
		list = list[:size]
		next = keyset.Cursor(list[size-1].CreatedAt, list[size-1].ID)
	}
	out := make([]DomainInfo, len(list))
	for i, d := range list {
		if out[i], err = s.describe(ctx, d); err != nil {
			return nil, "", err
		}
	}
	return out, next, nil
}

// EffectiveDomainStatus is the state callers see: an order that has just ended counts at once.
func EffectiveDomainStatus(d *ent.Domain, now time.Time) domain.Status {
	if (d.Status == domain.StatusActive || d.Status == domain.StatusPendingDNS) && !d.Edges.Order.ExpiresAt.After(now) {
		return domain.StatusExpired
	}
	return d.Status
}
