package integration

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/order"
	"github.com/kongken/mono/internal/mail/ent/plan"
	"github.com/kongken/mono/internal/mail/ent/purchase"
	"github.com/kongken/mono/internal/mail/fakegoogle"
)

// price is the made-up price of a year in these tests.
const price = 4321

// forSale adds a plan users can buy and renew.
func (w *world) forSale(domain string) *ent.Plan {
	w.t.Helper()
	p, err := w.core.CreatePlan(w.ctx(), w.admin, uuid.NewString(), core.PlanInput{Kind: plan.KindMailbox, Name: "单个邮箱", Domain: domain, PriceMinor: price, Currency: "USD"})
	w.must(err)
	return w.edit(p, func(in *core.PlanInput) { in.Purchasable, in.Renewable = true, true })
}

func (w *world) edit(p *ent.Plan, f func(*core.PlanInput)) *ent.Plan {
	w.t.Helper()
	in := core.PlanInput{Name: p.Name, PriceMinor: p.PriceMinor, Currency: p.Currency, Active: p.Active, MaxMailboxes: p.MaxMailboxes, Purchasable: p.Purchasable, Renewable: p.Renewable}
	f(&in)
	p, err := w.core.UpdatePlan(w.ctx(), w.admin, p.ID, p.Revision, in)
	w.must(err)
	return p
}

func newBox(p *ent.Plan, local string, years int) core.PurchaseInput {
	return core.PurchaseInput{Kind: purchase.KindNew, PlanID: p.ID, LocalPart: local, Years: years, ExpectedAmount: p.PriceMinor * int64(years)}
}

func renewal(box string, years int) core.PurchaseInput {
	return core.PurchaseInput{Kind: purchase.KindRenew, MailboxID: box, Years: years, ExpectedAmount: price * int64(years)}
}

func (w *world) buy(user string, in core.PurchaseInput) *ent.Purchase {
	w.t.Helper()
	id, err := w.core.CreatePurchase(w.ctx(), user, uuid.NewString(), in)
	w.must(err)
	return w.purchase(id)
}

func (w *world) purchase(id string) *ent.Purchase {
	w.t.Helper()
	p, err := w.db.Purchase.Query().Where(purchase.ID(id)).WithOrder(func(q *ent.OrderQuery) { q.WithMailboxes() }).Only(w.ctx())
	w.must(err)
	return p
}

func result(p *ent.Purchase, kind core.SettlementKind) core.Settlement {
	pay := p.PaymentID
	if pay == "" {
		pay = uuid.NewSHA1(uuid.Nil, []byte(p.ID)).String() // one payment per purchase
	}
	return core.Settlement{PurchaseID: p.ID, PaymentID: pay, Kind: kind, AmountMinor: p.AmountMinor, Currency: p.Currency}
}

func (w *world) settle(p *ent.Purchase, kind core.SettlementKind, want core.Outcome, reason string) *ent.Purchase {
	w.t.Helper()
	outcome, why, err := w.core.SettlePurchase(w.ctx(), result(p, kind))
	w.must(err)
	if outcome != want || (reason != "" && why != reason) {
		w.t.Fatalf("settling as %s: %s (%s), want %s (%s)", kind, outcome, why, want, reason)
	}
	return w.purchase(p.ID)
}

// bought is a mailbox in use that was paid for.
func (w *world) bought(user, local string, years int) (*ent.Purchase, string) {
	w.t.Helper()
	p := w.buy(user, newBox(w.forSale(mainDomain), local, years))
	p = w.settle(p, core.PaymentPaid, core.Deferred, "provisioning")
	w.tick()
	w.settle(p, core.PaymentPaid, core.Delivered, "")
	box := p.Edges.Order.Edges.Mailboxes[0].ID
	w.status(box, mailbox.StatusActive)
	return p, box
}

func (w *world) want(p *ent.Purchase, status purchase.Status, reason string) *ent.Purchase {
	w.t.Helper()
	got := w.purchase(p.ID)
	if got.Status != status || got.ReasonCode != reason {
		w.t.Fatalf("purchase is %s (%s), want %s (%s)", got.Status, got.ReasonCode, status, reason)
	}
	return got
}

// Scenario 1: paid, one order, one mailbox, however often the result arrives.
func TestPaidPurchaseBecomesOneMailbox(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	pl := w.forSale(mainDomain)
	p := w.buy(user, newBox(pl, " Fiona ", 2))
	if p.AmountMinor != 2*price || p.LocalPart != "fiona" || p.OrderID != nil || !p.ReservedUntil.Equal(w.clock.now().Add(time.Hour)) {
		t.Fatalf("purchase %+v", p)
	}
	if n := w.db.Order.Query().CountX(w.ctx()); n != 0 {
		t.Fatal("an order exists before the payment")
	}
	w.clock.advance(20 * time.Minute)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if outcome, _, err := w.core.SettlePurchase(w.ctx(), result(p, core.PaymentPaid)); err != nil || outcome != core.Deferred {
				t.Errorf("%s %v", outcome, err)
			}
		})
	}
	wg.Wait()
	paidAt := w.clock.now()
	p = w.want(p, purchase.StatusFulfilled, "")
	w.tick()
	w.settle(p, core.PaymentPaid, core.Delivered, "")
	o := w.db.Order.Query().WithMailboxes().OnlyX(w.ctx())
	if len(o.Edges.Mailboxes) != 1 || !o.StartsAt.Equal(paidAt) || !o.ExpiresAt.Equal(paidAt.AddDate(2, 0, 0)) || o.PriceMinor != price || o.Currency != "USD" || *o.UserID != user {
		t.Fatalf("order %+v with %d mailboxes", o, len(o.Edges.Mailboxes))
	}
	m := w.status(o.Edges.Mailboxes[0].ID, mailbox.StatusActive)
	if m.Email != "fiona@"+mainDomain || len(w.fake.Users()) != 1 {
		t.Fatalf("mailbox %s, %d accounts", m.Email, len(w.fake.Users()))
	}
}

