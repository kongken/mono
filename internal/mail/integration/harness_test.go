// Package integration runs the mail core on a real PostgreSQL against the local fake of Google.
// The tests follow the acceptance scenarios of docs/mail/spec.md.
package integration

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/mail/config"
	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/hosteddomain"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/plan"
	"github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/mail/limits"
	"github.com/kongken/mono/internal/mail/managed"
	"github.com/kongken/mono/internal/mail/testutil"
)

const (
	mainDomain  = "mail.example.test"
	otherDomain = "other.example.test"
	day         = 24 * time.Hour
)

type clock struct {
	mu sync.Mutex
	at time.Time
}

func (c *clock) now() time.Time          { c.mu.Lock(); defer c.mu.Unlock(); return c.at }
func (c *clock) advance(d time.Duration) { c.mu.Lock(); c.at = c.at.Add(d); c.mu.Unlock() }

type world struct {
	t     *testing.T
	db    *ent.Client
	sql   *sql.DB
	fake  *fakegoogle.Server
	clock *clock
	core  *core.Service
	// cfg are the mail domains of an old configuration; they are imported once.
	cfg   []config.Domain
	admin core.Actor
}

// newWorld starts the core on an empty database: two hosted domains with room for `max` accounts each.
func newWorld(t *testing.T, max int) *world {
	t.Helper()
	t.Parallel() // every world has a schema, a Redis prefix and a fake of its own
	db, conn := testutil.DB(t)
	w := &world{t: t, db: db, sql: conn, fake: fakegoogle.New(t), clock: &clock{at: time.Now().UTC().Truncate(time.Second)}, admin: core.Admin(uuid.NewString())}
	w.cfg = []config.Domain{
		{Domain: mainDomain, AdminSubject: fakegoogle.AdminSubject, MaxAccounts: max},
		{Domain: otherDomain, AdminSubject: fakegoogle.AdminSubject, MaxAccounts: max},
	}
	w.restart()
	return w
}

// instance builds one more process of the service on the same database.
func (w *world) instance() *core.Service {
	rdb, prefix := testutil.Redis(w.t)
	return core.New(w.db, w.fake.Client(w.t, managed.New(managed.DB{Client: w.db})), limits.New(rdb, prefix), core.WithClock(w.clock.now))
}

// restart builds the service again on the same database, as a new process would.
func (w *world) restart() {
	w.t.Helper()
	w.core = w.instance()
	w.must(w.core.ImportDomains(w.ctx(), w.cfg))
}

// hosted returns a hosted domain.
func (w *world) hosted(name string) core.HostedDomain {
	w.t.Helper()
	d, err := w.core.HostedDomain(w.ctx(), name)
	w.must(err)
	return d
}

// configure changes the settings of a hosted domain as an administrator does.
func (w *world) configure(name string, change func(*core.HostedDomainInput)) error {
	d := w.hosted(name)
	in := core.HostedDomainInput{AdminSubject: d.AdminSubject, MaxAccounts: d.MaxAccounts, Enabled: d.Enabled}
	change(&in)
	_, err := w.core.UpdateHostedDomain(w.ctx(), w.admin, name, d.Revision, in)
	return err
}

// forget makes a domain unmanaged although things depend on it, which no administrator can: the way
// it is when a domain had left the configuration before the settings moved into the database.
func (w *world) forget(name string) {
	w.t.Helper()
	w.must(w.db.HostedDomain.UpdateOneID(name).SetStatus(hosteddomain.StatusUnmanaged).Exec(w.ctx()))
}

func (w *world) ctx() context.Context { return w.t.Context() }

func (w *world) plan(kind plan.Kind, domain string) *ent.Plan {
	w.t.Helper()
	p, err := w.core.CreatePlan(w.ctx(), w.admin, uuid.NewString(), core.PlanInput{Kind: kind, Name: "测试套餐", Domain: domain, PriceMinor: 1200, Currency: "CNY", MaxMailboxes: 3})
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) grantOn(p *ent.Plan, user, local string, term time.Duration) (string, error) {
	return w.core.GrantMailbox(w.ctx(), w.admin, uuid.NewString(), core.GrantInput{UserID: user, PlanID: p.ID, LocalPart: local, ExpiresAt: w.clock.now().Add(term)})
}

// grant registers a mailbox on the main domain; provisioned also runs the worker.
func (w *world) grant(user, local string, term time.Duration) string {
	w.t.Helper()
	id, err := w.grantOn(w.plan(plan.KindMailbox, mainDomain), user, local, term)
	if err != nil {
		w.t.Fatal(err)
	}
	return id
}

func (w *world) provisioned(user, local string, term time.Duration) string {
	w.t.Helper()
	id := w.grant(user, local, term)
	w.tick()
	if got := w.get(id); got.Status != mailbox.StatusActive {
		w.t.Fatalf("provisioning ended as %s (%s)", got.Status, got.LastErrorCode)
	}
	return id
}

func (w *world) tick() {
	w.t.Helper()
	if err := w.core.Tick(w.ctx()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) get(id string) *ent.Mailbox {
	w.t.Helper()
	m, err := w.db.Mailbox.Query().Where(mailbox.ID(id)).WithOrder().Only(w.ctx())
	if err != nil {
		w.t.Fatal(err)
	}
	return m
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) refused(err error, reason string) {
	w.t.Helper()
	var e *core.Error
	if !errors.As(err, &e) || e.Reason != reason {
		w.t.Fatalf("got %v (%s), want the refusal %s", err, core.ReasonOf(err), reason)
	}
}

func (w *world) status(id string, want mailbox.Status) *ent.Mailbox {
	w.t.Helper()
	m := w.get(id)
	if m.Status != want {
		w.t.Fatalf("mailbox is %s (%s), want %s", m.Status, m.LastErrorCode, want)
	}
	return m
}

func (w *world) account(email string) fakegoogle.User {
	w.t.Helper()
	u, ok := w.fake.UserByEmail(email)
	if !ok {
		w.t.Fatalf("no Workspace account for %s", email)
	}
	return u
}
