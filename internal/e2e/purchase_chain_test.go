package e2e_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/refund"
	"github.com/kongken/mono/internal/billing/fakestripe"
	mailboxes "github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/purchase"
	mailfake "github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/platform/rpcauth"
	bffmailv1 "github.com/kongken/mono/pkg/proto/bff/mail/v1"
	bffv1 "github.com/kongken/mono/pkg/proto/bff/v1"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// yearly is the made-up price of these tests.
const yearly = 4321

const (
	awaiting     = bffmailv1.PurchaseState_PURCHASE_STATE_AWAITING_PAYMENT
	completed    = bffmailv1.PurchaseState_PURCHASE_STATE_COMPLETED
	closedState  = bffmailv1.PurchaseState_PURCHASE_STATE_CLOSED
	refundedDone = bffmailv1.PurchaseState_PURCHASE_STATE_REFUNDED
)

// shop is a stack with a plan that is for sale.
type shop struct {
	*ChainHarness
	admin *Browser
	plan  *bffmailv1.Plan
}

func newShop(t *testing.T, extras ...any) *shop {
	t.Helper()
	h := adminHarness(t, loopback, append([]any{ChainMail{}, ChainBilling{}}, extras...)...)
	s := &shop{ChainHarness: h, admin: mailAdmin(t, h)}
	res, err := s.admin.MailAdmin.CreatePlan(t.Context(), mailWrite(s.admin, &bffmailv1.CreatePlanRequest{MutationId: uuid.NewString(), Kind: bffmailv1.PlanKind_PLAN_KIND_MAILBOX,
		Name: "单个邮箱", Domain: mailDomain, PriceMinor: yearly, Currency: "USD"}))
	if err != nil {
		t.Fatal(err)
	}
	s.plan = res.Msg.GetPlan()
	s.sell(true, true)
	return s
}

func (s *shop) sell(purchasable, renewable bool) {
	s.T.Helper()
	res, err := s.admin.MailAdmin.UpdatePlan(s.T.Context(), mailWrite(s.admin, &bffmailv1.UpdatePlanRequest{PlanId: s.plan.GetId(), ExpectedRevision: s.plan.GetRevision(), Name: s.plan.GetName(),
		PriceMinor: s.plan.GetPriceMinor(), Currency: "USD", Active: true, Purchasable: purchasable, Renewable: renewable}))
	if err != nil {
		s.T.Fatal(err)
	}
	s.plan = res.Msg.GetPlan()
}

func (s *shop) customer(name string) *Browser {
	s.T.Helper()
	b := s.FreshBrowser()
	if _, err := b.Register(s.T.Context(), name, "", name); err != nil {
		s.T.Fatal(err)
	}
	return b
}

func (s *shop) order(local string, years int32) *bffmailv1.CreatePurchaseRequest {
	return &bffmailv1.CreatePurchaseRequest{MutationId: uuid.NewString(), Kind: bffmailv1.PurchaseKind_PURCHASE_KIND_NEW, PlanId: s.plan.GetId(), LocalPart: local, Years: years,
		ExpectedAmountMinor: int64(years) * yearly}
}

// buy opens a checkout page and returns the purchase with the page at Stripe.
func (s *shop) buy(b *Browser, req *bffmailv1.CreatePurchaseRequest) (*bffmailv1.Purchase, fakestripe.Session) {
	s.T.Helper()
	res, err := b.Purchases.CreatePurchase(s.T.Context(), mailWrite(b, req))
	if err != nil {
		s.T.Fatal(err)
	}
	p := res.Msg.GetPurchase()
	page, ok := s.Stripe.ByReference(s.payment(p.GetId()).ID)
	if !ok || res.Msg.GetCheckoutUrl() != page.URL() || p.GetState() != awaiting {
		s.T.Fatalf("purchase %v with page %q", p, res.Msg.GetCheckoutUrl())
	}
	return p, page
}

type paymentRow = struct {
	ID     string
	Status payment.Status
	User   string
}

func (s *shop) payment(purchaseID string) paymentRow {
	s.T.Helper()
	p, err := s.BillingDB.Payment.Query().Where(payment.Reference(purchaseID)).Only(s.T.Context())
	if err != nil {
		s.T.Fatal(err)
	}
	row := paymentRow{ID: p.ID, Status: p.Status}
	if p.UserID != nil {
		row.User = *p.UserID
	}
	return row
}

