package core

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/domain"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/providerjob"
	"github.com/kongken/mono/internal/mail/ent/purchase"
	"google.golang.org/grpc/codes"
)

func newID() string { return uuid.NewString() }

var (
	errOrderExpired   = refuse(codes.FailedPrecondition, "order_expired", "the order has ended; extend it first")
	errOrderCancelled = refuse(codes.FailedPrecondition, "order_cancelled", "the order is cancelled")
	errRetention      = refuse(codes.FailedPrecondition, "retention_not_over", "the mailbox has not been suspended for 30 days yet")
	errRenewalPending = refuse(codes.FailedPrecondition, "renewal_pending", "the owner is paying for a renewal; try again when that has ended")
)

func wrongState(status mailbox.Status) *Error {
	return refuse(codes.FailedPrecondition, "invalid_state", "not possible while the mailbox is "+string(status))
}

// EffectiveStatus is the state callers see; the mailbox is loaded with its order and domain. An
// order that has just ended stops the mailbox at that moment, also before the sweeper has
// recorded it, and a suspended domain stops all its mailboxes without changing them.
func EffectiveStatus(m *ent.Mailbox, now time.Time) mailbox.Status {
	if m.Status != mailbox.StatusActive {
		return m.Status
	}
	if !m.Edges.Order.ExpiresAt.After(now) {
		return mailbox.StatusExpired
	}
	if d := m.Edges.OwnDomain; d != nil && d.Status != domain.StatusActive {
		return mailbox.StatusSuspended
	}
	return m.Status
}

// lockMailbox locks the order and then the mailbox; every change takes them in that order.
func lockMailbox(ctx context.Context, tx *ent.Tx, id string) (*ent.Mailbox, *ent.Order, error) {
	if !validID(id) {
		return nil, nil, ErrNotFound
	}
	m, err := tx.Mailbox.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	o, err := tx.Order.Query().Where(order.ID(m.OrderID)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, nil, err
	}
	if m, err = tx.Mailbox.Query().Where(mailbox.ID(id)).ForUpdate().Only(ctx); err != nil {
		return nil, nil, err
	}
	return m, o, nil
}

// stopping records since when a mailbox is out of use. A mailbox that was already stopped keeps its
// date: cancelling does not start the 30 days again.
func (s *Service) stopping(u *ent.MailboxUpdateOne, m *ent.Mailbox) *ent.MailboxUpdateOne {
	if m.SuspendedAt == nil {
		now := s.time()
		u.SetSuspendedAt(now).SetDeleteAfter(now.Add(Retention))
	}
	return u
}

// change runs one administrator change of a mailbox under its revision.
func (s *Service) change(ctx context.Context, a Actor, action, id string, expected int64, fn func(tx *ent.Tx, m *ent.Mailbox, o *ent.Order) error) error {
	target := ""
	if validID(id) {
		target = mailboxTarget(id)
	}
	err := s.tx(ctx, func(tx *ent.Tx) error {
		m, o, err := lockMailbox(ctx, tx, id)
		if err != nil {
			return err
		}
		if m.Revision != expected {
			return conflictAt(m.Revision)
		}
		if err = fn(tx, m, o); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), a, action, target, "ok")
	})
	return s.refused(ctx, a, action, target, err)
}

func (s *Service) syncMailbox(ctx context.Context, tx *ent.Tx, id string) error {
	return s.enqueue(ctx, tx, providerjob.TargetKindMailbox, id, providerjob.ActionSync)
}

// cancelOwnOrder ends the order together with its only mailbox. The order of a custom domain
// carries many and is not touched.
func cancelOwnOrder(ctx context.Context, tx *ent.Tx, o *ent.Order) error {
	if o.Kind != order.KindMailbox || o.Status == order.StatusCancelled {
		return nil
	}
	return tx.Order.UpdateOneID(o.ID).SetStatus(order.StatusCancelled).AddRevision(1).Exec(ctx)
}