// The same mutation returns the same purchase, also after it was delivered and the address exists.
func TestCreatePurchaseIsRepeatable(t *testing.T) {
	w := newWorld(t, 5)
	user, in := uuid.NewString(), newBox(w.forSale(mainDomain), "gina", 1)
	var wg sync.WaitGroup
	ids := make([]string, 6)
	for i := range ids {
		wg.Go(func() {
			id, err := w.core.CreatePurchase(w.ctx(), user, "m-1", in)
			if err != nil {
				t.Error(err)
			}
			ids[i] = id
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("purchases %v", ids)
		}
	}
	w.settle(w.purchase(ids[0]), core.PaymentPaid, core.Deferred, "")
	w.tick()
	if id, err := w.core.CreatePurchase(w.ctx(), user, "m-1", in); err != nil || id != ids[0] {
		t.Fatalf("%s %v", id, err)
	}
	in.Years = 2
	_, err := w.core.CreatePurchase(w.ctx(), user, "m-1", in)
	w.refused(err, "mutation_reused")
}

func TestCreatePurchaseRefusals(t *testing.T) {
	w := newWorld(t, 5)
	pl := w.forSale(mainDomain)
	w.fake.AddUser(fakegoogle.User{Email: "taken@" + mainDomain})
	inactive := w.edit(w.forSale(mainDomain), func(in *core.PlanInput) { in.Active = false })
	closed := w.edit(w.forSale(mainDomain), func(in *core.PlanInput) { in.Purchasable = false })
	granted := w.plan(plan.KindMailbox, mainDomain)
	for _, c := range []struct {
		reason string
		in     core.PurchaseInput
	}{
		{"invalid_years", newBox(pl, "hugo", 0)},
		{"invalid_years", newBox(pl, "hugo", 4)},
		{"invalid_local_part", newBox(pl, "hu go", 1)},
		{"reserved_local_part", newBox(pl, "postmaster", 1)},
		{"plan_not_found", newBox(&ent.Plan{ID: uuid.NewString()}, "hugo", 1)},
		{"plan_not_for_sale", newBox(inactive, "hugo", 1)},
		{"plan_not_for_sale", newBox(closed, "hugo", 1)},
		{"plan_not_for_sale", newBox(granted, "hugo", 1)},
		// Workspace has the address, although this service does not know it.
		{"address_in_use", newBox(pl, "taken", 1)},
		{"invalid_purchase_kind", core.PurchaseInput{PlanID: pl.ID, LocalPart: "hugo", Years: 1, ExpectedAmount: price}},
	} {
		_, err := w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), c.in)
		w.refused(err, c.reason)
	}
	// Without an answer from Google nothing is sold.
	w.fake.FailWith(func(fakegoogle.Request) int { return http.StatusServiceUnavailable })
	_, err := w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(pl, "hugo", 1))
	w.refused(err, "provider_unavailable")
	if n := w.db.Purchase.Query().CountX(w.ctx()); n != 0 {
		t.Fatalf("%d purchases were left behind", n)
	}
}

// Scenario 5: the last place and one address have one winner, among buyers and against an
// administrator.
func TestReservationsAndGrantsShareTheLimit(t *testing.T) {
	w := newWorld(t, 3)
	pl := w.forSale(mainDomain)
	granted := w.plan(plan.KindMailbox, mainDomain)
	w.buy(uuid.NewString(), newBox(pl, "first", 1))
	w.buy(uuid.NewString(), newBox(pl, "second", 1))
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	refusals := map[string]int{}
	count := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if err == nil {
			won++
			return
		}
		refusals[core.ReasonOf(err)]++
	}
	for i := range 6 {
		wg.Go(func() {
			_, err := w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(pl, string(rune('a'+i))+"last", 1))
			count(err)
		})
		wg.Go(func() {
			_, err := w.grantOn(granted, uuid.NewString(), string(rune('a'+i))+"grant", 30*day)
			count(err)
		})
	}
	wg.Wait()
	if won != 1 || refusals["domain_full"] != 11 {
		t.Fatalf("%d got the last place, refusals %v", won, refusals)
	}
	usage, err := w.core.DomainUsage(w.ctx())
	w.must(err)
	if usage[0].Used != 3 || usage[0].Reserved < 2 {
		t.Fatalf("usage %+v", usage[0])
	}
	offers, err := w.core.Offers(w.ctx())
	if err != nil || len(offers) != 1 || offers[0].Unavailable != "domain_full" {
		t.Fatalf("offers %+v %v", offers, err)
	}
	// Another domain is not affected; there, one address has one buyer.
	other := w.forSale(otherDomain)
	won, refusals = 0, map[string]int{}
	for range 5 {
		wg.Go(func() {
			_, err := w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(other, "same", 1))
			count(err)
		})
	}
	wg.Wait()
	if won != 1 || refusals["address_in_use"] != 4 {
		t.Fatalf("%d got the address, refusals %v", won, refusals)
	}
	_, err = w.grantOn(w.plan(plan.KindMailbox, otherDomain), uuid.NewString(), "same", 30*day)
	w.refused(err, "address_in_use")
}

