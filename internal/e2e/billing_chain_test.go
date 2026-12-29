package e2e_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/settlement"
	"github.com/kongken/mono/internal/platform/rpcauth"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// webhook posts a body to the public webhook address the way Stripe does.
func (h *ChainHarness) webhook(body []byte, signature string) int {
	h.T.Helper()
	req, err := http.NewRequest(http.MethodPost, h.BFFURL+"/api/billing/webhooks/stripe", bytes.NewReader(body))
	if err != nil {
		h.T.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if signature != "" {
		req.Header.Set("Stripe-Signature", signature)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.T.Fatal(err)
	}
	defer res.Body.Close()
	if b, _ := io.ReadAll(res.Body); len(b) != 0 {
		h.T.Errorf("the webhook answer says %q", b)
	}
	return res.StatusCode
}

// deliverWebhooks sends every event the fake Stripe has produced so far.
func (h *ChainHarness) deliverWebhooks() {
	h.T.Helper()
	for _, e := range h.Stripe.Events() {
		if code := h.webhook(e.Payload, h.Stripe.Signature(e.Payload)); code != http.StatusOK {
			h.T.Fatalf("webhook %s: %d", e.Type, code)
		}
	}
}

// directBilling dials billing with the BFF's credential interceptor, so a test decides what the
// credential carries.
func (h *ChainHarness) directBilling() billingv1.PaymentServiceClient {
	h.T.Helper()
	if h.transport != "h2c" {
		h.T.Fatal("directBilling needs ChainTransport(\"h2c\")")
	}
	conn, err := grpc.NewClient(h.Billing.GRPCAddr(), grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(h.signer, "billing")))
	if err != nil {
		h.T.Fatal(err)
	}
	h.T.Cleanup(func() { _ = conn.Close() })
	return billingv1.NewPaymentServiceClient(conn)
}

func asCaller(ctx context.Context, id string, roles ...string) context.Context {
	return rpcauth.WithCall(ctx, rpcauth.Call{UserID: id, Roles: roles})
}

// Scenarios 2 and 11 through the public address: a payment is settled by its webhook once, however
// often it comes, and refused webhooks change nothing.
func TestChainBillingWebhook(t *testing.T) {
	h := NewChainHarness(t, ChainBilling{}, ChainTransport("h2c"))
	ctx := t.Context()
	client := h.directBilling()
	user, ref := uuid.NewString(), uuid.NewString()
	created, err := client.CreatePayment(asCaller(ctx, user), &billingv1.CreatePaymentRequest{Product: "mail", Reference: ref, AmountMinor: 4321, Currency: "USD",
		Description: "测试套餐", SuccessUrl: "https://ozmail.example.com/a", CancelUrl: "https://ozmail.example.com/b", PayBy: timestamppb.New(time.Now().Add(time.Hour))})
	if err != nil || created.GetCheckoutUrl() == "" {
		t.Fatalf("%v %v", created, err)
	}
	id := created.GetPayment().GetId()
	page, _ := h.Stripe.ByReference(id)
	h.Stripe.Pay(page.ID)
	event := h.Stripe.Events()[0]
	good := h.Stripe.Signature(event.Payload)
	for what, code := range map[string]int{
		"an unsigned body":  h.webhook(event.Payload, ""),
		"a wrong signature": h.webhook(event.Payload, "t=1,v1=00"),
		"a changed body":    h.webhook(append(bytes.Clone(event.Payload), ' '), good),
	} {
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d", what, code)
		}
	}
	if code := h.webhook(bytes.Repeat([]byte("x"), 256<<10+1), good); code != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over the limit: %d", code)
	}
	if n := h.BillingDB.ProviderEvent.Query().CountX(ctx); n != 0 {
		t.Fatalf("%d refused webhooks were stored", n)
	}
	for range 3 {
		h.deliverWebhooks()
	}
	eventually(t, "the payment is paid", func() bool { return h.BillingDB.Payment.GetX(ctx, id).Status == payment.StatusPaid })
	if n := h.BillingDB.Settlement.Query().Where(settlement.PaymentID(id)).CountX(ctx); n != 1 {
		t.Fatalf("%d results", n)
	}
	res, err := http.Get(h.BFFURL + "/api/billing/webhooks/stripe")
	if err != nil || res.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %v %v", res, err)
	}
	_ = res.Body.Close()
	res, err = http.Get(h.BFFURL + "/readyz/billing")
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("/readyz/billing: %v %v", res, err)
	}
	_ = res.Body.Close()
}

// The background methods are for the BFF's own identity: neither a user, nor a user who somehow held
// the role, nor the subject without the role gets in; and a user reaches only their own payments.
func TestChainBillingBackgroundIdentity(t *testing.T) {
	h := NewChainHarness(t, ChainBilling{}, ChainTransport("h2c"))
	client := h.directBilling()
	claim := func(ctx context.Context) error {
		_, err := client.ClaimSettlements(ctx, &billingv1.ClaimSettlementsRequest{Products: []string{"mail"}})
		return err
	}
	for name, ctx := range map[string]context.Context{
		"a user":                       asCaller(t.Context(), uuid.NewString()),
		"an administrator":             asCaller(t.Context(), uuid.NewString(), "ozid-admin", "mail-admin", "billing-admin"),
		"a user with the role":         asCaller(t.Context(), uuid.NewString(), rpcauth.WorkerRole),
		"the subject without the role": asCaller(t.Context(), rpcauth.WorkerSubject),
	} {
		if err := claim(ctx); status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := client.AckSettlement(ctx, &billingv1.AckSettlementRequest{SettlementId: uuid.NewString()}); status.Code(err) != codes.PermissionDenied {
			t.Errorf("%s acknowledges: %v", name, err)
		}
	}
	if err := claim(t.Context()); status.Code(err) != codes.Unauthenticated && status.Code(err) != codes.PermissionDenied {
		t.Errorf("an anonymous call: %v", err)
	}
	if err := claim(rpcauth.WithWorker(asCaller(t.Context(), uuid.NewString()))); err != nil {
		t.Errorf("the background identity: %v", err)
	}
	// usersrv must never know the role, or an operator could hand it out.
	ids := h.FreshBrowser()
	if _, err := ids.Register(t.Context(), "worker-role", "", "W"); err != nil {
		t.Fatal(err)
	}
	me, err := ids.Me(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.Accounts.GrantRole(t.Context(), operator, uuid.MustParse(me.GetId()), rpcauth.WorkerRole); err == nil {
		t.Fatalf("usersrv granted the background role: %v", err)
	}
}
