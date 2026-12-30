package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/usersrv/ent"
	"github.com/kongken/mono/internal/usersrv/ent/mailjob"
	"github.com/kongken/mono/internal/usersrv/ent/user"
	"github.com/kongken/mono/internal/usersrv/mailer"
)

// reminderTTL is how long a reminder may wait for the vendor. What ends may have been renewed since,
// so an old one is dropped instead of being sent late.
const reminderTTL = time.Hour

// QueueReminder queues the expiry reminder of a product for the login address of an account. The job
// takes the reminder's ID, so repeating it queues nothing new. It reports false for an account that
// does not get mail: gone, disabled or being closed.
func (s *Service) QueueReminder(ctx context.Context, reminderID, userID uuid.UUID, days int) (bool, error) {
	if reminderID == uuid.Nil || days < 1 || days > mailer.MaxReminderDays {
		return false, errors.New("outbox: malformed reminder")
	}
	u, err := s.db.User.Get(ctx, userID)
	if ent.IsNotFound(err) || (err == nil && u.Status != user.StatusActive) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	template := string(mailer.KindMailboxExpiry)
	plain, err := json.Marshal(payload{Version: 1, To: u.EmailCanonical, AppID: mailer.ReminderApp, Days: days})
	if err != nil {
		return false, err
	}
	defer clear(plain)
	cipher, key, err := s.keys.seal(reminderID.String(), template, plain)
	if err != nil {
		return false, err
	}
	now := s.now()
	err = s.db.MailJob.Create().SetID(reminderID).SetSourceKind(mailjob.SourceKindReminder).SetChallengeID(reminderID).SetProvider(s.mailer.Provider()).
		SetGeneration(s.mailer.Generation()).SetTemplate(template).SetCiphertext(cipher).SetKeyID(key).SetNextAttemptAt(now).
		SetExpiresAt(now.Add(reminderTTL)).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
	if ent.IsConstraintError(err) {
		// Queued before; or refused for another reason, such as a migration that is still missing, and then
		// the caller must keep the reminder.
		if known, kerr := s.db.MailJob.Query().Where(mailjob.ID(reminderID)).Exist(ctx); kerr != nil || known {
			return known, kerr
		}
	}
	return err == nil, err
}

// recheckReminder confirms right before sending that the address still belongs to an active account.
func (s *Service) recheckReminder(ctx context.Context, job *ent.MailJob, pl payload) (*skip, error) {
	if job.Template != string(mailer.KindMailboxExpiry) || pl.Token != "" {
		return &skip{mailjob.StatusCancelled, "template_mismatch"}, nil
	}
	ok, err := s.db.User.Query().Where(user.EmailCanonical(pl.To), user.StatusEQ(user.StatusActive)).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &skip{mailjob.StatusCancelled, "account_changed"}, nil
	}
	return nil, nil
}
