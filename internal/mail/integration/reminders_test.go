package integration

import (
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/purchase"
)

// remind takes every due reminder and acknowledges it, and returns the days left it announces.
func (w *world) remind() []int {
	w.t.Helper()
	list, err := w.core.ClaimReminders(w.ctx(), 0)
	w.must(err)
	var out []int
	for _, r := range list {
		w.must(w.core.AckReminder(w.ctx(), r.ID))
		out = append(out, r.DaysLeft)
	}
	return out
}

func (w *world) wantDays(when string, want ...int) {
	w.t.Helper()
	got := w.remind()
	if len(got) != len(want) || (len(want) == 1 && got[0] != want[0]) {
		w.t.Fatalf("%s: reminders %v, want %v", when, got, want)
	}
}

// 30, 7 and 1 days before the end, once each; a renewal starts over.
func TestRemindersBeforeTheEnd(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "mia", 90*day)
	w.wantDays("90 days ahead")
	w.clock.advance(60*day - time.Second)
	w.wantDays("just over 30 days ahead")
	w.clock.advance(time.Second)
	w.wantDays("30 days ahead", 30)
	w.wantDays("right after")
	w.clock.advance(5 * day)
	w.wantDays("25 days ahead")
	w.clock.advance(18 * day)
	w.wantDays("7 days ahead", 7)
	w.clock.advance(6*day + time.Hour)
	w.wantDays("on the last day", 1)
	w.wantDays("right after")
	o := w.get(id).Edges.Order
	w.must(w.core.ExtendOrder(w.ctx(), w.admin, o.ID, o.Revision, o.ExpiresAt.Add(60*day)))
	w.wantDays("renewed")
	w.clock.advance(31 * day)
	w.wantDays("the new end", 30)
	w.clock.advance(100 * day)
	w.tick()
	w.wantDays("after the end")
}

// After an outage only the closest stage is announced, and a stage from before the order is not.
func TestRemindersSkipWhatIsOver(t *testing.T) {
	w := newWorld(t, 5)
	w.provisioned(uuid.NewString(), "nele", 40*day)
	w.clock.advance(35 * day)
	w.wantDays("5 days ahead, never asked before", 5)
	w.provisioned(uuid.NewString(), "otto", 20*day)
	w.wantDays("an order shorter than 30 days")
}

func TestRemindersAreHandedOutUntilAcknowledged(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	id := w.provisioned(user, "paul", 31*day)
	w.clock.advance(2 * day)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var claimed []core.DueReminder
	for range 4 {
		wg.Go(func() {
			list, err := w.core.ClaimReminders(w.ctx(), 10)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			claimed = append(claimed, list...)
			mu.Unlock()
		})
	}
	wg.Wait()
	if len(claimed) != 1 || claimed[0].UserID != user {
		t.Fatalf("claimed %+v", claimed)
	}
	// Whoever claimed it died: it is handed out again under the same ID, so usersrv sends it once.
	w.clock.advance(6 * time.Minute)
	again, err := w.core.ClaimReminders(w.ctx(), 10)
	if err != nil || len(again) != 1 || again[0].ID != claimed[0].ID {
		t.Fatalf("after the lease %+v %v", again, err)
	}
	// Renewed before the lease ended: the old one is not handed out any more.
	o := w.get(id).Edges.Order
	w.must(w.core.ExtendOrder(w.ctx(), w.admin, o.ID, o.Revision, o.ExpiresAt.Add(365*day)))
	w.clock.advance(6 * time.Minute)
	w.wantDays("renewed")
	w.refused(w.core.AckReminder(w.ctx(), uuid.NewString()), "not_found")
}

// Nobody is reminded of a mailbox that is not in use, or after the account is closed.
func TestRemindersOnlyForMailboxesInUse(t *testing.T) {
	w := newWorld(t, 5)
	stopped := w.provisioned(uuid.NewString(), "quinn", 31*day)
	w.must(w.core.Suspend(w.ctx(), w.admin, stopped, w.get(stopped).Revision))
	leaver := uuid.NewString()
	w.provisioned(leaver, "rosa", 31*day)
	w.must(w.core.CloseAccount(w.ctx(), leaver))
	w.clock.advance(2 * day)
	w.wantDays("none in use")
}

// Scenario 20 for mail: seven days for a new mailbox, until the new period begins for a renewal, and
// only the latest purchase of an order.
func TestRefundTerms(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	terms := func(p *ent.Purchase) core.RefundTerms {
		t.Helper()
		got, err := w.core.RefundTerms(w.ctx(), p.ID)
		w.must(err)
		return got
	}
	want := func(when string, p *ent.Purchase, refundable, within bool) {
		t.Helper()
		if got := terms(p); got.Refundable != refundable || got.WithinPolicy != within || !got.Delivered {
			t.Fatalf("%s: %+v", when, got)
		}
	}
	first, box := w.bought(user, "sam", 1)
	want("right after the delivery", first, true, true)
	w.clock.advance(7*day - time.Second)
	want("in the last second", first, true, true)
	w.clock.advance(time.Second)
	want("after seven days", first, true, false)
	if got := terms(first); got.MailboxID != box || got.Renewal || !got.PolicyEndsAt.Equal(first.FulfilledAt.Add(7*day)) {
		t.Fatalf("terms %+v", got)
	}

	second := w.settle(w.buy(user, renewal(box, 1)), core.PaymentPaid, core.Delivered, "")
	want("a renewal long before its period", second, true, true)
	want("the purchase before it", first, false, false)
	w.clock.advance(360 * day)
	want("the period has begun", second, true, false)

	w.clock.advance(400 * day)
	w.tick()
	late := w.settle(w.buy(user, renewal(box, 1)), core.PaymentPaid, core.Delivered, "")
	want("the renewal of an expired mailbox", late, true, false)
	w.settle(late, core.PaymentRefunded, core.Delivered, "")
	want("the one before is the latest again", second, true, false)

	// Never delivered: always.
	unpaid := w.buy(uuid.NewString(), newBox(w.forSale(mainDomain), "tess", 1))
	if got := terms(unpaid); got.Delivered || !got.Refundable || !got.WithinPolicy {
		t.Fatalf("terms %+v", got)
	}
	_, err := w.core.RefundTerms(w.ctx(), uuid.NewString())
	w.refused(err, "not_found")
	if n := w.db.Purchase.Query().Where(purchase.StatusEQ(purchase.StatusRefunded)).CountX(w.ctx()); n != 1 {
		t.Fatalf("%d refunded", n)
	}
}