func (s *shop) state(b *Browser, id string) *bffmailv1.Purchase {
	s.T.Helper()
	res, err := b.Purchases.GetPurchase(s.T.Context(), connect.NewRequest(&bffmailv1.GetPurchaseRequest{PurchaseId: id}))
	if err != nil {
		s.T.Fatal(err)
	}
	return res.Msg.GetPurchase()
}

// hurry makes everything that waits for its next try due now.
func (s *shop) hurry() {
	s.T.Helper()
	now := time.Now()
	for _, err := range []error{
		s.BillingDB.Settlement.Update().SetNextRunAt(now).Exec(s.T.Context()),
		s.BillingDB.Payment.Update().Where(payment.StatusEQ(payment.StatusOpen)).SetNextCheckAt(now).Exec(s.T.Context()),
	} {
		if err != nil {
			s.T.Fatal(err)
		}
	}
}

func (s *shop) wait(b *Browser, id string, want bffmailv1.PurchaseState) *bffmailv1.Purchase {
	s.T.Helper()
	var last *bffmailv1.Purchase
	eventually(s.T, "the purchase is "+want.String(), func() bool {
		res, err := b.Purchases.GetPurchase(s.T.Context(), connect.NewRequest(&bffmailv1.GetPurchaseRequest{PurchaseId: id}))
		if connect.CodeOf(err) == connect.CodeUnavailable && err != nil {
			return false // a service that was just restarted
		}
		if err != nil {
			s.T.Fatal(err)
		}
		last = res.Msg.GetPurchase()
		return last.GetState() == want
	})
	return last
}

func (s *shop) counts(want int) {
	s.T.Helper()
	ctx := s.T.Context()
	if o, m := s.MailDB.Order.Query().CountX(ctx), s.MailDB.Mailbox.Query().CountX(ctx); o != want || m != want {
		s.T.Fatalf("%d orders and %d mailboxes, want %d", o, m, want)
	}
}

