package integration

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kongken/mono/internal/billing/core"
	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/refund"
	"github.com/kongken/mono/internal/billing/ent/settlement"
	"github.com/kongken/mono/internal/billing/fakestripe"
)

func isRefund(r fakestripe.Request) bool {
	return r.Method == http.MethodPost && r.Path == "/v1/refunds"
}

func (w *world) refund(p *ent.Payment) error {
	return w.core.RefundPayment(w.ctx(), w.admin, p.ID, w.get(p.ID).Revision, "asked for it")
}

// deliverAll lets the product take every result.
func (w *world) deliverAll() {
	w.t.Helper()
	for _, s := range w.claim() {
		w.must(w.core.AckSettlement(w.ctx(), s.ID, core.Delivered, ""))
	}
}

func (w *world) attention(id string) []string { return core.Attention(w.get(id), w.clock.now()) }

func (w *world) wantAttention(id string, want ...string) {
	w.t.Helper()
	got := w.attention(id)
	if len(got) != len(want) || (len(want) == 1 && got[0] != want[0]) {
		w.t.Fatalf("attention %v, want %v", got, want)
	}
	list, _, err := w.core.ListPayments(w.ctx(), core.PaymentFilter{NeedsAttention: true})
	w.must(err)
	listed := false
	for _, p := range list {
		listed = listed || p.ID == id
	}
	if listed != (len(want) > 0) {
		w.t.Fatalf("listed among the problems: %v, attention %v", listed, got)
	}
}

