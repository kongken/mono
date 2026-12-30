package e2e_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/kongken/mono/internal/billing/ent/payment"
	mailboxes "github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/purchase"
	mailfake "github.com/kongken/mono/internal/mail/fakegoogle"
	"github.com/kongken/mono/internal/platform/rpcauth"
	bffbillingv1 "github.com/kongken/mono/pkg/proto/bff/billing/v1"
	"github.com/kongken/mono/pkg/proto/bff/billing/v1/bffbillingv1connect"
	bffmailv1 "github.com/kongken/mono/pkg/proto/bff/mail/v1"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	usersrvv1 "github.com/kongken/mono/pkg/proto/usersrv/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

// billingReason returns the machine-readable reason of a refusal in the payment section.
func billingReason(err error) string {
	var ce *connect.Error
	if errors.As(err, &ce) {
		for _, d := range ce.Details() {
			if v, derr := d.Value(); derr == nil {
				if e, ok := v.(*bffbillingv1.ErrorDetail); ok {
					return e.GetReason()
				}
			}
		}
	}
	return ""
}

func (s *shop) cashier() *Browser {
	s.T.Helper()
	b := s.FreshBrowser()
	if err := b.LoginWithRoles(s.T.Context(), "cashier", "billing-admin"); err != nil {
		s.T.Fatal(err)
	}
	return b
}

func (s *shop) look(cashier *Browser, purchaseID string) *bffbillingv1.GetPaymentResponse {
	s.T.Helper()
	res, err := cashier.Billing.GetPayment(s.T.Context(), connect.NewRequest(&bffbillingv1.GetPaymentRequest{PaymentId: s.payment(purchaseID).ID}))
	if err != nil {
		s.T.Fatal(err)
	}
	return res.Msg
}

func (s *shop) refund(cashier *Browser, purchaseID string, confirm bool) (*bffbillingv1.AdminPayment, error) {
	s.T.Helper()
	p := s.look(cashier, purchaseID).GetPayment()
	res, err := cashier.Billing.RefundPayment(s.T.Context(), mailWrite(cashier, &bffbillingv1.RefundPaymentRequest{PaymentId: p.GetPayment().GetId(), ExpectedRevision: p.GetRevision(),
		Note: "用户要求退款", ConfirmOutsidePolicy: confirm}))
	if err != nil {
		return nil, err
	}
	return res.Msg.GetPayment(), nil
}

// bought pays for a purchase and waits until it is delivered.
func (s *shop) bought(b *Browser, req *bffmailv1.CreatePurchaseRequest) *bffmailv1.Purchase {
	s.T.Helper()
	p, page := s.buy(b, req)
	s.Stripe.Pay(page.ID)
	s.deliverWebhooks()
	return s.wait(b, p.GetId(), completed)
}

