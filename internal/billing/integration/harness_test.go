// Package integration runs the billing core on a real PostgreSQL against the local fake of Stripe.
// The scenario numbers are those of docs/billing/spec.md.
package integration

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/billing/core"
	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/settlement"
	"github.com/kongken/mono/internal/billing/fakestripe"
	"github.com/kongken/mono/internal/billing/testutil"
)

const product = "mail"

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
	fake  *fakestripe.Server
	clock *clock
	core  *core.Service
	admin core.Actor
}

func newWorld(t *testing.T) *world {
	t.Helper()
	t.Parallel() // every world has a schema and a fake of its own
	return sequentialWorld(t)
}

func sequentialWorld(t *testing.T) *world {
	t.Helper()
	db, conn := testutil.DB(t)
	w := &world{t: t, db: db, sql: conn, fake: fakestripe.New(t), clock: &clock{at: time.Now().UTC().Truncate(time.Second)}, admin: core.Admin(uuid.NewString())}
	w.fake.SetClock(w.clock.now)
	w.restart()
	return w
}

// restart builds the service again on the same database, as a new process would.
func (w *world) restart() {
	w.core = core.New(w.db, w.fake.Client(w.t), w.fake.Credentials().Live, core.WithClock(w.clock.now))
}

func (w *world) ctx() context.Context { return w.t.Context() }

func (w *world) input(reference string) core.PaymentInput {
	return core.PaymentInput{Product: product, Reference: reference, AmountMinor: 4321, Currency: "USD", Description: "测试套餐",
		SuccessURL: "https://mail-web.example.test/purchases/" + reference + "/return", CancelURL: "https://mail-web.example.test/purchases/" + reference,
		PayBy: w.clock.now().Add(time.Hour)}
}

// open registers a payment of a new user and returns it with its checkout page.
func (w *world) open() (*ent.Payment, fakestripe.Session) {
	w.t.Helper()
	p, url, err := w.core.CreatePayment(w.ctx(), uuid.NewString(), w.input(uuid.NewString()))
	w.must(err)
	sess, ok := w.fake.ByReference(p.ID)
	if !ok || url != sess.URL() || p.Status != payment.StatusOpen || p.ProviderSessionID != sess.ID {
		w.t.Fatalf("payment %+v with page %q", p, url)
	}
	return p, sess
}

// paid is a payment that is paid and known to be.
func (w *world) paid() *ent.Payment {
	w.t.Helper()
	p, sess := w.open()
	w.fake.Pay(sess.ID)
	w.deliver(w.fake.Events()...)
	w.tick()
	return w.status(p.ID, payment.StatusPaid)
}

// deliver sends webhooks.
func (w *world) deliver(events ...fakestripe.Event) {
	w.t.Helper()
	for _, e := range events {
		w.must(w.core.Ingest(w.ctx(), e.Payload, w.fake.Signature(e.Payload)))
	}
}

func (w *world) tick() { w.t.Helper(); w.must(w.core.Tick(w.ctx())) }

func (w *world) get(id string) *ent.Payment {
	w.t.Helper()
	p, err := w.core.Payment(w.ctx(), id)
	w.must(err)
	return p
}

func (w *world) status(id string, want payment.Status) *ent.Payment {
	w.t.Helper()
	p := w.get(id)
	if p.Status != want {
		w.t.Fatalf("payment is %s (%s, %s), want %s", p.Status, p.CloseReason, p.LastErrorCode, want)
	}
	return p
}

// kinds are the results queued for a payment.
func (w *world) kinds(id string) map[settlement.Kind]int {
	w.t.Helper()
	out := map[settlement.Kind]int{}
	for _, s := range w.get(id).Edges.Settlements {
		out[s.Kind]++
	}
	return out
}

// claim leases the due results.
func (w *world) claim() []*ent.Settlement {
	w.t.Helper()
	list, err := w.core.ClaimSettlements(w.ctx(), []string{product}, 0)
	w.must(err)
	return list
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
