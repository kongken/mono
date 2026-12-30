package core

import (
	"context"

	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/auditlog"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/receipt"
)

// CloseAccount is the mail step of closing an OzID account. Every mailbox of the user is
// cancelled and detached at once and will be deleted after the retention without further
// confirmation; until then its address stays taken. Unpaid purchases end; what remains of paid ones
// is not refunded. It does not call Google, so a Google outage does not hold up the closing, and it
// can be repeated.
func (s *Service) CloseAccount(ctx context.Context, userID string) error {
	if !validID(userID) {
		return invalid("invalid_user_id", "user_id must be a UUID")
	}
	return s.tx(ctx, func(tx *ent.Tx) error {
		if _, err := tx.Order.Query().Where(order.UserID(userID)).Order(ent.Asc(order.FieldID)).ForUpdate().All(ctx); err != nil {
			return err
		}
		boxes, err := tx.Mailbox.Query().Where(mailbox.UserID(userID)).Order(ent.Asc(mailbox.FieldID)).ForUpdate().All(ctx)
		if err != nil {
			return err
		}
		now := s.time()
		neverUsed := map[string]bool{}
		for _, m := range boxes {
			if m.Status == mailbox.StatusProvisioning || m.Status == mailbox.StatusFailed {
				neverUsed[m.OrderID] = true
			}
			u := tx.Mailbox.UpdateOneID(m.ID).ClearUserID().SetGivenName("").SetFamilyName("").AddRevision(1)
			// A mailbox already on its way to deletion only loses its owner.
			done := m.Status == mailbox.StatusDeleted || (m.Status == mailbox.StatusCancelled && m.AutoDelete)
			if !done {
				// The 30 days count from the closing, whatever state the mailbox was in.
				u.SetStatus(mailbox.StatusCancelled).SetSuspendedAt(now).SetDeleteAfter(now.Add(Retention)).SetAutoDelete(true)
			}
			if err = u.Exec(ctx); err != nil {
				return err
			}
			if done {
				continue
			}
			if err = s.syncMailbox(ctx, tx, m.ID); err != nil {
				return err
			}
			if err = writeAudit(ctx, tx.AuditLog, now, system, "mailbox.account_closed", mailboxTarget(m.ID), "ok"); err != nil {
				return err
			}
		}
		if err = s.closeDomains(ctx, tx, userID); err != nil {
			return err
		}
		if err = s.closePurchases(ctx, tx, userID, neverUsed); err != nil {
			return err
		}
		if err = tx.Order.Update().Where(order.UserID(userID)).SetStatus(order.StatusCancelled).ClearUserID().AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		// What the user did stays on record without the user; an administrator's actions keep
		// their actor.
		if err = tx.AuditLog.Update().Where(auditlog.ActorID(userID), auditlog.ActorKindEQ(auditlog.ActorKindUser)).SetActorID("").Exec(ctx); err != nil {
			return err
		}
		_, err = tx.Receipt.Delete().Where(receipt.ActorID(userID)).Exec(ctx)
		return err
	})
}