func TestOneUnpaidPurchasePerUser(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	a, b := w.forSale(mainDomain), w.forSale(otherDomain)
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := range 6 {
		wg.Go(func() {
			_, err := w.core.CreatePurchase(w.ctx(), user, uuid.NewString(), newBox([]*ent.Plan{a, b}[i%2], "ivy"+string(rune('a'+i)), 1))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				won++
			} else if core.ReasonOf(err) != "purchase_pending" {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("%d unpaid purchases", won)
	}
}

// Scenario 6: cancelled, reported as closed or simply over time, the place and the address are free.
func TestUnpaidPurchasesMakeWay(t *testing.T) {
	w := newWorld(t, 1)
	pl := w.forSale(mainDomain)
	blocked := func() {
		t.Helper()
		_, err := w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(pl, "other", 1))
		w.refused(err, "domain_full")
	}
	first := uuid.NewString()
	p := w.buy(first, newBox(pl, "jan", 1))
	blocked()
	w.must(w.core.CancelPurchase(w.ctx(), first, p.ID))
	w.want(p, purchase.StatusClosed, "cancelled")
	p = w.buy(first, newBox(pl, "jan", 1)) // the same user and address again
	w.settle(p, core.PaymentClosed, core.Delivered, "")
	w.settle(p, core.PaymentClosed, core.Delivered, "")
	w.want(p, purchase.StatusClosed, "expired")
	p = w.buy(uuid.NewString(), newBox(pl, "jan", 1))
	blocked()
	w.clock.advance(core.ReservationTime)
	// Not even the sweeper is needed.
	next := w.buy(uuid.NewString(), newBox(pl, "jan", 1))
	w.want(p, purchase.StatusClosed, "expired")
	w.clock.advance(core.ReservationTime)
	w.tick()
	w.want(next, purchase.StatusClosed, "expired")
	if n := w.db.Order.Query().CountX(w.ctx()); n != 0 {
		t.Fatalf("%d orders without a payment", n)
	}
}

// Scenario 8: paid after the reservation ended. Free: delivered; taken or full: rejected, no order.
func TestLatePayments(t *testing.T) {
	w := newWorld(t, 3)
	pl := w.forSale(mainDomain)
	late := w.buy(uuid.NewString(), newBox(pl, "kim", 1))
	w.clock.advance(core.ReservationTime)
	w.tick()
	w.settle(late, core.PaymentPaid, core.Deferred, "")
	w.want(late, purchase.StatusFulfilled, "")

	taken := w.buy(uuid.NewString(), newBox(pl, "lee", 1))
	w.clock.advance(core.ReservationTime)
	winner := w.buy(uuid.NewString(), newBox(pl, "lee", 1))
	w.settle(taken, core.PaymentPaid, core.Rejected, "address_in_use")
	w.settle(taken, core.PaymentPaid, core.Rejected, "address_in_use") // asking again changes nothing
	w.settle(winner, core.PaymentPaid, core.Deferred, "")
	if n := w.db.Order.Query().CountX(w.ctx()); n != 2 {
		t.Fatalf("%d orders", n)
	}
	got := w.settle(taken, core.PaymentRefunded, core.Delivered, "")
	if got.Status != purchase.StatusRefunded || got.OrderID != nil {
		t.Fatalf("after the refund %+v", got)
	}
}

func TestLatePaymentForAFullDomain(t *testing.T) {
	w := newWorld(t, 2)
	pl := w.forSale(mainDomain)
	late := w.buy(uuid.NewString(), newBox(pl, "max", 1))
	w.clock.advance(core.ReservationTime)
	w.buy(uuid.NewString(), newBox(pl, "nia", 1))
	w.buy(uuid.NewString(), newBox(pl, "oda", 1))
	w.settle(late, core.PaymentPaid, core.Rejected, "domain_full")
	w.want(late, purchase.StatusRejected, "domain_full")
	if n := w.db.Order.Query().CountX(w.ctx()); n != 0 {
		t.Fatalf("%d orders", n)
	}
}

// A reservation that still runs is honoured even when the limit was lowered meanwhile.
func TestReservedPlaceIsHonoured(t *testing.T) {
	w := newWorld(t, 2)
	pl := w.forSale(mainDomain)
	a, b := w.buy(uuid.NewString(), newBox(pl, "pia", 1)), w.buy(uuid.NewString(), newBox(pl, "quin", 1))
	w.must(w.configure(mainDomain, func(in *core.HostedDomainInput) { in.MaxAccounts = 1 }))
	w.settle(a, core.PaymentPaid, core.Deferred, "")
	w.settle(b, core.PaymentPaid, core.Deferred, "")
}

// Amount, currency and payment must be those of the purchase.
func TestMismatchingPaymentsAreNotDelivered(t *testing.T) {
	w := newWorld(t, 5)
	p := w.buy(uuid.NewString(), newBox(w.forSale(mainDomain), "rob", 1))
	good := result(p, core.PaymentPaid)
	for name, change := range map[string]func(*core.Settlement){
		"amount_mismatch":    func(s *core.Settlement) { s.AmountMinor-- },
		"purchase_not_found": func(s *core.Settlement) { s.PurchaseID = uuid.NewString() },
	} {
		in := good
		change(&in)
		if outcome, reason, err := w.core.SettlePurchase(w.ctx(), in); err != nil || outcome != core.Mismatch || reason != name {
			t.Errorf("%s: %s (%s) %v", name, outcome, reason, err)
		}
	}
	in := good
	in.Currency = "EUR"
	if outcome, _, _ := w.core.SettlePurchase(w.ctx(), in); outcome != core.Mismatch {
		t.Error("another currency was accepted")
	}
	w.want(p, purchase.StatusAwaitingPayment, "")
	w.settle(p, core.PaymentPaid, core.Deferred, "")
	in = good
	in.PaymentID = uuid.NewString()
	if outcome, reason, _ := w.core.SettlePurchase(w.ctx(), in); outcome != core.Mismatch || reason != "payment_mismatch" {
		t.Errorf("a second payment: %s (%s)", outcome, reason)
	}
	// Once that money is gone again, or never came, nothing is left to put right.
	for _, kind := range []core.SettlementKind{core.PaymentRefunded, core.PaymentClosed} {
		in.Kind = kind
		if outcome, reason, err := w.core.SettlePurchase(w.ctx(), in); err != nil || outcome != core.Delivered {
			t.Errorf("a second payment, %s: %s (%s) %v", kind, outcome, reason, err)
		}
	}
	w.want(p, purchase.StatusFulfilled, "")
	for kind, want := range map[core.SettlementKind]purchase.Status{core.PaymentRefunded: purchase.StatusRefunded, core.PaymentClosed: purchase.StatusClosed} {
		other := w.buy(uuid.NewString(), newBox(w.forSale(otherDomain), "rob"+string(kind[0]), 1))
		in = result(other, kind)
		in.AmountMinor--
		if outcome, reason, err := w.core.SettlePurchase(w.ctx(), in); err != nil || outcome != core.Delivered {
			t.Errorf("another amount, %s: %s (%s) %v", kind, outcome, reason, err)
		}
		if got := w.purchase(other.ID); got.Status != want {
			t.Errorf("another amount, %s: purchase is %s", kind, got.Status)
		}
	}
}

// Scenario 9: an active order runs on from its end, an expired one from now and its mailbox comes
// back, and one an administrator stopped cannot be renewed.
func TestRenewals(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	_, box := w.bought(user, "sue", 1)
	ends := w.get(box).Edges.Order.ExpiresAt
	offers, err := w.core.RenewalOffer(w.ctx(), user, box)
	if err != nil || len(offers) != 1 || !offers[0].Terms[1].ExpiresAt.Equal(ends.AddDate(2, 0, 0)) || offers[0].Terms[1].AmountMinor != 2*price {
		t.Fatalf("offer %+v %v", offers, err)
	}
	p := w.buy(user, renewal(box, 2))
	_, err = w.core.CreatePurchase(w.ctx(), user, uuid.NewString(), renewal(box, 1))
	w.refused(err, "purchase_pending")
	p = w.settle(p, core.PaymentPaid, core.Delivered, "")
	w.settle(p, core.PaymentPaid, core.Delivered, "")
	if got := w.get(box).Edges.Order.ExpiresAt; !got.Equal(ends.AddDate(2, 0, 0)) || !p.PeriodStartsAt.Equal(ends) {
		t.Fatalf("runs until %s from %s", got, ends)
	}

	// Expired: suspended at Google, renewed, usable again, counted from now.
	w.clock.advance(4 * 366 * day)
	w.tick()
	w.status(box, mailbox.StatusExpired)
	if !w.account("sue@" + mainDomain).Suspended {
		t.Fatal("the expired account is not suspended")
	}
	p = w.buy(user, renewal(box, 1))
	w.settle(p, core.PaymentPaid, core.Delivered, "")
	w.tick()
	if m := w.status(box, mailbox.StatusActive); !m.Edges.Order.ExpiresAt.Equal(w.clock.now().AddDate(1, 0, 0)) || m.Edges.Order.Status != order.StatusActive || m.DeleteAfter != nil {
		t.Fatalf("mailbox %+v order %+v", m, m.Edges.Order)
	}
	if w.account("sue@" + mainDomain).Suspended {
		t.Fatal("the account is still suspended")
	}

	// Stopped by an administrator while the renewal is being paid: rejected, nothing changes.
	p = w.buy(user, renewal(box, 1))
	m := w.get(box)
	w.must(w.core.Suspend(w.ctx(), w.admin, box, m.Revision))
	w.settle(p, core.PaymentPaid, core.Rejected, "not_renewable")
	if got := w.get(box); got.Status != mailbox.StatusSuspended || !got.Edges.Order.ExpiresAt.Equal(m.Edges.Order.ExpiresAt) {
		t.Fatalf("mailbox %+v", got)
	}
	_, err = w.core.CreatePurchase(w.ctx(), user, uuid.NewString(), renewal(box, 1))
	w.refused(err, "not_renewable")
	if offers, err = w.core.RenewalOffer(w.ctx(), user, box); err != nil || len(offers) != 0 {
		t.Fatalf("offer %+v %v", offers, err)
	}
	m = w.get(box)
	w.must(w.core.Cancel(w.ctx(), w.admin, box, m.Revision))
	_, err = w.core.CreatePurchase(w.ctx(), user, uuid.NewString(), renewal(box, 1))
	w.refused(err, "not_renewable")
	// Somebody else's mailbox does not exist.
	_, err = w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), renewal(box, 1))
	w.refused(err, "not_found")
	_, err = w.core.RenewalOffer(w.ctx(), uuid.NewString(), box)
	w.refused(err, "not_found")
}