// Suspend stops an active mailbox until an administrator resumes it.
func (s *Service) Suspend(ctx context.Context, a Actor, id string, expected int64) error {
	return s.change(ctx, a, "mailbox.suspend", id, expected, func(tx *ent.Tx, m *ent.Mailbox, _ *ent.Order) error {
		if m.Status != mailbox.StatusActive {
			return wrongState(m.Status)
		}
		if err := s.stopping(tx.Mailbox.UpdateOneID(id), m).SetStatus(mailbox.StatusSuspended).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return s.syncMailbox(ctx, tx, id)
	})
}

// Resume restores a mailbox an administrator suspended.
func (s *Service) Resume(ctx context.Context, a Actor, id string, expected int64) error {
	return s.change(ctx, a, "mailbox.resume", id, expected, func(tx *ent.Tx, m *ent.Mailbox, o *ent.Order) error {
		if m.Status != mailbox.StatusSuspended {
			return wrongState(m.Status)
		}
		if err := s.running(o); err != nil {
			return err
		}
		return s.restore(ctx, tx, id)
	})
}

// running refuses an order that has ended or was cancelled.
func (s *Service) running(o *ent.Order) error {
	if o.Status == order.StatusCancelled {
		return errOrderCancelled
	}
	if !o.ExpiresAt.After(s.time()) {
		return errOrderExpired
	}
	return nil
}

func (s *Service) restore(ctx context.Context, tx *ent.Tx, id string) error {
	if err := tx.Mailbox.UpdateOneID(id).SetStatus(mailbox.StatusActive).ClearSuspendedAt().ClearDeleteAfter().AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	return s.syncMailbox(ctx, tx, id)
}

// Cancel ends a mailbox. Its Workspace account is suspended now and may be deleted after the
// retention, once an administrator confirms that. A mailbox that never came into use has nothing
// to retain and is cleaned up at once; if it was bought, the money goes back in full.
func (s *Service) Cancel(ctx context.Context, a Actor, id string, expected int64) error {
	return s.change(ctx, a, "mailbox.cancel", id, expected, func(tx *ent.Tx, m *ent.Mailbox, o *ent.Order) error {
		switch m.Status {
		case mailbox.StatusFailed, mailbox.StatusActive, mailbox.StatusSuspended, mailbox.StatusExpired:
		default:
			return wrongState(m.Status)
		}
		if err := s.cancelMailbox(ctx, tx, m); err != nil {
			return err
		}
		if err := cancelOwnOrder(ctx, tx, o); err != nil || m.Status != mailbox.StatusFailed {
			return err
		}
		p, err := undelivered(ctx, tx, o.ID)
		if err != nil || p == nil {
			return err
		}
		_, _, err = s.reject(ctx, tx, p, reasonNotProvisioned)
		return err
	})
}

// cancelMailbox moves a mailbox to cancelled and queues what Workspace has to see.
func (s *Service) cancelMailbox(ctx context.Context, tx *ent.Tx, m *ent.Mailbox) error {
	u := s.stopping(tx.Mailbox.UpdateOneID(m.ID), m).SetStatus(mailbox.StatusCancelled).AddRevision(1)
	if m.Status == mailbox.StatusFailed {
		if err := u.SetDeleteAfter(s.time()).SetAutoDelete(true).Exec(ctx); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, providerjob.TargetKindMailbox, m.ID, providerjob.ActionDelete)
	}
	if err := u.Exec(ctx); err != nil {
		return err
	}
	return s.syncMailbox(ctx, tx, m.ID)
}

// Deletable reports whether ConfirmDelete would be accepted now.
func Deletable(m *ent.Mailbox, now time.Time) bool {
	switch m.Status {
	case mailbox.StatusSuspended, mailbox.StatusExpired, mailbox.StatusCancelled:
		return m.DeleteAfter != nil && !m.DeleteAfter.After(now)
	}
	return false
}

