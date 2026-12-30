package mail

import (
	"context"
	"log/slog"
	"time"

	"github.com/kongken/mono/internal/platform/rpcauth"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc"
)

const (
	// ReminderInterval is how often mailboxes that end soon are looked for.
	ReminderInterval = time.Minute
	reminderBatch    = 20
)

// ReminderMailer queues the reminder mail to the login address of an account. It reports false for an
// account that gets no mail.
type ReminderMailer interface {
	SendExpiryReminder(ctx context.Context, reminderID, userID string, daysLeft int32) (queued bool, err error)
}

// Reminders carries due reminders from mail, which knows when, to usersrv, which knows the address. A
// reminder that could not be handed over stays at mail and is claimed again after its lease; handing
// it over twice sends one mail.
type Reminders struct {
	client mailv1.ReminderServiceClient
	mailer ReminderMailer
}

func NewReminders(conn grpc.ClientConnInterface, m ReminderMailer) *Reminders {
	return &Reminders{client: mailv1.NewReminderServiceClient(conn), mailer: m}
}

// Run looks for due reminders until ctx ends.
func (r *Reminders) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		for {
			n, err := r.RunOnce(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Warn("mailbox reminders", "error", err)
			}
			if err != nil || n < reminderBatch {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce hands over one batch and returns how many it claimed.
func (r *Reminders) RunOnce(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(rpcauth.WithWorker(ctx), 30*time.Second)
	defer cancel()
	res, err := r.client.ClaimReminders(ctx, &mailv1.ClaimRemindersRequest{Limit: reminderBatch})
	if err != nil {
		return 0, err
	}
	for _, m := range res.GetReminders() {
		if _, err = r.mailer.SendExpiryReminder(ctx, m.GetId(), m.GetUserId(), m.GetDaysLeft()); err != nil {
			slog.Warn("a mailbox reminder waits: it was not handed to the mail queue", "reminder", m.GetId(), "error", err)
			continue
		}
		if _, err = r.client.AckReminder(ctx, &mailv1.AckReminderRequest{ReminderId: m.GetId()}); err != nil {
			slog.Warn("mailbox reminder not acknowledged; it is handed over again and sent once", "reminder", m.GetId(), "error", err)
		}
	}
	return len(res.GetReminders()), nil
}