// A plan that is no longer sold can still be renewed, and only while renewable is on. A granted
// mailbox is renewed like a bought one when its plan allows it.
func TestRenewingHasItsOwnSwitch(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	pl := w.edit(w.forSale(mainDomain), func(in *core.PlanInput) { in.Purchasable = false })
	box, err := w.grantOn(pl, user, "tom", 30*day)
	w.must(err)
	_, err = w.core.CreatePurchase(w.ctx(), user, uuid.NewString(), renewal(box, 1))
	w.refused(err, "not_renewable") // not in use yet
	w.tick()
	p := w.buy(user, renewal(box, 1))
	w.must(w.core.CancelPurchase(w.ctx(), user, p.ID))
	w.edit(pl, func(in *core.PlanInput) { in.Renewable = false })
	_, err = w.core.CreatePurchase(w.ctx(), user, uuid.NewString(), renewal(box, 1))
	w.refused(err, "not_renewable")
}

func TestCalendarYears(t *testing.T) {
	w := newWorld(t, 5)
	at := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 30, 0, 0, time.UTC) }
	w.clock.at = at(2028, time.February, 29)
	user := uuid.NewString()
	p, box := w.bought(user, "uma", 1)
	if got := *p.PeriodEndsAt; !got.Equal(at(2029, time.February, 28)) {
		t.Fatalf("one year from 29 February ends %s", got)
	}
	w.settle(w.buy(user, renewal(box, 3)), core.PaymentPaid, core.Delivered, "")
	if got := w.get(box).Edges.Order.ExpiresAt; !got.Equal(at(2032, time.February, 28)) {
		t.Fatalf("three more years end %s", got)
	}
	w.settle(w.buy(user, renewal(box, 3)), core.PaymentPaid, core.Delivered, "")
	w.settle(w.buy(user, renewal(box, 2)), core.PaymentPaid, core.Delivered, "")
	// 2037 now; two more years would be past the ten year limit.
	_, err := w.core.CreatePurchase(w.ctx(), user, uuid.NewString(), renewal(box, 2))
	w.refused(err, "term_too_long")
	if offers, err := w.core.RenewalOffer(w.ctx(), user, box); err != nil || len(offers[0].Terms) != 1 {
		t.Fatalf("offer %+v %v", offers, err)
	}
}