// Scenarios 1 and 10 through the real BFF: chosen, paid, in use; one order and one mailbox; and the
// amount a browser sends counts for nothing.
func TestChainBillingPurchaseToMailbox(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	b := s.customer("buyer")
	offers, err := b.Purchases.ListOffers(ctx, connect.NewRequest(&bffmailv1.ListOffersRequest{}))
	if err != nil || !offers.Msg.GetEnabled() || !offers.Msg.GetPaymentsAvailable() || len(offers.Msg.GetOffers()) != 1 || !offers.Msg.GetOffers()[0].GetAvailable() ||
		len(offers.Msg.GetOffers()[0].GetTerms()) != 3 || offers.Msg.GetOffers()[0].GetTerms()[1].GetAmountMinor() != 2*yearly {
		t.Fatalf("offers %v %v", offers, err)
	}
	// Without a CSRF token nothing is bought.
	if _, err = b.Purchases.CreatePurchase(ctx, connect.NewRequest(s.order("buyer", 2))); err == nil {
		t.Fatal("a write without a CSRF token was accepted")
	}
	forged := s.order("buyer", 2)
	forged.ExpectedAmountMinor = 1
	if _, err = b.Purchases.CreatePurchase(ctx, mailWrite(b, forged)); mailReason(err) != "price_changed" {
		t.Fatalf("a made-up amount: %v", err)
	}
	req := s.order("buyer", 2)
	p, page := s.buy(b, req)
	if page.Amount != 2*yearly || page.Currency != "usd" || page.Name != "单个邮箱" || page.SuccessURL != ozmailOrigin+"/purchases/"+p.GetId()+"/return" || page.CancelURL != ozmailOrigin+"/purchases/"+p.GetId() {
		t.Fatalf("page %+v", page)
	}
	if again, page2 := s.buy(b, req); again.GetId() != p.GetId() || page2.ID != page.ID {
		t.Fatal("the repeated request made another purchase or page")
	}
	resumed, err := b.Purchases.ResumeCheckout(ctx, mailWrite(b, &bffmailv1.ResumeCheckoutRequest{PurchaseId: p.GetId()}))
	if err != nil || resumed.Msg.GetCheckoutUrl() != page.URL() {
		t.Fatalf("resume: %v %v", resumed, err)
	}
	// The price changes while the page is open: this purchase does not.
	s.plan.PriceMinor = 9999
	s.sell(true, true)
	s.counts(0)
	if !s.Stripe.Pay(page.ID) {
		t.Fatal("the page cannot be paid")
	}
	if got := s.state(b, p.GetId()); got.GetState() != awaiting || s.MailDB.Order.Query().CountX(ctx) != 0 {
		t.Fatalf("looking at the purchase delivered it: %v", got)
	}
	for range 3 {
		s.deliverWebhooks()
	}
	got := s.wait(b, p.GetId(), completed)
	s.deliverWebhooks()
	s.counts(1)
	if got.GetMailboxId() == "" || got.GetEmail() != "buyer@"+mailDomain || !got.GetPeriodEndsAt().AsTime().Equal(got.GetFulfilledAt().AsTime().AddDate(2, 0, 0)) || got.GetAmountMinor() != 2*yearly {
		t.Fatalf("purchase %v", got)
	}
	if s.Stripe.Charged() != 2*yearly || len(s.Stripe.Sessions()) != 1 {
		t.Fatalf("charged %d", s.Stripe.Charged())
	}
	list, err := b.Mailbox.ListMailboxes(ctx, connect.NewRequest(&bffmailv1.ListMailboxesRequest{}))
	if err != nil || len(list.Msg.GetMailboxes()) != 1 || list.Msg.GetMailboxes()[0].GetStatus() != bffmailv1.MailboxStatus_MAILBOX_STATUS_ACTIVE {
		t.Fatalf("mailboxes %v %v", list, err)
	}

	// Scenario 9 through the BFF: the renewal is offered with its new end and runs on from the old one.
	renewals, err := b.Purchases.ListOffers(ctx, connect.NewRequest(&bffmailv1.ListOffersRequest{MailboxId: got.GetMailboxId()}))
	if err != nil || len(renewals.Msg.GetOffers()) != 1 {
		t.Fatalf("renewal offer %v %v", renewals, err)
	}
	term := renewals.Msg.GetOffers()[0].GetTerms()[0]
	r, page := s.buy(b, &bffmailv1.CreatePurchaseRequest{MutationId: uuid.NewString(), Kind: bffmailv1.PurchaseKind_PURCHASE_KIND_RENEW, MailboxId: got.GetMailboxId(), Years: 1, ExpectedAmountMinor: term.GetAmountMinor()})
	s.Stripe.Pay(page.ID)
	s.deliverWebhooks()
	r = s.wait(b, r.GetId(), completed)
	if !r.GetPeriodEndsAt().AsTime().Equal(got.GetPeriodEndsAt().AsTime().AddDate(1, 0, 0)) || !r.GetPeriodEndsAt().AsTime().Equal(term.GetExpiresAt().AsTime()) {
		t.Fatalf("renewed until %s, offered %s", r.GetPeriodEndsAt().AsTime(), term.GetExpiresAt().AsTime())
	}
	s.counts(1)
	history, err := b.Purchases.ListPurchases(ctx, connect.NewRequest(&bffmailv1.ListPurchasesRequest{}))
	if err != nil || len(history.Msg.GetPurchases()) != 2 || history.Msg.GetPurchases()[0].GetId() != r.GetId() {
		t.Fatalf("history %v %v", history, err)
	}
}