// Scenarios 12 and 20 through the console: within the policy one click is enough, outside of it a
// confirmation; only the latest purchase; and clicking again returns nothing twice.
func TestChainBillingAdminRefund(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	cashier, b := s.cashier(), s.customer("regretful")
	first := s.bought(b, s.order("regret", 1))
	view := s.look(cashier, first.GetId())
	if terms := view.GetTerms(); !terms.GetKnown() || !terms.GetDelivered() || !terms.GetRefundable() || !terms.GetWithinPolicy() || terms.GetMailboxId() != first.GetMailboxId() {
		t.Fatalf("terms %v", terms)
	}
	if p := view.GetPayment(); p.GetPayment().GetStatus() != bffbillingv1.PaymentStatus_PAYMENT_STATUS_PAID || p.GetUserId() == "" || p.GetLivemode() || len(p.GetSettlements()) != 1 {
		t.Fatalf("payment %v", p)
	}
	renewed := s.bought(b, &bffmailv1.CreatePurchaseRequest{MutationId: uuid.NewString(), Kind: bffmailv1.PurchaseKind_PURCHASE_KIND_RENEW, MailboxId: first.GetMailboxId(), Years: 1, ExpectedAmountMinor: yearly})
	if _, err := s.refund(cashier, first.GetId(), true); billingReason(err) != "not_latest_purchase" {
		t.Fatalf("refunding below a renewal: %v", err)
	}

	// An old password check is not enough for sending money back.
	s.ageSession(cashier, 16*time.Minute)
	if _, err := s.refund(cashier, renewed.GetId(), false); billingReason(err) != "reauth_required" {
		t.Fatalf("with an old password check: %v", err)
	}
	s.ageSession(cashier, 0)
	p := s.look(cashier, renewed.GetId()).GetPayment()
	if _, err := cashier.Billing.RefundPayment(ctx, mailWrite(cashier, &bffbillingv1.RefundPaymentRequest{PaymentId: p.GetPayment().GetId(), ExpectedRevision: p.GetRevision()})); billingReason(err) != "invalid_note" {
		t.Fatalf("without a reason: %v", err)
	}
	for range 3 {
		if _, err := s.refund(cashier, renewed.GetId(), false); err != nil {
			t.Fatal(err)
		}
	}
	s.wait(b, renewed.GetId(), refundedDone)
	order := s.MailDB.Order.Query().OnlyX(ctx)
	if !order.ExpiresAt.Equal(first.GetPeriodEndsAt().AsTime()) || len(s.Stripe.Refunds()) != 1 || s.Stripe.Charged() != yearly {
		t.Fatalf("runs until %s, want %s; %d refunds", order.ExpiresAt, first.GetPeriodEndsAt().AsTime(), len(s.Stripe.Refunds()))
	}

	// Eight days after the delivery the policy is over.
	if err := s.MailDB.Purchase.UpdateOneID(first.GetId()).SetFulfilledAt(time.Now().Add(-8 * 24 * time.Hour)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if terms := s.look(cashier, first.GetId()).GetTerms(); terms.GetWithinPolicy() || !terms.GetRefundable() {
		t.Fatalf("terms after eight days %v", terms)
	}
	if _, err := s.refund(cashier, first.GetId(), false); billingReason(err) != "outside_policy" {
		t.Fatalf("outside the policy without a confirmation: %v", err)
	}
	if n := len(s.Stripe.Refunds()); n != 1 {
		t.Fatalf("%d refunds", n)
	}
	if _, err := s.refund(cashier, first.GetId(), true); err != nil {
		t.Fatal(err)
	}
	s.wait(b, first.GetId(), refundedDone)
	m := s.MailDB.Mailbox.Query().OnlyX(ctx)
	if m.Status != mailboxes.StatusCancelled || m.DeleteAfter == nil || time.Until(*m.DeleteAfter) < 29*24*time.Hour || s.Stripe.Charged() != 0 {
		t.Fatalf("mailbox %+v, kept %d", m, s.Stripe.Charged())
	}
	_, err := s.admin.MailAdmin.ConfirmDeleteMailbox(ctx, mailWrite(s.admin, &bffmailv1.ConfirmDeleteMailboxRequest{MailboxId: m.ID, ExpectedRevision: m.Revision}))
	if mailReason(err) != "retention_not_over" {
		t.Fatalf("deleting right after the refund: %v", err)
	}
	logs, err := cashier.Billing.ListAuditLogs(ctx, connect.NewRequest(&bffbillingv1.ListAuditLogsRequest{Action: "payment.refund"}))
	if err != nil || len(logs.Msg.GetLogs()) == 0 || logs.Msg.GetLogs()[0].GetActorKind() != "admin" || logs.Msg.GetLogs()[0].GetActorId() == "" {
		t.Fatalf("audit %v %v", logs, err)
	}
}

// Scenario 13: a refund Stripe does not carry out is on the list of problems until it is repaired.
func TestChainBillingAdminFailedRefund(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	cashier, b := s.cashier(), s.customer("unlucky")
	p := s.bought(b, s.order("unlucky", 1))
	problems := func() []*bffbillingv1.AdminPayment {
		res, err := cashier.Billing.ListPayments(ctx, connect.NewRequest(&bffbillingv1.ListPaymentsRequest{NeedsAttention: true}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetPayments()
	}
	if len(problems()) != 0 {
		t.Fatalf("problems from the start: %v", problems())
	}
	s.Stripe.RefuseRefunds("charge_disputed")
	if _, err := s.refund(cashier, p.GetId(), false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the failure is listed", func() bool { return len(problems()) == 1 })
	if got := problems()[0]; !slices.Contains(got.GetAttention(), "refund_failed") || got.GetRefunds()[0].GetStatus() != bffbillingv1.RefundStatus_REFUND_STATUS_FAILED ||
		got.GetPayment().GetStatus() != bffbillingv1.PaymentStatus_PAYMENT_STATUS_PAID {
		t.Fatalf("problem %v", got)
	}
	if got := s.state(b, p.GetId()); got.GetState() != completed {
		t.Fatalf("something was taken back without a refund: %v", got)
	}
	s.Stripe.RefuseRefunds("")
	if _, err := s.refund(cashier, p.GetId(), false); err != nil {
		t.Fatal(err)
	}
	s.wait(b, p.GetId(), refundedDone)
	if len(problems()) != 0 {
		t.Fatalf("still listed: %v", problems())
	}

	// Weeks later the bank sends the money back: listed again, and refunded a second time.
	s.Stripe.SetRefund(s.look(cashier, p.GetId()).GetPayment().GetRefunds()[0].GetProviderRefundId(), "failed")
	s.deliverWebhooks()
	eventually(t, "the returned refund is listed", func() bool { return len(problems()) == 1 })
	if got := problems()[0].GetPayment().GetStatus(); got != bffbillingv1.PaymentStatus_PAYMENT_STATUS_REFUNDED {
		t.Fatalf("payment is %v", got)
	}
	if _, err := s.refund(cashier, p.GetId(), false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the money is out again", func() bool { return len(problems()) == 0 && s.Stripe.Charged() == 0 })
	if got := s.MailDB.Mailbox.Query().OnlyX(ctx).Status; got != mailboxes.StatusCancelled {
		t.Fatalf("mailbox is %s", got)
	}
}

// Scenario 14: payments need billing-admin and nothing else gives it; it gives nothing else; and the
// console's perimeter applies.
func TestChainBillingAdminNeedsTheRole(t *testing.T) {
	s := newShop(t, ChainTransport("h2c"))
	ctx := t.Context()
	calls := func(b *Browser, c bffbillingv1connect.BillingAdminServiceClient) map[string]func() error {
		return map[string]func() error{
			"ListPayments": func() error {
				_, err := c.ListPayments(ctx, connect.NewRequest(&bffbillingv1.ListPaymentsRequest{}))
				return err
			},
			"GetPayment": func() error {
				_, err := c.GetPayment(ctx, connect.NewRequest(&bffbillingv1.GetPaymentRequest{PaymentId: uuid.NewString()}))
				return err
			},
			"RefundPayment": func() error {
				_, err := c.RefundPayment(ctx, mailWrite(b, &bffbillingv1.RefundPaymentRequest{PaymentId: uuid.NewString(), Note: "x"}))
				return err
			},
			"RetrySettlement": func() error {
				_, err := c.RetrySettlement(ctx, mailWrite(b, &bffbillingv1.RetrySettlementRequest{SettlementId: uuid.NewString()}))
				return err
			},
			"ListAuditLogs": func() error {
				_, err := c.ListAuditLogs(ctx, connect.NewRequest(&bffbillingv1.ListAuditLogsRequest{}))
				return err
			},
		}
	}
	methods := bffbillingv1.File_bff_billing_v1_admin_proto.Services().Get(0).Methods()
	others := s.FreshBrowser()
	if err := others.LoginWithRoles(ctx, "every-other-role", "metro-admin", "ozid-admin", "mail-admin"); err != nil {
		t.Fatal(err)
	}
	user, cashier := s.customer("plain"), s.cashier()
	for i := range methods.Len() {
		name := string(methods.Get(i).Name())
		if calls(user, user.Billing)[name] == nil {
			t.Fatalf("%s is not covered", name)
		}
		for who, b := range map[string]*Browser{"a user": user, "every other administrator": others} {
			if err := calls(b, b.Billing)[name](); connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Errorf("%s by %s: %v", name, who, err)
			}
		}
		if err := calls(cashier, cashier.Billing)[name](); err != nil && connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("%s by billing-admin: %v", name, err)
		}
		// From anywhere but the console it is refused before the session is looked at.
		direct := bffbillingv1connect.NewBillingAdminServiceClient(cashier.HTTP, cashier.APIURL)
		if err := calls(cashier, direct)[name](); err == nil || connect.CodeOf(err) == connect.CodeNotFound {
			t.Errorf("%s from another origin: %v", name, err)
		}
	}
	// The services check the role again: behind the BFF nothing else opens them.
	for name, roles := range map[string][]string{"a user": nil, "every other administrator": {"metro-admin", "ozid-admin", "mail-admin"}, "a user with the background role": {rpcauth.WorkerRole}} {
		if _, err := s.directSettlement().GetRefundTerms(asCaller(ctx, uuid.NewString(), roles...), &mailv1.GetRefundTermsRequest{PurchaseId: uuid.NewString()}); status.Code(err) != codes.PermissionDenied {
			t.Errorf("mail answers %s: %v", name, err)
		}
	}
	if _, err := cashier.MailAdmin.ListPlans(ctx, connect.NewRequest(&bffmailv1.ListPlansRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("billing-admin in the mail section: %v", err)
	}
}

// Amounts that do not match wait for an administrator, who can deliver again or refund.
func TestChainBillingAdminMismatch(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	cashier, b := s.cashier(), s.customer("mismatch")
	p, page := s.buy(b, s.order("mismatch", 1))
	if _, err := s.MailSQL.ExecContext(ctx, `UPDATE purchases SET amount_minor = amount_minor + 1 WHERE id = $1`, p.GetId()); err != nil {
		t.Fatal(err)
	}
	s.Stripe.Pay(page.ID)
	s.deliverWebhooks()
	eventually(t, "the mismatch is put aside", func() bool {
		return slices.Contains(s.look(cashier, p.GetId()).GetPayment().GetAttention(), "delivery_mismatch")
	})
	s.counts(0)
	if len(s.Stripe.Refunds()) != 0 {
		t.Fatal("a mismatch was refunded by itself")
	}
	if _, err := s.MailSQL.ExecContext(ctx, `UPDATE purchases SET amount_minor = amount_minor - 1 WHERE id = $1`, p.GetId()); err != nil {
		t.Fatal(err)
	}
	waiting := s.look(cashier, p.GetId()).GetPayment().GetSettlements()[0]
	if _, err := cashier.Billing.RetrySettlement(ctx, mailWrite(cashier, &bffbillingv1.RetrySettlementRequest{SettlementId: waiting.GetId()})); err != nil {
		t.Fatal(err)
	}
	s.wait(b, p.GetId(), completed)
	s.counts(1)

	// Refunding it is the other way out, and then nothing is left to look at.
	other := s.customer("mismatch-refunded")
	p, page = s.buy(other, s.order("mismatch-two", 1))
	if _, err := s.MailSQL.ExecContext(ctx, `UPDATE purchases SET amount_minor = amount_minor + 1 WHERE id = $1`, p.GetId()); err != nil {
		t.Fatal(err)
	}
	s.Stripe.Pay(page.ID)
	s.deliverWebhooks()
	eventually(t, "the second mismatch is put aside", func() bool { return len(s.look(cashier, p.GetId()).GetPayment().GetAttention()) == 1 })
	if _, err := s.refund(cashier, p.GetId(), false); err != nil {
		t.Fatal(err)
	}
	s.wait(other, p.GetId(), refundedDone)
	eventually(t, "every result is taken and nothing needs attention", func() bool {
		got := s.look(cashier, p.GetId()).GetPayment()
		return len(got.GetSettlements()) == 2 && len(got.GetAttention()) == 0 &&
			!slices.ContainsFunc(got.GetSettlements(), func(r *bffbillingv1.AdminSettlement) bool { return r.GetAckedAt() == nil })
	})
	s.counts(1)
}

// Paid, never made, and then cancelled by a mail administrator who knows nothing of payments: the money
// goes back by itself.
func TestChainBillingCancelledBeforeUseIsRefunded(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	b := s.customer("never-made")
	p, page := s.buy(b, s.order("never", 1))
	s.Google.FailWith(func(mailfake.Request) int { return http.StatusServiceUnavailable })
	s.Stripe.Pay(page.ID)
	s.deliverWebhooks()
	s.wait(b, p.GetId(), bffmailv1.PurchaseState_PURCHASE_STATE_PROVISIONING)
	// More than an hour later the service has given up.
	for _, q := range []string{`DELETE FROM provider_jobs`, `UPDATE mailboxes SET status = 'failed', last_error_code = 'provider_unavailable'`} {
		if _, err := s.MailSQL.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	s.Google.FailWith(nil)
	m := s.MailDB.Mailbox.Query().OnlyX(ctx)
	if _, err := s.admin.MailAdmin.CancelMailbox(ctx, mailWrite(s.admin, &bffmailv1.CancelMailboxRequest{MailboxId: m.ID, ExpectedRevision: m.Revision})); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the money is back", func() bool {
		s.hurry()
		return s.state(b, p.GetId()).GetState() == refundedDone && s.Stripe.Charged() == 0
	})
	if got := s.state(b, p.GetId()); got.GetReason() != "not_provisioned" || len(s.Stripe.Refunds()) != 1 {
		t.Fatalf("%v after %d refunds", got, len(s.Stripe.Refunds()))
	}
}

// While mail cannot be asked about the terms nothing is refunded.
func TestChainBillingAdminNeedsTheTerms(t *testing.T) {
	s := newShop(t)
	cashier, b := s.cashier(), s.customer("terms")
	p := s.bought(b, s.order("terms", 1))
	s.restartMail(func() {
		if view := s.look(cashier, p.GetId()); view.GetTerms() != nil {
			t.Errorf("terms while mail is down: %v", view.GetTerms())
		}
		if _, err := s.refund(cashier, p.GetId(), true); billingReason(err) != "terms_unavailable" {
			t.Errorf("refund while mail is down: %v", err)
		}
	})
	if s.payment(p.GetId()).Status != payment.StatusPaid || len(s.Stripe.Refunds()) != 0 {
		t.Fatal("refunded without the terms")
	}
}

// Refunded in Stripe's dashboard: the mailbox stops like after a refund here. A dispute only shows up.
func TestChainBillingExternalRefundAndDispute(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	cashier, a, b := s.cashier(), s.customer("outside"), s.customer("disputed")
	refunded, disputed := s.bought(a, s.order("outside", 1)), s.bought(b, s.order("disputed", 1))
	s.Stripe.RefundOutside(s.look(cashier, refunded.GetId()).GetPayment().GetProviderPaymentId(), yearly)
	s.Stripe.Dispute(s.look(cashier, disputed.GetId()).GetPayment().GetProviderPaymentId(), "needs_response")
	s.deliverWebhooks()
	s.wait(a, refunded.GetId(), refundedDone)
	eventually(t, "the dispute is listed", func() bool {
		return slices.Contains(s.look(cashier, disputed.GetId()).GetPayment().GetAttention(), "disputed")
	})
	for id, want := range map[string]mailboxes.Status{refunded.GetMailboxId(): mailboxes.StatusCancelled, disputed.GetMailboxId(): mailboxes.StatusActive} {
		if got := s.MailDB.Mailbox.GetX(ctx, id).Status; got != want {
			t.Errorf("mailbox is %s, want %s", got, want)
		}
	}
	if n := s.MailDB.Purchase.Query().Where(purchase.StatusEQ(purchase.StatusRefunded)).CountX(ctx); n != 1 {
		t.Fatalf("%d refunded", n)
	}
}

// The reminder reaches the login address once, without the address of the mailbox; and no user can ask
// for one to be sent.
func TestChainMailExpiryReminder(t *testing.T) {
	h := adminHarness(t, loopback, ChainMail{}, ChainTransport("h2c"))
	ctx := t.Context()
	admin, owner := mailAdmin(t, h), h.FreshBrowser()
	userID, err := owner.Register(ctx, "forgetful", "", "F")
	if err != nil {
		t.Fatal(err)
	}
	box := grantMailbox(t, h, admin, userID, "forgetful-box")
	if _, err = h.MailSQL.ExecContext(ctx, `UPDATE orders SET starts_at = now() - interval '300 days', expires_at = now() + interval '6 days 12 hours'`); err != nil {
		t.Fatal(err)
	}
	before := len(h.Inbox.To(emailFor("forgetful")))
	for range 3 {
		if _, err = h.BFF.Reminders().RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		h.DeliverMail()
	}
	mails := h.Inbox.To(emailFor("forgetful"))[before:]
	if len(mails) != 1 || !strings.Contains(mails[0].Text, "7 天") || !strings.Contains(mails[0].Subject, "OzMail") {
		t.Fatalf("%d mails: %+v", len(mails), mails)
	}
	if strings.Contains(mails[0].Text+mails[0].HTML+mails[0].Subject, "forgetful-box") {
		t.Fatal("the mail names the mailbox")
	}
	dial := func(addr, audience string) *grpc.ClientConn {
		conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(h.signer, audience)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	for name, as := range map[string]context.Context{"a user": asCaller(ctx, userID), "an administrator": asCaller(ctx, userID, "ozid-admin", "mail-admin"), "a user with the role": asCaller(ctx, userID, rpcauth.WorkerRole)} {
		_, err := usersrvv1.NewReminderServiceClient(dial(h.Usersrv.GRPCAddr(), "usersrv")).SendExpiryReminder(as, &usersrvv1.SendExpiryReminderRequest{ReminderId: uuid.NewString(), UserId: userID, DaysLeft: 1})
		if status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s sends a reminder: %v", name, err)
		}
		if _, err = mailv1.NewReminderServiceClient(dial(h.Mail.GRPCAddr(), "mail")).ClaimReminders(as, &mailv1.ClaimRemindersRequest{}); status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s claims reminders: %v", name, err)
		}
	}
	if m := waitMailbox(t, admin, box.GetId(), bffmailv1.MailboxStatus_MAILBOX_STATUS_ACTIVE); m.GetId() != box.GetId() {
		t.Fatal("the reminder changed the mailbox")
	}
}