// Scenario 10: the amount is the server's, fixed when the purchase is made.
func TestAmountsAreFixedByTheServer(t *testing.T) {
	w := newWorld(t, 5)
	pl := w.forSale(mainDomain)
	in := newBox(pl, "vera", 2)
	in.ExpectedAmount = 1
	_, err := w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), in)
	w.refused(err, "price_changed")
	p := w.buy(uuid.NewString(), newBox(pl, "vera", 2))
	w.edit(pl, func(in *core.PlanInput) { in.PriceMinor = 99_999; in.Purchasable = false })
	p = w.settle(p, core.PaymentPaid, core.Deferred, "")
	if p.AmountMinor != 2*price || p.Edges.Order.PriceMinor != price {
		t.Fatalf("paid %d, order at %d", p.AmountMinor, p.Edges.Order.PriceMinor)
	}
	_, err = w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(pl, "wim", 1))
	w.refused(err, "plan_not_for_sale")
}

// Scenarios 17 and 19: nothing is for sale until an administrator says so, and a custom domain never.
func TestSwitches(t *testing.T) {
	w := newWorld(t, 5)
	pl, err := w.core.CreatePlan(w.ctx(), w.admin, uuid.NewString(), core.PlanInput{Kind: plan.KindMailbox, Name: "x", Domain: mainDomain, PriceMinor: price, Currency: "USD", Purchasable: true, Renewable: true})
	w.must(err)
	if offers, err := w.core.Offers(w.ctx()); err != nil || len(offers) != 0 || pl.Purchasable || pl.Renewable {
		t.Fatalf("a new plan is for sale: %+v %v", offers, err)
	}
	_, err = w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(pl, "xia", 1))
	w.refused(err, "plan_not_for_sale")
	custom, err := w.core.CreatePlan(w.ctx(), w.admin, uuid.NewString(), core.PlanInput{Kind: plan.KindCustomDomain, Name: "y", Domain: mainDomain, PriceMinor: price, Currency: "USD", MaxMailboxes: 3})
	w.must(err)
	for _, on := range []func(*core.PlanInput){func(in *core.PlanInput) { in.Purchasable = true }, func(in *core.PlanInput) { in.Renewable = true }} {
		for _, c := range []struct {
			plan   *ent.Plan
			change func(*core.PlanInput)
		}{
			{custom, func(*core.PlanInput) {}},
			{pl, func(in *core.PlanInput) { in.Currency = "CNY" }},
			{pl, func(in *core.PlanInput) { in.PriceMinor = 0 }},
		} {
			in := core.PlanInput{Name: "z", PriceMinor: price, Currency: "USD", MaxMailboxes: 3, Active: true}
			on(&in)
			c.change(&in)
			_, err = w.core.UpdatePlan(w.ctx(), w.admin, c.plan.ID, c.plan.Revision, in)
			w.refused(err, "plan_not_sellable")
		}
	}
	_, err = w.core.CreatePurchase(w.ctx(), uuid.NewString(), uuid.NewString(), newBox(custom, "xia", 1))
	w.refused(err, "plan_not_for_sale")
	// Not even with the switch forced on in the database.
	if err = w.db.Plan.UpdateOneID(custom.ID).SetPurchasable(true).Exec(w.ctx()); err == nil {
		t.Fatal("the database let a custom domain be sold")
	}
	// A mailbox on a custom domain is not renewed on its own.
	user := uuid.NewString()
	box := w.box(user, w.activeDomain(user, own, 90*day), "yan")
	_, err = w.core.CreatePurchase(w.ctx(), user, uuid.NewString(), renewal(box, 1))
	w.refused(err, "not_renewable")
	if offers, err := w.core.RenewalOffer(w.ctx(), user, box); err != nil || len(offers) != 0 {
		t.Fatalf("offer %+v %v", offers, err)
	}
}