// Scenario 4: each service stops at the worst moment, and the purchase is still delivered once.
func TestChainBillingSurvivesRestarts(t *testing.T) {
	s := newShop(t, ChainTransport("h2c"))
	ctx := t.Context()
	b := s.customer("restarts")

	// billing is down when Stripe calls: Stripe is told to come back, and does.
	p, page := s.buy(b, s.order("one", 1))
	s.restartBilling(func() {
		s.Stripe.Pay(page.ID)
		e := s.Stripe.Events()[0]
		if code := s.webhook(e.Payload, s.Stripe.Signature(e.Payload)); code != http.StatusServiceUnavailable {
			t.Errorf("webhook while billing is down: %d", code)
		}
	})
	eventually(t, "billing is back", func() bool {
		e := s.Stripe.Events()[0]
		return s.webhook(e.Payload, s.Stripe.Signature(e.Payload)) == http.StatusOK
	})
	s.wait(b, p.GetId(), completed)

	// mail is down while the BFF wants to deliver. No webhook this time: billing asks by itself.
	p, page = s.buy(b, s.order("two", 1))
	s.restartMail(func() {
		s.Stripe.Pay(page.ID)
		s.hurry()
		eventually(t, "the delivery was tried", func() bool {
			row, err := s.BillingDB.Payment.Query().Where(payment.Reference(p.GetId())).WithSettlements().Only(ctx)
			return err == nil && len(row.Edges.Settlements) == 1 && row.Edges.Settlements[0].Result == "deferred"
		})
	})
	s.hurry()
	s.wait(b, p.GetId(), completed)

	// The BFF took the result, mail delivered it, and the BFF died before it could say so.
	p, page = s.buy(b, s.order("three", 1))
	s.BFF.StopSettler()
	s.Stripe.Pay(page.ID)
	s.deliverWebhooks()
	billing := s.directBilling()
	var claimed *billingv1.Settlement
	eventually(t, "the result can be claimed", func() bool {
		res, err := billing.ClaimSettlements(rpcauth.WithWorker(ctx), &billingv1.ClaimSettlementsRequest{Products: []string{"mail"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.GetSettlements()) > 0 {
			claimed = res.GetSettlements()[0]
		}
		return claimed != nil
	})
	pay := claimed.GetPayment()
	if _, err := s.directSettlement().SettlePurchase(rpcauth.WithWorker(ctx), &mailv1.SettlePurchaseRequest{PurchaseId: pay.GetReference(), PaymentId: pay.GetId(),
		Kind: mailv1.SettlementKind_SETTLEMENT_KIND_PAID, AmountMinor: pay.GetAmountMinor(), Currency: pay.GetCurrency()}); err != nil {
		t.Fatal(err)
	}
	next := s.RestartBFF(nil)
	if n, err := next.Settler().RunOnce(ctx); err != nil || n != 0 {
		t.Fatalf("another BFF took a leased result: %d %v", n, err)
	}
	// Two minutes later.
	if err := s.BillingDB.Settlement.Update().SetLeaseUntil(time.Now().Add(-time.Second)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	s.wait(b, p.GetId(), completed)
	eventually(t, "every result is taken", func() bool {
		s.hurry()
		open, err := s.BillingDB.Payment.Query().QuerySettlements().All(ctx)
		for _, r := range open {
			if r.AckedAt == nil {
				return false
			}
		}
		return err == nil && len(open) == 3
	})
	s.counts(3)
	if len(s.Google.Users()) != 3 || s.Stripe.Charged() != 3*yearly {
		t.Fatalf("%d accounts, charged %d", len(s.Google.Users()), s.Stripe.Charged())
	}
}

// directSettlement dials mail with the BFF's credential interceptor.
func (h *ChainHarness) directSettlement() mailv1.SettlementServiceClient {
	h.T.Helper()
	conn, err := grpc.NewClient(h.Mail.GRPCAddr(), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(h.signer, "mail")))
	if err != nil {
		h.T.Fatal(err)
	}
	h.T.Cleanup(func() { _ = conn.Close() })
	return mailv1.NewSettlementServiceClient(conn)
}

// Nobody but the background identity can tell mail that something was paid.
func TestChainBillingUsersCannotSettle(t *testing.T) {
	s := newShop(t, ChainTransport("h2c"))
	b := s.customer("cheater")
	p, _ := s.buy(b, s.order("free", 1))
	pay := s.payment(p.GetId())
	client := s.directSettlement()
	for name, ctx := range map[string]context.Context{
		"the buyer":                    asCaller(t.Context(), pay.User),
		"every administrator":          asCaller(t.Context(), pay.User, "ozid-admin", "mail-admin", "billing-admin", "metro-admin"),
		"a user with the role":         asCaller(t.Context(), pay.User, rpcauth.WorkerRole),
		"the subject without the role": asCaller(t.Context(), rpcauth.WorkerSubject, "mail-admin"),
	} {
		_, err := client.SettlePurchase(ctx, &mailv1.SettlePurchaseRequest{PurchaseId: p.GetId(), PaymentId: pay.ID, Kind: mailv1.SettlementKind_SETTLEMENT_KIND_PAID, AmountMinor: yearly, Currency: "USD"})
		if status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
	}
	s.counts(0)
}

// Scenarios 6 and 7: cancelling frees the place, and against a payment at the same moment the outcome
// is either delivered, or closed and not charged.
func TestChainBillingCancelling(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	b := s.customer("undecided")
	cancel := func(id string) *bffmailv1.Purchase {
		res, err := b.Purchases.CancelPurchase(ctx, mailWrite(b, &bffmailv1.CancelPurchaseRequest{PurchaseId: id}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetPurchase()
	}
	p, page := s.buy(b, s.order("maybe", 1))
	if _, err := b.Purchases.CreatePurchase(ctx, mailWrite(b, s.order("second", 1))); mailReason(err) != "purchase_pending" {
		t.Fatalf("a second unpaid purchase: %v", err)
	}
	other := s.customer("other")
	if _, err := other.Purchases.CreatePurchase(ctx, mailWrite(other, s.order("maybe", 1))); mailReason(err) != "address_in_use" {
		t.Fatalf("a reserved address: %v", err)
	}
	if got := cancel(p.GetId()); got.GetState() != closedState || got.GetReason() != "cancelled" || s.Stripe.Pay(page.ID) {
		t.Fatalf("cancelled: %v", got)
	}
	taken, page := s.buy(other, s.order("maybe", 1)) // free again at once
	s.Stripe.Pay(page.ID)
	s.deliverWebhooks()
	s.wait(other, taken.GetId(), completed)

	delivered := 1
	for i := range 6 {
		p, page := s.buy(b, s.order("race"+string(rune('a'+i)), 1))
		paid := false
		if i == 0 {
			// The payer is faster by a hair: right before Stripe gets the request to end the page.
			s.Stripe.Before(func(r fakestripe.Request) {
				if strings.HasSuffix(r.Path, page.ID+"/expire") {
					paid = s.Stripe.Pay(page.ID) || paid
				}
			})
			cancel(p.GetId())
			s.Stripe.Before(nil)
			if !paid {
				t.Fatal("the race was not won by the payer")
			}
		} else {
			var wg sync.WaitGroup
			wg.Go(func() { paid = s.Stripe.Pay(page.ID) })
			wg.Go(func() { cancel(p.GetId()) })
			wg.Wait()
		}
		s.deliverWebhooks()
		if !paid {
			s.wait(b, p.GetId(), closedState)
			continue
		}
		s.wait(b, p.GetId(), completed)
		if delivered++; delivered == 4 {
			break // the domain has room for five
		}
	}
	if s.Stripe.Charged() != int64(delivered)*yearly {
		t.Fatalf("charged %d for %d mailboxes", s.Stripe.Charged(), delivered)
	}
	s.counts(delivered)
}

// Scenario 8, and the address that turns out to be taken only when the account is made: the money goes
// back by itself, and nobody else is affected.
func TestChainBillingUndeliverableIsRefunded(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	late, winner, unlucky := s.customer("late"), s.customer("winner"), s.customer("unlucky")
	p, page := s.buy(late, s.order("wanted", 1))
	if err := s.MailDB.Purchase.UpdateOneID(p.GetId()).SetStatus(purchase.StatusClosed).SetReasonCode("expired").Exec(ctx); err != nil {
		t.Fatal(err)
	}
	w, winnerPage := s.buy(winner, s.order("wanted", 1))
	s.Stripe.Pay(winnerPage.ID)
	s.Stripe.Pay(page.ID)
	u, unluckyPage := s.buy(unlucky, s.order("somebody", 1))
	s.Google.AddUser(mailfake.User{Email: "somebody@" + mailDomain, GivenName: "Somebody"})
	s.Stripe.Pay(unluckyPage.ID)
	s.deliverWebhooks()
	s.wait(winner, w.GetId(), completed)
	eventually(t, "both are refunded", func() bool {
		s.hurry()
		return s.state(late, p.GetId()).GetState() == refundedDone && s.state(unlucky, u.GetId()).GetState() == refundedDone
	})
	if got := s.state(late, p.GetId()); got.GetReason() != "address_in_use" || got.GetMailboxId() != "" {
		t.Fatalf("late: %v", got)
	}
	if s.Stripe.Charged() != yearly || len(s.Stripe.Refunds()) != 2 {
		t.Fatalf("kept %d after %d refunds", s.Stripe.Charged(), len(s.Stripe.Refunds()))
	}
	if account, _ := s.Google.UserByEmail("somebody@" + mailDomain); account.Suspended || account.GivenName != "Somebody" {
		t.Fatalf("the account that was there changed: %+v", account)
	}
	if n := s.MailDB.Mailbox.Query().Where(mailboxes.StatusEQ(mailboxes.StatusActive)).CountX(ctx); n != 1 {
		t.Fatalf("%d mailboxes in use", n)
	}
}

// Scenario 14: every method answers for somebody else's purchase like for one that never existed.
func TestChainBillingForeignPurchaseIsNotFound(t *testing.T) {
	s := newShop(t)
	owner, stranger := s.customer("owner"), s.customer("stranger")
	p, _ := s.buy(owner, s.order("mine", 1))
	calls := func(id string) map[string]func(context.Context) error {
		return map[string]func(context.Context) error{
			"GetPurchase": func(ctx context.Context) error {
				_, err := stranger.Purchases.GetPurchase(ctx, connect.NewRequest(&bffmailv1.GetPurchaseRequest{PurchaseId: id}))
				return err
			},
			"ResumeCheckout": func(ctx context.Context) error {
				_, err := stranger.Purchases.ResumeCheckout(ctx, mailWrite(stranger, &bffmailv1.ResumeCheckoutRequest{PurchaseId: id}))
				return err
			},
			"CancelPurchase": func(ctx context.Context) error {
				_, err := stranger.Purchases.CancelPurchase(ctx, mailWrite(stranger, &bffmailv1.CancelPurchaseRequest{PurchaseId: id}))
				return err
			},
			"ListOffers": func(ctx context.Context) error {
				_, err := stranger.Purchases.ListOffers(ctx, connect.NewRequest(&bffmailv1.ListOffersRequest{MailboxId: id}))
				return err
			},
			"CreatePurchase": func(ctx context.Context) error {
				_, err := stranger.Purchases.CreatePurchase(ctx, mailWrite(stranger, &bffmailv1.CreatePurchaseRequest{MutationId: uuid.NewString(), Kind: bffmailv1.PurchaseKind_PURCHASE_KIND_RENEW, MailboxId: id, Years: 1}))
				return err
			},
		}
	}
	methods := bffmailv1.File_bff_mail_v1_purchase_proto.Services().ByName(protoreflect.Name("PurchaseService")).Methods()
	for i := range methods.Len() {
		if name := string(methods.Get(i).Name()); name != "ListPurchases" && calls("")[name] == nil {
			t.Errorf("%s is not covered", name)
		}
	}
	for name, call := range calls(p.GetId()) {
		foreign, missing := call(t.Context()), calls(uuid.NewString())[name](t.Context())
		if connect.CodeOf(foreign) != connect.CodeNotFound || missing == nil || foreign.Error() != missing.Error() || mailReason(foreign) != "not_found" {
			t.Errorf("%s: foreign %v, missing %v", name, foreign, missing)
		}
	}
	list, err := stranger.Purchases.ListPurchases(t.Context(), connect.NewRequest(&bffmailv1.ListPurchasesRequest{}))
	if err != nil || len(list.Msg.GetPurchases()) != 0 {
		t.Fatalf("the stranger sees %v %v", list, err)
	}
	if got := s.state(owner, p.GetId()); got.GetState() != awaiting {
		t.Fatalf("the purchase changed: %v", got)
	}
}

// Scenario 15: the account is closed while the page is open, and while the money is on its way. The
// page ends, the money goes back, no mailbox is made, and the payments stay without the user.
func TestChainBillingClosingTheAccount(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	leave := func(b *Browser) {
		t.Helper()
		if err := b.DeleteAccount(ctx, &bffv1.DeleteAccountRequest{Confirmation: "DELETE", MutationId: "close-1"}); err != nil {
			t.Fatal(err)
		}
	}
	open, paid := s.customer("leaves-open"), s.customer("leaves-paid")
	p1, page1 := s.buy(open, s.order("open", 1))
	p2, page2 := s.buy(paid, s.order("paid", 1))
	users := []string{s.payment(p1.GetId()).User, s.payment(p2.GetId()).User}
	leave(open)
	eventually(t, "the open page is ended", func() bool { return s.payment(p1.GetId()).Status == payment.StatusClosed })
	if s.Stripe.Pay(page1.ID) {
		t.Fatal("the page of a closed account can be paid")
	}
	// Paid at Stripe, but nobody here knows yet when the account is closed.
	s.Stripe.Pay(page2.ID)
	leave(paid)
	s.deliverWebhooks()
	eventually(t, "the money is sent back", func() bool { return s.payment(p2.GetId()).Status == payment.StatusRefunded })
	eventually(t, "mail knows", func() bool {
		return s.MailDB.Purchase.GetX(ctx, p2.GetId()).Status == purchase.StatusRefunded
	})
	s.counts(0)
	if s.Stripe.Charged() != 0 {
		t.Fatalf("%d kept", s.Stripe.Charged())
	}
	if r := s.BillingDB.Refund.Query().Where(refund.StatusEQ(refund.StatusSucceeded)).OnlyX(ctx); r.ReasonCode != "account_closed" {
		t.Fatalf("refund %+v", r)
	}
	for _, id := range []string{p1.GetId(), p2.GetId()} {
		if s.payment(id).User != "" {
			t.Fatal("a payment still names the user")
		}
	}
	for _, user := range users {
		for _, table := range []string{"payments", "refunds", "settlements", "provider_events", "audit_logs"} {
			var n int
			if err := s.BillingSQL.QueryRowContext(ctx, `SELECT count(*) FROM `+table+` x WHERE strpos(x::text, $1) > 0`, user).Scan(&n); err != nil || n != 0 {
				t.Errorf("billing's %s name the user (%d, %v)", table, n, err)
			}
		}
	}
}

// Scenario 16: without billing nothing can be bought, and everything else goes on.
func TestChainBillingOutage(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	b := s.customer("patient")
	me, err := b.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	box := grantMailbox(t, s.ChainHarness, s.admin, me.GetId(), "granted")
	bought, page := s.buy(b, s.order("before", 1))
	if err = s.Billing.Shutdown(); err != nil {
		t.Fatal(err)
	}
	s.BillingHTTP.Close()
	offers, err := b.Purchases.ListOffers(ctx, connect.NewRequest(&bffmailv1.ListOffersRequest{}))
	if err != nil || !offers.Msg.GetEnabled() || offers.Msg.GetPaymentsAvailable() {
		t.Fatalf("offers %v %v", offers, err)
	}
	stranger := s.customer("new-buyer")
	if _, err = stranger.Purchases.CreatePurchase(ctx, mailWrite(stranger, s.order("during", 1))); mailReason(err) != "billing_unavailable" {
		t.Fatalf("buying: %v", err)
	}
	if n := s.MailDB.Purchase.Query().Where(purchase.LocalPart("during")).CountX(ctx); n != 0 {
		t.Fatal("a place was reserved although nobody can pay")
	}
	if _, err = b.Purchases.CancelPurchase(ctx, mailWrite(b, &bffmailv1.CancelPurchaseRequest{PurchaseId: bought.GetId()})); mailReason(err) != "billing_unavailable" {
		t.Fatalf("cancelling: %v", err)
	}
	if got := s.state(b, bought.GetId()); got.GetState() != awaiting || !s.Stripe.Pay(page.ID) {
		t.Fatalf("the open purchase: %v", got)
	}
	// Paid, and the reservation runs out before anybody can ask: nobody is told that they were not charged.
	if err = s.MailDB.Purchase.UpdateOneID(bought.GetId()).SetStatus(purchase.StatusClosed).SetReasonCode("expired").Exec(ctx); err != nil {
		t.Fatal(err)
	}
	list, err := b.Purchases.ListPurchases(ctx, connect.NewRequest(&bffmailv1.ListPurchasesRequest{}))
	if err != nil {
		t.Fatalf("history %v %v", list, err)
	}
	for _, got := range []bffmailv1.PurchaseState{s.state(b, bought.GetId()).GetState(), list.Msg.GetPurchases()[0].GetState()} {
		if got != bffmailv1.PurchaseState_PURCHASE_STATE_CONFIRMING {
			t.Errorf("paid while billing is down: %v", got)
		}
	}
	for path, want := range map[string]int{"/readyz": http.StatusOK, "/readyz/mail": http.StatusOK, "/readyz/billing": http.StatusServiceUnavailable} {
		if got := httpStatus(t, s.BFFURL+path); got != want {
			t.Errorf("%s: %d", path, got)
		}
	}
	if _, err = b.Messages.ListThreads(ctx, connect.NewRequest(&bffmailv1.ListThreadsRequest{MailboxId: box.GetId()})); err != nil {
		t.Errorf("reading mail: %v", err)
	}
	if _, err = b.Mailbox.GetVacation(ctx, connect.NewRequest(&bffmailv1.GetVacationRequest{MailboxId: box.GetId()})); err != nil {
		t.Errorf("settings: %v", err)
	}
	other, err := stranger.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	grantMailbox(t, s.ChainHarness, s.admin, other.GetId(), "still")
	if _, err = b.GetFootprints(ctx); err != nil {
		t.Errorf("another product: %v", err)
	}
}

func TestChainWithoutBilling(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{})
	b := h.FreshBrowser()
	if _, err := b.Register(t.Context(), "no-shop", "", "N"); err != nil {
		t.Fatal(err)
	}
	offers, err := b.Purchases.ListOffers(t.Context(), connect.NewRequest(&bffmailv1.ListOffersRequest{}))
	if err != nil || offers.Msg.GetEnabled() || len(offers.Msg.GetOffers()) != 0 {
		t.Fatalf("offers %v %v", offers, err)
	}
	_, err = b.Purchases.CreatePurchase(t.Context(), mailWrite(b, &bffmailv1.CreatePurchaseRequest{MutationId: "m", Kind: bffmailv1.PurchaseKind_PURCHASE_KIND_NEW, Years: 1}))
	if mailReason(err) != "purchases_disabled" {
		t.Fatalf("buying: %v", err)
	}
	if got := httpStatus(t, h.BFFURL+"/readyz/billing"); got != http.StatusNotFound {
		t.Fatalf("/readyz/billing: %d", got)
	}
	if code := h.webhook([]byte("{}"), "t=1,v1=00"); code != http.StatusNotFound {
		t.Fatalf("the webhook without billing: %d", code)
	}
}

// Scenario 18 for the whole stack: what a payment brings along stays out of every log.
func TestChainBillingLogsNothingSecret(t *testing.T) {
	sink := captureLogs(t)
	s := newShop(t)
	b := s.customer("discreet")
	p, page := s.buy(b, s.order("discreet", 1))
	s.Stripe.Pay(page.ID)
	e := s.Stripe.Events()[0]
	signature := s.Stripe.Signature(e.Payload)
	s.webhook(append([]byte(" "), e.Payload...), signature)
	s.Stripe.FailWith(func(fakestripe.Request) int { return http.StatusInternalServerError })
	s.webhook(e.Payload, signature)
	eventually(t, "a failure is logged", func() bool { return strings.Contains(sink.String(), "check will be repeated") })
	s.Stripe.FailWith(nil)
	s.hurry()
	s.wait(b, p.GetId(), completed)
	logged := sink.String()
	if !strings.Contains(logged, "stripe webhook refused") {
		t.Fatal("the log is not the one of the BFF")
	}
	cred := s.Stripe.Credentials()
	for what, needle := range map[string]string{"the API key": cred.SecretKey, "the webhook secret": cred.WebhookSecrets[0], "a signature": strings.Split(signature, "v1=")[1][:64],
		"the checkout address": "checkout.stripe.com", "the payer's address": fakestripe.PayerEmail, "the payer's name": fakestripe.PayerName, "the bought address": "discreet@" + mailDomain,
		"a webhook's content": "client_reference_id"} {
		if strings.Contains(logged, needle) {
			t.Errorf("the logs hold %s", what)
		}
	}
}