// Scenario 12 for billing: clicking several times, also at once, sends the money back once; the
// product hears about it only after Stripe accepted.
func TestRefundHappensOnce(t *testing.T) {
	w := newWorld(t)
	p := w.paid()
	w.refused(w.core.RefundPayment(w.ctx(), w.admin, p.ID, p.Revision, " "), "invalid_note")
	w.refused(w.core.RefundPayment(w.ctx(), w.admin, p.ID, p.Revision+7, "why"), "revision_conflict")
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if err := w.core.RefundPayment(w.ctx(), w.admin, p.ID, p.Revision, "asked for it"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if w.kinds(p.ID)[settlement.KindRefunded] != 0 || w.get(p.ID).Status != payment.StatusPaid {
		t.Fatal("the product was told before Stripe accepted")
	}
	wg.Go(func() { w.tick() })
	wg.Go(func() { w.tick() })
	wg.Wait()
	got := w.status(p.ID, payment.StatusRefunded)
	if len(w.fake.Refunds()) != 1 || w.fake.Charged() != 0 || got.RefundedMinor != p.AmountMinor || w.kinds(p.ID)[settlement.KindRefunded] != 1 {
		t.Fatalf("%d refunds, %d kept", len(w.fake.Refunds()), w.fake.Charged())
	}
	if r := got.Edges.Refunds; len(r) != 1 || r[0].Status != refund.StatusSucceeded || r[0].RequestedBy != w.admin.ID || r[0].Note != "asked for it" {
		t.Fatalf("refund %+v", r)
	}
	w.must(w.refund(p))
	w.deliver(w.fake.Events()...)
	w.tick()
	if len(w.fake.Refunds()) != 1 || w.db.Refund.Query().CountX(w.ctx()) != 1 {
		t.Fatal("a second refund was made")
	}
	w.wantAttention(p.ID)
}

// The answer to the refund is lost, and the process restarts: billing finds its refund at Stripe
// instead of making another one, also after the idempotency key is forgotten.
func TestRefundSurvivesALostAnswer(t *testing.T) {
	w := newWorld(t)
	p := w.paid()
	w.fake.DropResponse(isRefund)
	w.must(w.refund(p))
	w.tick()
	w.status(p.ID, payment.StatusPaid)
	w.fake.DropResponse(nil)
	asked := w.fake.Count(http.MethodPost, "/v1/refunds")
	w.restart()
	w.clock.advance(48 * time.Hour)
	w.tick()
	w.status(p.ID, payment.StatusRefunded)
	if n := w.fake.Count(http.MethodPost, "/v1/refunds"); n != asked || len(w.fake.Refunds()) != 1 {
		t.Fatalf("%d requests after %d, %d refunds", n, asked, len(w.fake.Refunds()))
	}
}

// What the product cannot deliver is refunded without anybody asking.
func TestRejectedPaymentsAreRefunded(t *testing.T) {
	w := newWorld(t)
	p := w.paid()
	list := w.claim()
	w.must(w.core.AckSettlement(w.ctx(), list[0].ID, core.Rejected, "domain_full"))
	w.must(w.core.AckSettlement(w.ctx(), list[0].ID, core.Rejected, "domain_full"))
	w.restart()
	w.tick()
	got := w.status(p.ID, payment.StatusRefunded)
	if r := got.Edges.Refunds; len(r) != 1 || r[0].ReasonCode != "domain_full" || r[0].RequestedBy != "" || w.fake.Charged() != 0 {
		t.Fatalf("refund %+v", r)
	}
	if list = w.claim(); len(list) != 1 || list[0].Kind != settlement.KindRefunded {
		t.Fatalf("results %+v", list)
	}
}

// Amounts that do not match are never refunded automatically: an administrator decides.
func TestMismatchWaitsForAnAdministrator(t *testing.T) {
	w := newWorld(t)
	p := w.paid()
	list := w.claim()
	w.must(w.core.AckSettlement(w.ctx(), list[0].ID, core.Mismatch, "amount_mismatch"))
	w.clock.advance(24 * time.Hour)
	w.tick()
	if len(w.claim()) != 0 || w.db.Refund.Query().CountX(w.ctx()) != 0 || w.fake.Charged() != p.AmountMinor {
		t.Fatal("the mismatch was not left alone")
	}
	w.wantAttention(p.ID, core.AttentionRejected)
	id, err := w.core.RetrySettlement(w.ctx(), w.admin, list[0].ID)
	if w.must(err); id != p.ID || len(w.claim()) != 1 {
		t.Fatal("the retry did not queue the result")
	}
	w.must(w.core.AckSettlement(w.ctx(), list[0].ID, core.Mismatch, "amount_mismatch"))
	w.must(w.refund(p))
	w.tick()
	w.status(p.ID, payment.StatusRefunded)
	// Only the refund is left to tell.
	if left := w.claim(); len(left) != 1 || left[0].Kind != settlement.KindRefunded {
		t.Fatalf("results %+v", left)
	}
	w.wantAttention(p.ID)
	_, err = w.core.RetrySettlement(w.ctx(), w.admin, list[0].ID)
	w.refused(err, "already_settled")
}

// Scenario 13: a refund that fails is an open problem until another one succeeds.
func TestFailedRefunds(t *testing.T) {
	w := newWorld(t)
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelError})))
	defer slog.SetDefault(previous)
	alerted := func(what, paymentID string) {
		t.Helper()
		if out := logs.String(); !strings.Contains(out, "billing: ALERT "+what) || !strings.Contains(out, paymentID) {
			t.Errorf("no alert %q for the payment in:\n%s", what, out)
		}
		logs.Reset()
	}
	// Refused at once: nothing is taken back from the user.
	p := w.paid()
	w.fake.RefuseRefunds("charge_disputed")
	w.must(w.refund(p))
	w.tick()
	w.status(p.ID, payment.StatusPaid)
	w.wantAttention(p.ID, core.AttentionRefundFailed)
	alerted("the refund was refused", p.ID)
	if w.kinds(p.ID)[settlement.KindRefunded] != 0 {
		t.Fatal("the product was told about a refund that did not happen")
	}
	w.fake.RefuseRefunds("")
	w.must(w.refund(p))
	w.tick()
	w.status(p.ID, payment.StatusRefunded)
	w.wantAttention(p.ID)

	// Accepted, and failed at the bank later: the product is not told a second time.
	p = w.paid()
	w.fake.StartRefundsAs("pending")
	w.must(w.refund(p))
	w.tick()
	got := w.status(p.ID, payment.StatusRefunded)
	if got.Edges.Refunds[0].Status != refund.StatusSubmitted || w.kinds(p.ID)[settlement.KindRefunded] != 1 {
		t.Fatalf("refund %+v", got.Edges.Refunds[0])
	}
	w.deliverAll()
	w.fake.SetRefund(got.Edges.Refunds[0].ProviderRefundID, "failed")
	w.clock.advance(24 * time.Hour) // no webhook: the pending refund is asked about
	w.tick()
	w.status(p.ID, payment.StatusRefunded)
	w.wantAttention(p.ID, core.AttentionRefundFailed)
	alerted("a refund failed", p.ID)
	w.fake.StartRefundsAs("succeeded")
	w.must(w.refund(p))
	w.tick()
	w.wantAttention(p.ID)
	if got = w.get(p.ID); len(got.Edges.Refunds) != 2 || w.kinds(p.ID)[settlement.KindRefunded] != 1 || got.RefundedMinor != p.AmountMinor {
		t.Fatalf("after the second refund: %+v", got)
	}
}