// The address is taken at Google when the account is made: everything ends and the money goes back,
// and the account that was there is not touched.
func TestAddressTakenAfterPayment(t *testing.T) {
	w := newWorld(t, 5)
	p := w.buy(uuid.NewString(), newBox(w.forSale(mainDomain), "zoe", 1))
	before := w.fake.AddUser(fakegoogle.User{Email: "zoe@" + mainDomain, GivenName: "Zoe"})
	p = w.settle(p, core.PaymentPaid, core.Deferred, "")
	w.tick()
	w.settle(p, core.PaymentPaid, core.Rejected, "address_taken")
	p = w.want(p, purchase.StatusRejected, "address_taken")
	if m := p.Edges.Order.Edges.Mailboxes[0]; m.Status != mailbox.StatusDeleted || p.Edges.Order.Status != order.StatusCancelled {
		t.Fatalf("mailbox %s, order %s", m.Status, p.Edges.Order.Status)
	}
	if after := w.account(before.Email); after != before {
		t.Fatal("the account that was there changed")
	}
	w.settle(p, core.PaymentRefunded, core.Delivered, "")
	w.want(p, purchase.StatusRefunded, "address_taken")
}

// Google is only unavailable: nothing is refunded by itself, and a retry by an administrator still
// delivers, or finds the address taken.
func TestProvisioningOutageAfterPayment(t *testing.T) {
	w := newWorld(t, 5)
	pl := w.forSale(mainDomain)
	good, bad := w.buy(uuid.NewString(), newBox(pl, "abe", 1)), w.buy(uuid.NewString(), newBox(pl, "bea", 1))
	good, bad = w.settle(good, core.PaymentPaid, core.Deferred, ""), w.settle(bad, core.PaymentPaid, core.Deferred, "")
	w.fake.FailWith(func(fakegoogle.Request) int { return http.StatusServiceUnavailable })
	for range 12 {
		w.tick()
		w.clock.advance(20 * time.Minute)
	}
	w.settle(good, core.PaymentPaid, core.Deferred, "provisioning_failed")
	w.fake.FailWith(nil)
	w.fake.AddUser(fakegoogle.User{Email: "bea@" + mainDomain})
	for _, p := range []*ent.Purchase{good, bad} {
		m := p.Edges.Order.Edges.Mailboxes[0]
		w.must(w.core.RetryProvision(w.ctx(), w.admin, m.ID, w.get(m.ID).Revision))
	}
	w.tick()
	w.settle(good, core.PaymentPaid, core.Delivered, "")
	w.settle(bad, core.PaymentPaid, core.Rejected, "address_taken")
}

// The address is held by a group: no account has it, so it could be sold, and Google refuses it for good.
// That is a taken address too, and the money goes back; what an administrator granted just fails.
func TestAddressHeldByAGroup(t *testing.T) {
	w := newWorld(t, 5)
	for _, name := range []string{"team", "staff"} {
		w.fake.AddGroup(fakegoogle.Group{Email: name + "@" + mainDomain, Name: name})
	}
	p := w.settle(w.buy(uuid.NewString(), newBox(w.forSale(mainDomain), "team", 1)), core.PaymentPaid, core.Deferred, "")
	granted := w.grant(uuid.NewString(), "staff", 30*day)
	w.tick()
	w.settle(p, core.PaymentPaid, core.Deferred, "provisioning") // it may still go away
	for range 12 {
		w.clock.advance(20 * time.Minute)
		w.tick()
	}
	w.settle(p, core.PaymentPaid, core.Rejected, "address_taken")
	p = w.want(p, purchase.StatusRejected, "address_taken")
	if o := p.Edges.Order; o.Status != order.StatusCancelled || o.Edges.Mailboxes[0].Status != mailbox.StatusDeleted {
		t.Fatalf("order %s, mailbox %s", o.Status, o.Edges.Mailboxes[0].Status)
	}
	if m := w.status(granted, mailbox.StatusFailed); m.LastErrorCode != "address_conflict" {
		t.Fatalf("the granted mailbox: %s", m.LastErrorCode)
	}
	if len(w.fake.Groups(mainDomain)) != 2 {
		t.Fatal("a group was changed")
	}
}

