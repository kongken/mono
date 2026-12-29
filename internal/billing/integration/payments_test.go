package integration

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/billing/core"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/settlement"
	"github.com/kongken/mono/internal/billing/fakestripe"
)

func isCreate(r fakestripe.Request) bool {
	return r.Method == http.MethodPost && r.Path == "/v1/checkout/sessions"
}

func isExpire(r fakestripe.Request) bool { return strings.HasSuffix(r.Path, "/expire") }

// What Stripe is told: the plan's name, the amount and billing's own ID; cards only.
func TestCheckoutPageCarriesNoUserData(t *testing.T) {
	w := newWorld(t)
	p, sess := w.open()
	if sess.Amount != 4321 || sess.Currency != "usd" || sess.Name != "测试套餐" || sess.ExpiresAt.Unix() != p.ExpiresAt.Unix() {
		t.Fatalf("page %+v", sess)
	}
	for _, r := range w.fake.Requests() {
		body := r.Form.Encode()
		if strings.Contains(body, *p.UserID) || strings.Contains(body, "%40") {
			t.Fatalf("a request names the user or an address: %s", body)
		}
		if isCreate(r) && (r.Form.Get("allowed_payment_method_types[0]") != "card" || r.Form.Get("adaptive_pricing[enabled]") != "false" || !strings.Contains(r.Key, p.ID)) {
			t.Fatalf("request %v with key %q", r.Form, r.Key)
		}
	}
}

// Repeating the request gives the same payment and the same page, also when both arrive at once or
// the first answer was lost.
func TestCreatePaymentIsRepeatable(t *testing.T) {
	w := newWorld(t)
	user, ref := uuid.NewString(), uuid.NewString()
	w.fake.DropResponse(isCreate)
	_, _, err := w.core.CreatePayment(w.ctx(), user, w.input(ref))
	w.refused(err, "provider_unavailable")
	w.fake.DropResponse(nil)
	w.restart()
	var wg sync.WaitGroup
	urls := make([]string, 5)
	for i := range urls {
		wg.Go(func() {
			_, url, err := w.core.CreatePayment(w.ctx(), user, w.input(ref))
			if err != nil {
				t.Error(err)
			}
			urls[i] = url
		})
	}
	wg.Wait()
	for _, u := range urls {
		if u == "" || u != urls[0] {
			t.Fatalf("pages differ: %v", urls)
		}
	}
	if n := len(w.fake.Sessions()); n != 1 || w.db.Payment.Query().CountX(w.ctx()) != 1 {
		t.Fatalf("%d pages", n)
	}
	in := w.input(ref)
	in.AmountMinor = 1
	_, _, err = w.core.CreatePayment(w.ctx(), user, in)
	w.refused(err, "payment_conflict")
	// Somebody else cannot see it, continue it or end it.
	_, _, err = w.core.CreatePayment(w.ctx(), uuid.NewString(), w.input(ref))
	w.refused(err, "not_found")
	_, err = w.core.Owned(w.ctx(), uuid.NewString(), product, ref)
	w.refused(err, "not_found")
	_, err = w.core.ClosePayment(w.ctx(), uuid.NewString(), product, ref)
	w.refused(err, "not_found")
}

func TestCreatePaymentRefusals(t *testing.T) {
	w := newWorld(t)
	for reason, change := range map[string]func(*core.PaymentInput){
		"invalid_amount":         func(in *core.PaymentInput) { in.AmountMinor = 0 },
		"invalid_currency":       func(in *core.PaymentInput) { in.Currency = "CNY" },
		"invalid_product":        func(in *core.PaymentInput) { in.Product = "Mail" },
		"invalid_reference":      func(in *core.PaymentInput) { in.Reference = "a b" },
		"invalid_description":    func(in *core.PaymentInput) { in.Description = " " },
		"invalid_return_url":     func(in *core.PaymentInput) { in.SuccessURL = "javascript:alert(1)" },
		"checkout_window_closed": func(in *core.PaymentInput) { in.PayBy = w.clock.now().Add(34 * time.Minute) },
		// Stripe refuses it for good: the payment is over and the product learns about it.
		"payment_refused": func(in *core.PaymentInput) { in.AmountMinor = 49 },
	} {
		in := w.input(uuid.NewString())
		change(&in)
		_, _, err := w.core.CreatePayment(w.ctx(), uuid.NewString(), in)
		w.refused(err, reason)
	}
	p := w.db.Payment.Query().OnlyX(w.ctx())
	if w.status(p.ID, payment.StatusClosed); w.kinds(p.ID)[settlement.KindClosed] != 1 {
		t.Fatal("the product is not told about the refused payment")
	}
}