// Refunds made in the dashboard: the full amount counts like one of ours, a part is only reported.
func TestRefundsMadeOutside(t *testing.T) {
	w := newWorld(t)
	p := w.paid()
	w.fake.RefundOutside(p.ProviderPaymentID, 1000)
	w.deliver(w.fake.Events()...)
	w.tick()
	if got := w.status(p.ID, payment.StatusPaid); got.RefundedMinor != 1000 || len(got.Edges.Refunds) != 0 || w.kinds(p.ID)[settlement.KindRefunded] != 0 {
		t.Fatalf("after a partial refund: %+v", got)
	}
	w.wantAttention(p.ID, core.AttentionPartial)
	w.fake.RefundOutside(p.ProviderPaymentID, p.AmountMinor-1000)
	w.deliver(w.fake.Events()...)
	w.tick()
	got := w.status(p.ID, payment.StatusRefunded)
	if r := got.Edges.Refunds; len(r) != 1 || r[0].ReasonCode != "external" || w.kinds(p.ID)[settlement.KindRefunded] != 1 {
		t.Fatalf("after the rest: %+v", got)
	}
	w.wantAttention(p.ID)

	// Refunded in the dashboard while ours was waiting: one refund, not two.
	p = w.paid()
	w.fake.FailWith(func(fakestripe.Request) int { return http.StatusServiceUnavailable })
	w.must(w.refund(p))
	w.tick()
	w.fake.RefundOutside(p.ProviderPaymentID, p.AmountMinor)
	w.fake.FailWith(nil)
	w.clock.advance(time.Hour)
	w.tick()
	got = w.status(p.ID, payment.StatusRefunded)
	if r := got.Edges.Refunds; len(r) != 1 || r[0].ReasonCode != "admin" || r[0].Status != refund.StatusSucceeded {
		t.Fatalf("refunds %+v", r)
	}
	if w.fake.Charged() != 0 {
		t.Fatalf("%d kept", w.fake.Charged())
	}
}

// Refunded in the dashboard between the look and our own request.
func TestRefundRacesTheDashboard(t *testing.T) {
	w := newWorld(t)
	p := w.paid()
	w.fake.Before(func(r fakestripe.Request) {
		if isRefund(r) && len(w.fake.Refunds()) == 0 {
			w.fake.RefundOutside(p.ProviderPaymentID, p.AmountMinor)
		}
	})
	w.must(w.refund(p))
	w.tick()
	w.clock.advance(time.Minute)
	w.tick()
	got := w.status(p.ID, payment.StatusRefunded)
	if len(w.fake.Refunds()) != 1 || len(got.Edges.Refunds) != 1 || w.fake.Charged() != 0 {
		t.Fatalf("%d refunds at Stripe, %d on record", len(w.fake.Refunds()), len(got.Edges.Refunds))
	}
}

func TestDisputesAreReportedOnly(t *testing.T) {
	w := newWorld(t)
	p := w.paid()
	w.fake.Dispute(p.ProviderPaymentID, "needs_response")
	w.deliver(w.fake.Events()...)
	w.tick()
	w.status(p.ID, payment.StatusPaid)
	w.wantAttention(p.ID, core.AttentionDispute)
	if k := w.kinds(p.ID); len(k) != 1 {
		t.Fatalf("results %v", k)
	}
	w.fake.Dispute(p.ProviderPaymentID, "won")
	w.deliver(w.fake.Events()...)
	w.tick()
	w.wantAttention(p.ID)
}

func TestUndeliveredResultsAreReported(t *testing.T) {
	w := newWorld(t)
	p := w.paid()
	w.wantAttention(p.ID)
	for range 6 {
		for _, s := range w.claim() {
			w.must(w.core.AckSettlement(w.ctx(), s.ID, core.Deferred, "unavailable"))
		}
		w.clock.advance(5 * time.Minute)
	}
	w.wantAttention(p.ID, core.AttentionOverdue)
	w.clock.advance(time.Hour)
	list := w.claim()
	if len(list) != 1 {
		t.Fatalf("%d results due", len(list))
	}
	w.must(w.core.AckSettlement(w.ctx(), list[0].ID, core.Delivered, ""))
	w.wantAttention(p.ID)
}

func TestListingPayments(t *testing.T) {
	w := newWorld(t)
	var ids []string
	for range 5 {
		p, _ := w.open()
		ids = append(ids, p.ID)
		w.clock.advance(time.Second)
	}
	p := w.get(ids[2])
	for _, q := range []string{p.ID, p.Reference, *p.UserID, p.ProviderSessionID} {
		if list, _, err := w.core.ListPayments(w.ctx(), core.PaymentFilter{Query: " " + q}); err != nil || len(list) != 1 || list[0].ID != p.ID {
			t.Fatalf("query %q: %d results, %v", q, len(list), err)
		}
	}
	var seen []string
	token := ""
	for {
		list, next, err := w.core.ListPayments(w.ctx(), core.PaymentFilter{PageSize: 2, PageToken: token, Status: payment.StatusOpen})
		w.must(err)
		for _, p := range list {
			seen = append(seen, p.ID)
		}
		if token = next; token == "" {
			break
		}
	}
	for i := range ids {
		if len(seen) != len(ids) || seen[i] != ids[len(ids)-1-i] {
			t.Fatalf("pages %v, want the reverse of %v", seen, ids)
		}
	}
	_, _, err := w.core.ListPayments(w.ctx(), core.PaymentFilter{PageToken: "x"})
	w.refused(err, "invalid_page_token")
	logs, _, err := w.core.ListAudit(w.ctx(), core.AuditFilter{Target: "payment:" + p.ID})
	if err != nil || len(logs) != 1 || logs[0].Action != "payment.create" {
		t.Fatalf("audit %+v %v", logs, err)
	}
}