// ConfirmDelete is the administrator's decision to delete the Workspace account for good. It is
// refused until the mailbox has been stopped for the whole retention. Confirming again repeats
// a deletion that was halted.
func (s *Service) ConfirmDelete(ctx context.Context, a Actor, id string, expected int64) error {
	return s.change(ctx, a, "mailbox.confirm_delete", id, expected, func(tx *ent.Tx, m *ent.Mailbox, o *ent.Order) error {
		switch m.Status {
		case mailbox.StatusSuspended, mailbox.StatusExpired, mailbox.StatusCancelled:
		default:
			return wrongState(m.Status)
		}
		if !Deletable(m, s.time()) {
			return errRetention
		}
		// Creating a renewal takes the lock of the order as well, so none can slip in.
		if open, err := tx.Purchase.Query().Where(purchase.OrderID(o.ID), purchase.KindEQ(purchase.KindRenew), purchase.StatusEQ(purchase.StatusAwaitingPayment)).Exist(ctx); err != nil {
			return err
		} else if open {
			return errRenewalPending
		}
		if err := tx.Mailbox.UpdateOneID(id).SetStatus(mailbox.StatusCancelled).SetAutoDelete(true).SetLastErrorCode("").AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		if err := cancelOwnOrder(ctx, tx, o); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, providerjob.TargetKindMailbox, id, providerjob.ActionDelete)
	})
}

// RetryProvision starts a failed provisioning again.
func (s *Service) RetryProvision(ctx context.Context, a Actor, id string, expected int64) error {
	return s.change(ctx, a, "mailbox.retry", id, expected, func(tx *ent.Tx, m *ent.Mailbox, o *ent.Order) error {
		if m.Status != mailbox.StatusFailed {
			return wrongState(m.Status)
		}
		if err := s.running(o); err != nil {
			return err
		}
		if err := tx.Mailbox.UpdateOneID(id).SetStatus(mailbox.StatusProvisioning).SetLastErrorCode("").AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, providerjob.TargetKindMailbox, id, providerjob.ActionProvision)
	})
}

// ExtendOrder moves the end of an order and restores the mailboxes that had expired with it. A
// mailbox an administrator suspended stays suspended.
func (s *Service) ExtendOrder(ctx context.Context, a Actor, id string, expected int64, expires time.Time) error {
	if !validID(id) {
		return s.refused(ctx, a, "order.extend", "", ErrNotFound)
	}
	expires = expires.UTC().Truncate(time.Microsecond)
	err := s.tx(ctx, func(tx *ent.Tx) error {
		o, err := tx.Order.Query().Where(order.ID(id)).ForUpdate().Only(ctx)
		switch {
		case ent.IsNotFound(err):
			return ErrNotFound
		case err != nil:
			return err
		case o.Revision != expected:
			return conflictAt(o.Revision)
		case o.Status == order.StatusCancelled:
			return errOrderCancelled
		}
		if err = s.checkTerm(expires); err != nil {
			return err
		}
		if !expires.After(o.ExpiresAt) {
			return invalid("invalid_expiry", "the new end must be later than the current one")
		}
		if err = writeAudit(ctx, tx.AuditLog, s.time(), a, "order.extend", orderTarget(id), "ok"); err != nil {
			return err
		}
		return s.moveEnd(ctx, tx, id, expires)
	})
	return s.refused(ctx, a, "order.extend", orderTarget(id), err)
}

// moveEnd makes an order run until a later end and restores what had expired with it. The caller
// holds its lock.
func (s *Service) moveEnd(ctx context.Context, tx *ent.Tx, id string, expires time.Time) error {
	if err := tx.Order.UpdateOneID(id).SetExpiresAt(expires).SetStatus(order.StatusActive).AddRevision(1).Exec(ctx); err != nil {
		return err
	}
	if err := s.restoreExpiredDomain(ctx, tx, id); err != nil {
		return err
	}
	return s.eachMailbox(ctx, tx, id, mailbox.StatusExpired, "mailbox.restore", func(m *ent.Mailbox) error {
		return s.restore(ctx, tx, m.ID)
	})
}