// Scenario 2: the same event several times, all at once and before the one it follows leads to one
// result. An event is never needed twice.
func TestRepeatedAndUnorderedWebhooksSettleOnce(t *testing.T) {
	w := newWorld(t)
	p, sess := w.open()
	w.fake.Pay(sess.ID)
	w.fake.Dispute(w.fake.Sessions()[0].Intent, "needs_response")
	events := w.fake.Events()
	// The dispute overtakes the payment, and everything arrives eight times at once.
	w.deliver(events[1])
	var wg sync.WaitGroup
	for range 8 {
		for _, e := range events {
			wg.Go(func() {
				if err := w.core.Ingest(w.ctx(), e.Payload, w.fake.Signature(e.Payload)); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Go(func() { w.tick() })
	wg.Go(func() { w.tick() })
	wg.Wait()
	w.tick()
	got := w.status(p.ID, payment.StatusPaid)
	if k := w.kinds(p.ID); k[settlement.KindPaid] != 1 || len(k) != 1 {
		t.Fatalf("results %v", k)
	}
	if got.DisputeStatus != "needs_response" {
		t.Fatalf("the dispute that came first was lost: %q", got.DisputeStatus)
	}
	list := w.claim()
	if len(list) != 1 || len(w.claim()) != 0 {
		t.Fatalf("%d results were handed out", len(list))
	}
	w.must(w.core.AckSettlement(w.ctx(), list[0].ID, core.Delivered, ""))
	w.must(w.core.AckSettlement(w.ctx(), list[0].ID, core.Rejected, "late")) // a second answer changes nothing
	w.deliver(events...)
	w.tick()
	w.clock.advance(time.Hour)
	if w.tick(); len(w.claim()) != 0 || w.db.Refund.Query().CountX(w.ctx()) != 0 {
		t.Fatal("an acknowledged result came back")
	}
	if n := w.db.ProviderEvent.Query().CountX(w.ctx()); n != len(events) {
		t.Fatalf("%d events stored, %d exist", n, len(events))
	}
}

// Scenario 3: without a single webhook the payment and the expiry are still noticed.
func TestReconcilingWithoutWebhooks(t *testing.T) {
	w := newWorld(t)
	paid, sess := w.open()
	left, _ := w.open()
	w.tick()
	w.status(paid.ID, payment.StatusOpen)
	w.fake.Pay(sess.ID)
	w.clock.advance(time.Minute)
	w.tick()
	w.status(paid.ID, payment.StatusPaid)
	w.status(left.ID, payment.StatusOpen)
	for range 60 {
		w.clock.advance(time.Minute)
		w.tick()
	}
	if got := w.status(left.ID, payment.StatusClosed); got.CloseReason != "expired" || got.NextCheckAt != nil {
		t.Fatalf("closed as %q, next check %v", got.CloseReason, got.NextCheckAt)
	}
	if k := w.kinds(left.ID); k[settlement.KindClosed] != 1 || len(k) != 1 {
		t.Fatalf("results %v", k)
	}
	// Paid in the last second and asked about only after the page ended.
	late, sess := w.open()
	w.clock.advance(core.CheckoutWindow - time.Second)
	if !w.fake.Pay(sess.ID) {
		t.Fatal("the page ended early")
	}
	w.clock.advance(time.Hour)
	w.tick()
	w.status(late.ID, payment.StatusPaid)
}

// A finished payment is left alone: no polling without end.
func TestNothingIsPolledForever(t *testing.T) {
	w := newWorld(t)
	w.paid()
	w.clock.advance(2 * time.Minute)
	w.tick()
	before := len(w.fake.Requests())
	w.clock.advance(30 * 24 * time.Hour)
	w.tick()
	if n := len(w.fake.Requests()) - before; n != 0 {
		t.Fatalf("%d requests about a finished payment", n)
	}
}

// Scenario 7: whoever is first at Stripe wins, and the payment says the same.
func TestCancellingAgainstPaying(t *testing.T) {
	w := newWorld(t)
	p, sess := w.open()
	got, err := w.core.ClosePayment(w.ctx(), *p.UserID, product, p.Reference)
	w.must(err)
	if got.Status != payment.StatusClosed || got.CloseReason != "cancelled" || w.fake.Pay(sess.ID) {
		t.Fatalf("cancelled first: %s (%s)", got.Status, got.CloseReason)
	}
	// The payer is faster: the page is paid right before Stripe gets the request to end it.
	p, sess = w.open()
	w.fake.Before(func(r fakestripe.Request) {
		if isExpire(r) {
			w.fake.Pay(sess.ID)
		}
	})
	got, err = w.core.ClosePayment(w.ctx(), *p.UserID, product, p.Reference)
	w.must(err)
	w.fake.Before(nil)
	if got.Status != payment.StatusPaid || w.kinds(p.ID)[settlement.KindPaid] != 1 || w.kinds(p.ID)[settlement.KindClosed] != 0 {
		t.Fatalf("paid first: %s %v", got.Status, w.kinds(p.ID))
	}
	// Both at the same time, many times: the money and the state always agree.
	for range 20 {
		p, sess := w.open()
		var wg sync.WaitGroup
		paid := false
		wg.Go(func() { paid = w.fake.Pay(sess.ID) })
		wg.Go(func() {
			if _, err := w.core.ClosePayment(w.ctx(), *p.UserID, product, p.Reference); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		w.deliver(w.fake.Events()...)
		w.tick()
		want, kind := payment.StatusClosed, settlement.KindClosed
		if paid {
			want, kind = payment.StatusPaid, settlement.KindPaid
		}
		w.status(p.ID, want)
		if k := w.kinds(p.ID); k[kind] != 1 || len(k) != 1 {
			t.Fatalf("paid=%v, results %v", paid, k)
		}
	}
}

// Stripe is down while the user cancels: the wish is kept and carried out later.
func TestCancellingDuringAnOutage(t *testing.T) {
	w := newWorld(t)
	p, sess := w.open()
	w.fake.FailWith(func(fakestripe.Request) int { return http.StatusServiceUnavailable })
	_, err := w.core.ClosePayment(w.ctx(), *p.UserID, product, p.Reference)
	w.refused(err, "provider_unavailable")
	w.status(p.ID, payment.StatusOpen)
	_, url, err := w.core.CreatePayment(w.ctx(), *p.UserID, w.input(p.Reference))
	if w.must(err); url != "" {
		t.Fatal("a page that is being ended was handed out")
	}
	w.fake.FailWith(nil)
	w.restart()
	w.clock.advance(time.Minute)
	w.tick()
	if got := w.status(p.ID, payment.StatusClosed); got.CloseReason != "cancelled" || w.fake.Pay(sess.ID) {
		t.Fatalf("closed as %q", got.CloseReason)
	}
}

// Cancelled while the page is being made: the page is ended and never shown.
func TestCancellingBeforeThePageExists(t *testing.T) {
	w := newWorld(t)
	user, ref := uuid.NewString(), uuid.NewString()
	w.fake.Before(func(r fakestripe.Request) {
		if isCreate(r) {
			if _, err := w.core.ClosePayment(w.ctx(), user, product, ref); err != nil {
				t.Error(err)
			}
		}
	})
	p, url, err := w.core.CreatePayment(w.ctx(), user, w.input(ref))
	w.must(err)
	if url != "" || p.Status != payment.StatusClosed || w.fake.Sessions()[0].Status != "expired" {
		t.Fatalf("payment %s with page %q, %s at Stripe", p.Status, url, w.fake.Sessions()[0].Status)
	}
}

// Scenario 11: nothing that does not match the payment settles it, and refusals write nothing.
func TestForgedAndForeignEventsChangeNothing(t *testing.T) {
	w := newWorld(t)
	p, sess := w.open()
	w.fake.Pay(sess.ID)
	e := w.fake.Events()[0]
	w.refused(w.core.Ingest(w.ctx(), e.Payload, "t=1,v1=00"), "invalid_signature")
	w.refused(w.core.Ingest(w.ctx(), e.Payload, fakestripe.Sign(e.Payload, "whsec_"+"another", w.clock.now())), "invalid_signature")
	w.refused(w.core.Ingest(w.ctx(), append([]byte(" "), e.Payload...), w.fake.Signature(e.Payload)), "invalid_signature")
	w.refused(w.core.Ingest(w.ctx(), e.Payload, fakestripe.Sign(e.Payload, w.fake.WebhookSecret(), w.clock.now().Add(-6*time.Minute))), "invalid_signature")
	live := []byte(strings.ReplaceAll(string(e.Payload), `"livemode":false`, `"livemode":true`))
	w.refused(w.core.Ingest(w.ctx(), live, w.fake.Signature(live)), "livemode_mismatch")
	w.tick()
	w.status(p.ID, payment.StatusOpen)
	if n := w.db.ProviderEvent.Query().CountX(w.ctx()); n != 0 {
		t.Fatalf("%d refused events were stored", n)
	}
	// An event about something else in the account is accepted and ignored.
	other := []byte(strings.ReplaceAll(strings.ReplaceAll(string(e.Payload), sess.ID, "cs_test_other"), p.ID, uuid.NewString()))
	w.must(w.core.Ingest(w.ctx(), other, w.fake.Signature(other)))
	if n := w.db.ProviderEvent.Query().CountX(w.ctx()); n != 0 {
		t.Fatal("a foreign event was stored")
	}
}

func TestMismatchingPagesAreNeverSettled(t *testing.T) {
	w := newWorld(t)
	for name, change := range map[string]func(*fakestripe.Session){
		"amount":    func(s *fakestripe.Session) { s.Amount-- },
		"currency":  func(s *fakestripe.Session) { s.Currency = "eur" },
		"livemode":  func(s *fakestripe.Session) { s.Livemode = true },
		"reference": func(s *fakestripe.Session) { s.Reference = uuid.NewString() },
	} {
		p, sess := w.open()
		w.fake.Pay(sess.ID)
		w.fake.Edit(sess.ID, change)
		w.deliver(w.fake.Events()...)
		w.tick()
		w.clock.advance(time.Hour)
		w.tick()
		got := w.status(p.ID, payment.StatusOpen)
		if len(got.Edges.Settlements) != 0 || got.LastErrorCode != "provider_mismatch" {
			t.Errorf("%s: %d results, code %q", name, len(got.Edges.Settlements), got.LastErrorCode)
		}
		if a := core.Attention(got, w.clock.now()); len(a) != 1 || a[0] != core.AttentionMismatch {
			t.Errorf("%s: attention %v", name, a)
		}
	}
}

// A method that settles later is not enabled; should one appear anyway, only its money counts.
func TestDelayedPayments(t *testing.T) {
	w := newWorld(t)
	good, a := w.open()
	bad, b := w.open()
	w.fake.Submit(a.ID)
	w.fake.Submit(b.ID)
	w.deliver(w.fake.Events()...)
	w.tick()
	w.status(good.ID, payment.StatusOpen)
	w.fake.Resolve(a.ID, true)
	w.fake.Resolve(b.ID, false)
	w.deliver(w.fake.Events()...)
	w.tick()
	w.status(good.ID, payment.StatusPaid)
	if got := w.status(bad.ID, payment.StatusClosed); got.CloseReason != "failed" {
		t.Fatalf("closed as %q", got.CloseReason)
	}
}

// Scenario 4 for billing: the process ends after the event was stored, during the question to
// Stripe, and after a result was handed out.
func TestRestartsLoseNothing(t *testing.T) {
	w := newWorld(t)
	p, sess := w.open()
	w.fake.Pay(sess.ID)
	w.deliver(w.fake.Events()...)
	w.fake.DropResponse(func(r fakestripe.Request) bool { return r.Method == http.MethodGet })
	w.tick()
	w.status(p.ID, payment.StatusOpen)
	if w.db.ProviderEvent.Query().OnlyX(w.ctx()).ProcessedAt != nil {
		t.Fatal("the event counts as processed although Stripe did not answer")
	}
	w.fake.DropResponse(nil)
	// A worker that died in the middle keeps its lease; another one takes over when it ends.
	w.must(w.db.Payment.Update().SetCheckLeaseUntil(w.clock.now().Add(3 * time.Minute)).Exec(w.ctx()))
	w.restart()
	w.clock.advance(time.Minute)
	w.tick()
	w.status(p.ID, payment.StatusOpen)
	w.clock.advance(3 * time.Minute)
	w.tick()
	w.status(p.ID, payment.StatusPaid)
	if w.db.ProviderEvent.Query().OnlyX(w.ctx()).ProcessedAt == nil {
		t.Fatal("the event is still open")
	}
	first := w.claim()
	w.restart() // the claimer never answered
	if len(first) != 1 || len(w.claim()) != 0 {
		t.Fatal("a leased result was handed out twice")
	}
	w.clock.advance(3 * time.Minute)
	if again := w.claim(); len(again) != 1 || again[0].ID != first[0].ID || again[0].Attempts != 2 {
		t.Fatalf("after the lease: %+v", again)
	}
}

// The browser never learns a state from anybody but Stripe: closing the account ends the page and
// removes the user, and the payment stays on record.
func TestClosingTheAccount(t *testing.T) {
	w := newWorld(t)
	openPay, sess := w.open()
	user := *openPay.UserID
	done, _ := w.open()
	w.must(w.db.Payment.UpdateOneID(done.ID).SetUserID(user).Exec(w.ctx()))
	doneSess, _ := w.fake.ByReference(done.ID)
	w.fake.Pay(doneSess.ID)
	w.deliver(w.fake.Events()...)
	w.tick()
	other, _ := w.open()
	calls := len(w.fake.Requests())
	w.must(w.core.CloseAccount(w.ctx(), user))
	w.must(w.core.CloseAccount(w.ctx(), user))
	if len(w.fake.Requests()) != calls {
		t.Fatal("closing an account waited for Stripe")
	}
	w.tick()
	if got := w.status(openPay.ID, payment.StatusClosed); got.UserID != nil || got.CloseReason != "account_closed" || w.fake.Pay(sess.ID) {
		t.Fatalf("the open page: %+v", got)
	}
	if got := w.status(done.ID, payment.StatusPaid); got.UserID != nil || got.AmountMinor != 4321 || got.PaidAt == nil || got.ProviderPaymentID == "" {
		t.Fatalf("the paid payment: %+v", got)
	}
	if w.status(other.ID, payment.StatusOpen).UserID == nil {
		t.Fatal("another user lost their payment")
	}
	for _, table := range []string{"payments", "audit_logs", "refunds", "settlements", "provider_events"} {
		var n int
		w.must(w.sql.QueryRowContext(w.ctx(), `SELECT count(*) FROM `+table+` x WHERE x::text LIKE '%' || $1 || '%'`, user).Scan(&n))
		if n != 0 {
			t.Errorf("%s still names the user", table)
		}
	}
}