// An administrator gives up on a mailbox that was paid for and could not be made: the user got nothing,
// so everything goes back. Once a mailbox has been in use, cancelling it is no refund.
func TestCancellingWhatNeverCameIntoUse(t *testing.T) {
	w := newWorld(t, 5)
	p := w.settle(w.buy(uuid.NewString(), newBox(w.forSale(mainDomain), "gus", 1)), core.PaymentPaid, core.Deferred, "")
	w.fake.FailWith(func(fakegoogle.Request) int { return http.StatusServiceUnavailable })
	for range 12 {
		w.tick()
		w.clock.advance(20 * time.Minute)
	}
	w.fake.FailWith(nil)
	box := p.Edges.Order.Edges.Mailboxes[0].ID
	w.settle(p, core.PaymentPaid, core.Deferred, "provisioning_failed")
	w.must(w.core.Cancel(w.ctx(), w.admin, box, w.status(box, mailbox.StatusFailed).Revision))
	w.want(p, purchase.StatusRejected, "not_provisioned")
	w.tick()
	w.status(box, mailbox.StatusDeleted)
	w.settle(p, core.PaymentPaid, core.Rejected, "not_provisioned")
	w.settle(p, core.PaymentPaid, core.Rejected, "not_provisioned")
	w.settle(p, core.PaymentRefunded, core.Delivered, "")
	w.want(p, purchase.StatusRefunded, "not_provisioned")

	used, usedBox := w.bought(uuid.NewString(), "hal", 1)
	w.must(w.core.Cancel(w.ctx(), w.admin, usedBox, w.get(usedBox).Revision))
	w.settle(used, core.PaymentPaid, core.Delivered, "")
	w.want(used, purchase.StatusFulfilled, "")
}

// Scenario 12: refunding a new mailbox stops it, and it can only be deleted after 30 days; refunding
// a renewal takes the end back to where it was.
func TestRefundsTakeBackWhatWasBought(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	first, box := w.bought(user, "cleo", 1)
	ends := w.get(box).Edges.Order.ExpiresAt
	second := w.settle(w.buy(user, renewal(box, 3)), core.PaymentPaid, core.Delivered, "")
	w.settle(second, core.PaymentRefunded, core.Delivered, "")
	w.settle(second, core.PaymentRefunded, core.Delivered, "") // twice takes it off once
	if got := w.get(box).Edges.Order.ExpiresAt; !got.Equal(ends) {
		t.Fatalf("runs until %s, want %s", got, ends)
	}
	w.settle(second, core.PaymentPaid, core.Delivered, "") // the payment's own result comes last
	if got := w.get(box).Edges.Order.ExpiresAt; !got.Equal(ends) {
		t.Fatal("a refunded renewal was delivered")
	}
	w.settle(first, core.PaymentRefunded, core.Delivered, "")
	w.tick()
	m := w.status(box, mailbox.StatusCancelled)
	if !w.account(m.Email).Suspended || m.Edges.Order.Status != order.StatusCancelled || m.AutoDelete {
		t.Fatalf("mailbox %+v", m)
	}
	w.clock.advance(core.Retention - time.Second)
	w.refused(w.core.ConfirmDelete(w.ctx(), w.admin, box, m.Revision), "retention_not_over")
	w.clock.advance(time.Second)
	w.must(w.core.ConfirmDelete(w.ctx(), w.admin, box, m.Revision))
	w.tick()
	w.status(box, mailbox.StatusDeleted)
}

func TestRefundingARenewalOfAnExpiredMailbox(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	_, box := w.bought(user, "dora", 1)
	w.clock.advance(400 * day)
	w.tick()
	p := w.settle(w.buy(user, renewal(box, 1)), core.PaymentPaid, core.Delivered, "")
	w.tick()
	w.status(box, mailbox.StatusActive)
	w.clock.advance(day)
	w.settle(p, core.PaymentRefunded, core.Delivered, "")
	m := w.status(box, mailbox.StatusExpired) // at once, not when the sweeper comes by
	w.tick()
	if !w.account(m.Email).Suspended || !m.DeleteAfter.Equal(w.clock.now().Add(core.Retention)) {
		t.Fatalf("mailbox %+v", m)
	}
}

// The administrator extended the order after the renewal: only the years of the renewal go.
func TestRefundAfterAnExtension(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	first, box := w.bought(user, "emil", 1)
	p := w.settle(w.buy(user, renewal(box, 1)), core.PaymentPaid, core.Delivered, "")
	o := w.get(box).Edges.Order
	w.must(w.core.ExtendOrder(w.ctx(), w.admin, o.ID, o.Revision, o.ExpiresAt.Add(10*day)))
	w.settle(p, core.PaymentRefunded, core.Delivered, "")
	if got := w.get(box).Edges.Order.ExpiresAt; !got.Equal(o.ExpiresAt.Add(10*day).AddDate(-1, 0, 0)) {
		t.Fatalf("runs until %s", got)
	}
	// Refunded in the dashboard although the order was renewed since: the paid renewal is kept.
	w.settle(w.buy(user, renewal(box, 2)), core.PaymentPaid, core.Delivered, "")
	before := w.get(box).Edges.Order.ExpiresAt
	w.settle(first, core.PaymentRefunded, core.Delivered, "")
	if m := w.status(box, mailbox.StatusActive); !m.Edges.Order.ExpiresAt.Equal(before.AddDate(-1, 0, 0)) {
		t.Fatalf("runs until %s, was %s", m.Edges.Order.ExpiresAt, before)
	}
}