// eachMailbox locks the mailboxes of an order in one state, changes them and records it as the
// service's own action. The caller holds the order's lock.
func (s *Service) eachMailbox(ctx context.Context, tx *ent.Tx, orderID string, status mailbox.Status, action string, fn func(*ent.Mailbox) error) error {
	list, err := tx.Mailbox.Query().Where(mailbox.OrderID(orderID), mailbox.StatusEQ(status)).Order(ent.Asc(mailbox.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	for _, m := range list {
		if err = fn(m); err != nil {
			return err
		}
		if err = writeAudit(ctx, tx.AuditLog, s.time(), system, action, mailboxTarget(m.ID), "ok"); err != nil {
			return err
		}
	}
	return nil
}

// sweepBatch bounds one pass over due records; the next pass takes the rest.
const sweepBatch = 200

// ExpireDue stops every mailbox whose order has ended.
func (s *Service) ExpireDue(ctx context.Context) (int, error) {
	now := s.time()
	// The other conditions catch a mailbox or domain whose provisioning finished after its order had ended.
	ids, err := s.db.Order.Query().Where(order.ExpiresAtLTE(now), order.Or(order.StatusEQ(order.StatusActive),
		order.HasMailboxesWith(mailbox.StatusEQ(mailbox.StatusActive)), order.HasDomainsWith(domain.StatusIn(expiringDomain...)))).
		Order(ent.Asc(order.FieldExpiresAt)).Limit(sweepBatch).IDs(ctx)
	if err != nil {
		return 0, err
	}
	for i, id := range ids {
		err = s.tx(ctx, func(tx *ent.Tx) error {
			o, err := tx.Order.Query().Where(order.ID(id)).ForUpdate().Only(ctx)
			if err != nil {
				return err
			}
			if o.ExpiresAt.After(s.time()) { // extended meanwhile
				return nil
			}
			return s.expireOrder(ctx, tx, o)
		})
		if err != nil {
			return i, err
		}
	}
	return len(ids), nil
}

// expireOrder stops what runs under an order that has ended. The caller holds its lock.
func (s *Service) expireOrder(ctx context.Context, tx *ent.Tx, o *ent.Order) error {
	if o.Status == order.StatusActive {
		if err := tx.Order.UpdateOneID(o.ID).SetStatus(order.StatusExpired).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
	}
	if err := s.expireDomain(ctx, tx, o.ID); err != nil {
		return err
	}
	return s.eachMailbox(ctx, tx, o.ID, mailbox.StatusActive, "mailbox.expire", func(m *ent.Mailbox) error {
		if err := s.stopping(tx.Mailbox.UpdateOneID(m.ID), m).SetStatus(mailbox.StatusExpired).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return s.syncMailbox(ctx, tx, m.ID)
	})
}

// DeleteDue queues the deletion of cancelled mailboxes whose retention is over and that need no
// further confirmation, and of cancelled domains. One whose identity did not match is left alone
// until an administrator confirms again.
func (s *Service) DeleteDue(ctx context.Context) (int, error) {
	boxes, err := s.db.Mailbox.Query().Where(mailbox.StatusEQ(mailbox.StatusCancelled), mailbox.AutoDelete(true), mailbox.DeleteAfterLTE(s.time()),
		mailbox.LastErrorCodeNotIn(codeMismatch, codeUnmanaged)).Order(ent.Asc(mailbox.FieldDeleteAfter)).Limit(sweepBatch).IDs(ctx)
	if err != nil {
		return 0, err
	}
	domains, err := s.db.Domain.Query().Where(domain.StatusEQ(domain.StatusCancelled), domain.AutoDelete(true), domain.DeleteAfterLTE(s.time()),
		domain.LastErrorCodeNotIn(codeMismatch, codeUnmanaged)).Order(ent.Asc(domain.FieldDeleteAfter)).Limit(sweepBatch).IDs(ctx)
	if err != nil {
		return 0, err
	}
	for kind, ids := range map[providerjob.TargetKind][]string{providerjob.TargetKindMailbox: boxes, providerjob.TargetKindDomain: domains} {
		for _, id := range ids {
			// An existing job keeps its own schedule.
			if err = s.db.ProviderJob.Create().SetTargetKind(kind).SetTargetID(id).SetAction(providerjob.ActionDelete).SetNextRunAt(s.time()).
				OnConflictColumns(providerjob.FieldTargetKind, providerjob.FieldTargetID, providerjob.FieldAction).Ignore().Exec(ctx); err != nil {
				return 0, err
			}
		}
	}
	return len(boxes) + len(domains), nil
}
