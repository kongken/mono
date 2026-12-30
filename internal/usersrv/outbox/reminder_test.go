package outbox

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/usersrv/ent/mailjob"
	"github.com/kongken/mono/internal/usersrv/ent/user"
	"github.com/kongken/mono/internal/usersrv/mailer"
)

// A reminder goes once to the login address, says how long is left and names neither an address nor
// anything the caller could have written.
func TestReminderIsSentOnce(t *testing.T) {
	e := newEnv(t)
	sender := &fakeSender{}
	s := newService(t, e, sender, testKeys(t, "k1", "k1"))
	id, _ := makeUser(t, e, "owner@example.com")
	reminder := uuid.New()
	for range 3 {
		if queued, err := s.QueueReminder(ctx, reminder, id, 7); err != nil || !queued {
			t.Fatalf("%v %v", queued, err)
		}
	}
	if strings.Contains(string(job(t, e, reminder).Ciphertext), "owner@example.com") {
		t.Fatal("the address is stored in the clear")
	}
	if _, err := s.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if queued, err := s.QueueReminder(ctx, reminder, id, 7); err != nil || !queued {
		t.Fatalf("repeated after it was sent: %v %v", queued, err)
	}
	if n, err := s.RunOnce(ctx); err != nil || n != 0 {
		t.Fatalf("%d jobs after the first pass, %v", n, err)
	}
	msgs := sender.messages()
	if len(msgs) != 1 {
		t.Fatalf("%d mails", len(msgs))
	}
	m := msgs[0]
	// auth.apps does not name OzMail here, so the link leads to the user center.
	if m.To != "owner@example.com" || !strings.Contains(m.Subject, "OzMail") || !strings.Contains(m.Text, "7 天") || !strings.Contains(m.Text, "https://id.example.com/\n") || !strings.Contains(m.HTML, "7 天") {
		t.Fatalf("mail %+v", m)
	}
	if strings.Contains(m.Text+m.HTML+m.Subject, "@") {
		t.Fatalf("the mail names an address: %s", m.Text)
	}
	assertFinal(t, job(t, e, reminder), mailjob.StatusAccepted, ResultOK)
}

// A database that does not admit reminders yet refuses them; that must not look like "queued before", or
// the caller would drop the reminder.
func TestReminderIsKeptWhileTheMigrationIsMissing(t *testing.T) {
	e := newEnv(t)
	s := newService(t, e, &fakeSender{}, testKeys(t, "k1", "k1"))
	id, _ := makeUser(t, e, "owner@example.com")
	if _, err := e.raw.ExecContext(ctx, `ALTER TABLE mail_jobs DROP CONSTRAINT mail_jobs_source, ADD CONSTRAINT mail_jobs_source CHECK (source_kind IN ('account_token','auth_challenge','notification'))`); err != nil {
		t.Fatal(err)
	}
	if queued, err := s.QueueReminder(ctx, uuid.New(), id, 7); err == nil || queued {
		t.Fatalf("refused by the database: %v %v", queued, err)
	}
}

func TestReminderLeadsToTheProductWhenItIsConfigured(t *testing.T) {
	e := newEnv(t)
	sender := &fakeSender{}
	s := newService(t, e, sender, testKeys(t, "k1", "k1"))
	var err error
	if s.links, err = mailer.NewLinks(map[string]string{"ozid": "https://id.example.com", "mail": "https://ozmail.example.com"}, false); err != nil {
		t.Fatal(err)
	}
	id, _ := makeUser(t, e, "owner@example.com")
	if _, err = s.QueueReminder(ctx, uuid.New(), id, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if m := sender.messages()[0]; !strings.Contains(m.Text, "https://ozmail.example.com/\n") {
		t.Fatalf("mail %s", m.Text)
	}
}

func TestReminderNeedsAnActiveAccountAndIsNeverLate(t *testing.T) {
	e := newEnv(t)
	sender := &fakeSender{}
	s := newService(t, e, sender, testKeys(t, "k1", "k1"))
	if queued, err := s.QueueReminder(ctx, uuid.New(), uuid.New(), 7); err != nil || queued {
		t.Fatalf("for nobody: %v %v", queued, err)
	}
	id, _ := makeUser(t, e, "owner@example.com")
	for _, days := range []int{0, -1, 31} {
		if _, err := s.QueueReminder(ctx, uuid.New(), id, days); err == nil {
			t.Errorf("%d days were accepted", days)
		}
	}
	// Disabled between queueing and sending.
	first := uuid.New()
	if _, err := s.QueueReminder(ctx, first, id, 7); err != nil {
		t.Fatal(err)
	}
	e.db.User.UpdateOneID(id).SetStatus(user.StatusDisabled).ExecX(ctx)
	if queued, err := s.QueueReminder(ctx, uuid.New(), id, 7); err != nil || queued {
		t.Fatalf("for a disabled account: %v %v", queued, err)
	}
	if _, err := s.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	assertFinal(t, job(t, e, first), mailjob.StatusCancelled, "account_changed")
	e.db.User.UpdateOneID(id).SetStatus(user.StatusActive).ExecX(ctx)
	// The queue stood still for a while: what ends may have been renewed since.
	second := uuid.New()
	if _, err := s.QueueReminder(ctx, second, id, 7); err != nil {
		t.Fatal(err)
	}
	e.advance(2 * time.Hour)
	if _, err := s.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	assertFinal(t, job(t, e, second), mailjob.StatusExpired, "job_expired")
	if n := sender.calls.Load(); n != 0 {
		t.Fatalf("%d mails", n)
	}
}