// Refunded before the payment's own result arrived: it is never delivered.
func TestRefundOvertakesThePayment(t *testing.T) {
	w := newWorld(t, 5)
	p := w.buy(uuid.NewString(), newBox(w.forSale(mainDomain), "finn", 1))
	w.settle(p, core.PaymentRefunded, core.Delivered, "")
	w.settle(p, core.PaymentPaid, core.Delivered, "")
	w.settle(p, core.PaymentClosed, core.Delivered, "")
	w.want(p, purchase.StatusRefunded, "")
	if n := w.db.Order.Query().CountX(w.ctx()); n != 0 {
		t.Fatalf("%d orders", n)
	}
}

func TestDeletionWaitsForAnUnpaidRenewal(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	_, box := w.bought(user, "gwen", 1)
	w.clock.advance(366*day + core.Retention)
	w.tick()
	w.clock.advance(core.Retention)
	p := w.buy(user, renewal(box, 1))
	m := w.status(box, mailbox.StatusExpired)
	w.refused(w.core.ConfirmDelete(w.ctx(), w.admin, box, m.Revision), "renewal_pending")
	w.must(w.core.CancelPurchase(w.ctx(), user, p.ID))
	w.must(w.core.ConfirmDelete(w.ctx(), w.admin, box, m.Revision))
	// Paid all the same: there is nothing left to renew.
	w.settle(p, core.PaymentPaid, core.Rejected, "not_renewable")
}

// Scenario 15 for mail: closing the account ends what is unpaid, refuses what is paid afterwards
// or never came into use, keeps the rest and removes the user everywhere.
func TestClosingTheAccountWithPurchases(t *testing.T) {
	w := newWorld(t, 5)
	user := uuid.NewString()
	used, box := w.bought(user, "hans", 1)
	renewing := w.buy(user, renewal(box, 1))
	making := w.settle(w.buy(user, newBox(w.forSale(mainDomain), "ilse", 1)), core.PaymentPaid, core.Deferred, "")
	unpaid := w.buy(user, newBox(w.forSale(mainDomain), "jon", 1))
	w.must(w.core.CloseAccount(w.ctx(), user))
	w.must(w.core.CloseAccount(w.ctx(), user))
	w.want(used, purchase.StatusFulfilled, "")
	w.want(renewing, purchase.StatusClosed, "account_closed")
	w.want(unpaid, purchase.StatusClosed, "account_closed")
	w.settle(making, core.PaymentPaid, core.Rejected, "account_closed")
	w.settle(unpaid, core.PaymentPaid, core.Rejected, "account_closed")
	w.settle(renewing, core.PaymentPaid, core.Rejected, "account_closed")
	w.tick()
	if n := w.db.Mailbox.Query().Where(mailbox.StatusEQ(mailbox.StatusActive)).CountX(w.ctx()); n != 0 {
		t.Fatalf("%d mailboxes are in use", n)
	}
	for _, table := range []string{"purchases", "orders", "mailboxes", "audit_logs", "mutation_receipts"} {
		var n int
		w.must(w.sql.QueryRowContext(w.ctx(), `SELECT count(*) FROM `+table+` x WHERE x::text LIKE '%' || $1 || '%'`, user).Scan(&n))
		if n != 0 {
			t.Errorf("%s still names the user", table)
		}
	}
	// Closed at this very moment: billing says so and mail believes it.
	late := w.buy(uuid.NewString(), newBox(w.forSale(mainDomain), "kai", 1))
	in := result(late, core.PaymentPaid)
	in.PayerGone = true
	if outcome, reason, err := w.core.SettlePurchase(w.ctx(), in); err != nil || outcome != core.Rejected || reason != "account_closed" {
		t.Fatalf("%s (%s) %v", outcome, reason, err)
	}
}

// Scenario 14 for mail.
func TestForeignPurchaseIsNotFound(t *testing.T) {
	w := newWorld(t, 5)
	owner := uuid.NewString()
	p := w.buy(owner, newBox(w.forSale(mainDomain), "lina", 1))
	for _, user := range []string{uuid.NewString(), ""} {
		_, err := w.core.OwnedPurchase(w.ctx(), user, p.ID)
		w.refused(err, "not_found")
		w.refused(w.core.CancelPurchase(w.ctx(), user, p.ID), "not_found")
	}
	list, _, err := w.core.ListPurchases(w.ctx(), uuid.NewString(), 0, "")
	if err != nil || len(list) != 0 {
		t.Fatalf("a stranger sees %v %v", list, err)
	}
	if list, _, err = w.core.ListPurchases(w.ctx(), owner, 0, ""); err != nil || len(list) != 1 {
		t.Fatalf("the owner sees %v %v", list, err)
	}
	w.want(p, purchase.StatusAwaitingPayment, "")
}
