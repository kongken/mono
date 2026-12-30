package core

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/reminder"
)

const (
	// reminderLease is how long a claimed reminder belongs to its claimer.
	reminderLease = 5 * time.Minute
	maxReminders  = 50
)

// reminderDays are how long before its end an order is announced, the last one first.
var reminderDays = []int{1, 7, 30}

// DueReminder is a mail to send now.
type DueReminder struct {
	ID       string
	UserID   string
	DaysLeft int
}

// ClaimReminders leases the reminders that are due: for a mailbox in use whose order ends within 30, 7
// or 1 days. Only the closest stage is due, so nobody gets three mails at once after an outage, and a
// stage that began before the order did is left out. A reminder belongs to one end of one order: once
// the order is renewed the old ones are not handed out any more.
func (s *Service) ClaimReminders(ctx context.Context, limit int) ([]DueReminder, error) {
	if limit <= 0 || limit > maxReminders {
		limit = maxReminders
	}
	now := s.time()
	var out []DueReminder
	closer := now
	for _, days := range reminderDays {
		until := now.Add(time.Duration(days) * 24 * time.Hour)
		if len(out) < limit {
			due, err := s.db.Order.Query().Where(order.KindEQ(order.KindMailbox), order.StatusEQ(order.StatusActive), order.UserIDNotNil(),
				order.ExpiresAtGT(closer), order.ExpiresAtLTE(until), order.HasMailboxesWith(mailbox.StatusEQ(mailbox.StatusActive)), waitsForReminder(days, now)).
				Order(ent.Asc(order.FieldExpiresAt)).Limit(limit - len(out)).All(ctx)
			if err != nil {
				return nil, err
			}
			for _, o := range due {
				claimed, err := s.claimReminder(ctx, o, days, now)
				if err != nil {
					return nil, err
				}
				if claimed != nil {
					out = append(out, *claimed)
				}
			}
		}
		closer = until
	}
	return out, nil
}

// waitsForReminder selects orders that ran before this stage began and whose reminder of it was
// neither sent nor is being sent.
func waitsForReminder(days int, now time.Time) func(*sql.Selector) {
	return func(s *sql.Selector) {
		s.Where(sql.ExprP(fmt.Sprintf("%s < %s - interval '%d days'", s.C(order.FieldStartsAt), s.C(order.FieldExpiresAt), days)))
		r := sql.Table(reminder.Table)
		s.Where(sql.Not(sql.Exists(sql.Select(r.C(reminder.FieldID)).From(r).Where(sql.And(
			sql.ColumnsEQ(r.C(reminder.FieldOrderID), s.C(order.FieldID)), sql.ColumnsEQ(r.C(reminder.FieldEndsAt), s.C(order.FieldExpiresAt)),
			sql.EQ(r.C(reminder.FieldDays), days), sql.Or(sql.NotNull(r.C(reminder.FieldSentAt)), sql.GT(r.C(reminder.FieldLeaseUntil), now)))))))
	}
}

// claimReminder takes the lease under the lock of the order, so a renewal is either seen here or comes
// after the reminder was handed out.
func (s *Service) claimReminder(ctx context.Context, due *ent.Order, days int, now time.Time) (*DueReminder, error) {
	var out *DueReminder
	err := s.tx(ctx, func(tx *ent.Tx) error {
		o, err := tx.Order.Query().Where(order.ID(due.ID)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		if o.UserID == nil || o.Status != order.StatusActive || !o.ExpiresAt.Equal(due.ExpiresAt) {
			return nil
		}
		if err = tx.Reminder.Create().SetOrderID(o.ID).SetEndsAt(o.ExpiresAt).SetDays(days).SetCreatedAt(now).
			OnConflictColumns(reminder.FieldOrderID, reminder.FieldEndsAt, reminder.FieldDays).Ignore().Exec(ctx); err != nil {
			return err
		}
		r, err := tx.Reminder.Query().Where(reminder.OrderID(o.ID), reminder.EndsAt(o.ExpiresAt), reminder.Days(days)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		if r.SentAt != nil || (r.LeaseUntil != nil && r.LeaseUntil.After(now)) {
			return nil
		}
		left := o.ExpiresAt.Sub(now)
		out = &DueReminder{ID: r.ID, UserID: *o.UserID, DaysLeft: int((left + 24*time.Hour - 1) / (24 * time.Hour))}
		return tx.Reminder.UpdateOneID(r.ID).SetLeaseUntil(now.Add(reminderLease)).Exec(ctx)
	})
	return out, err
}

// AckReminder records that a reminder is taken care of.
func (s *Service) AckReminder(ctx context.Context, id string) error {
	if !validID(id) {
		return ErrNotFound
	}
	n, err := s.db.Reminder.Update().Where(reminder.ID(id)).SetSentAt(s.time()).ClearLeaseUntil().Save(ctx)
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}
