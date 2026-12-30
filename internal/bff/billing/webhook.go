// Package billing is the BFF's side of the billing service: it passes Stripe's webhooks on, removes
// a closed account from the payments, and tells the products what became of a payment.
package billing

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/kongken/mono/internal/platform/rpcauth"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Service is the upstream name in the gateway route table and BFF configuration.
const Service = "billing"

const (
	// WebhookPath is the fixed address Stripe is configured to call.
	WebhookPath = "/api/billing/webhooks/stripe"
	// maxWebhook bounds the body of a webhook.
	maxWebhook = 256 << 10
	// maxSignature bounds the signature header.
	maxSignature = 4 << 10
)

// Webhook takes Stripe's webhooks. It hands the raw body and the signature header to billing, which
// checks them, and nothing else of the request: no Cookie, no user and no other header is read, so
// it needs no CSRF token. Nothing about a webhook is logged but why it was refused.
type Webhook struct {
	client billingv1.PaymentServiceClient
}

func NewWebhook(conn grpc.ClientConnInterface) *Webhook {
	return &Webhook{client: billingv1.NewPaymentServiceClient(conn)}
}

func (h *Webhook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	signatures := r.Header.Values("Stripe-Signature")
	if len(signatures) != 1 || len(signatures[0]) > maxSignature {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhook))
	if err != nil {
		code := http.StatusBadRequest
		if tooLarge := new(http.MaxBytesError); errors.As(err, &tooLarge) {
			code = http.StatusRequestEntityTooLarge
		}
		w.WriteHeader(code)
		return
	}
	ctx := rpcauth.WithCall(r.Context(), rpcauth.Call{RequestID: rpcauth.NewRequestID()})
	_, err = h.client.IngestStripeEvent(ctx, &billingv1.IngestStripeEventRequest{Payload: payload, Signature: signatures[0]})
	switch {
	case err == nil:
		w.WriteHeader(http.StatusOK)
	case status.Code(err) == codes.InvalidArgument:
		slog.Warn("stripe webhook refused", "reason", ReasonOf(err))
		w.WriteHeader(http.StatusBadRequest)
	default:
		// Not stored: Stripe sends it again.
		slog.Error("stripe webhook not stored", "code", status.Code(err).String())
		w.WriteHeader(http.StatusServiceUnavailable)
	}
}

// ReasonOf returns the machine-readable reason of a refusal by billing, or "".
func ReasonOf(err error) string {
	for _, d := range status.Convert(err).Details() {
		if e, ok := d.(*billingv1.ErrorDetail); ok {
			return e.GetReason()
		}
	}
	return ""
}
