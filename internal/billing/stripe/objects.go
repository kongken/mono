package stripe

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/kongken/mono/internal/billing/provider"
)

// metadataPayment and metadataRefund carry billing's own IDs on the Stripe objects.
const (
	metadataPayment = "billing_payment_id"
	metadataRefund  = "billing_refund_id"
)

type session struct {
	ID                string `json:"id"`
	ClientReferenceID string `json:"client_reference_id"`
	Status            string `json:"status"`
	PaymentStatus     string `json:"payment_status"`
	AmountTotal       int64  `json:"amount_total"`
	Currency          string `json:"currency"`
	Livemode          bool   `json:"livemode"`
	PaymentIntent     ref    `json:"payment_intent"`
	URL               string `json:"url"`
}

func (s session) out() provider.Session {
	out := provider.Session{ID: s.ID, PaymentID: s.ClientReferenceID, AmountMinor: s.AmountTotal, Currency: strings.ToUpper(s.Currency),
		Livemode: s.Livemode, ProviderPaymentID: s.PaymentIntent.ID, State: provider.SessionProcessing}
	switch s.Status {
	case "open":
		out.State = provider.SessionOpen
		// Only a page on Stripe's own host is ever handed out.
		if u, err := url.Parse(s.URL); err == nil && u.Scheme == "https" && u.Host == checkoutHost {
			out.URL = s.URL
		}
	case "expired":
		out.State = provider.SessionExpired
	case "complete":
		switch {
		// "paid" is the only value that means the money is there; "no_payment_required" cannot
		// happen for a price above zero and is not taken for it.
		case s.PaymentStatus == "paid":
			out.State = provider.SessionPaid
		case s.PaymentIntent.Status == "requires_payment_method", s.PaymentIntent.Status == "canceled":
			out.State = provider.SessionFailed
		}
	}
	return out
}

// CreateSession opens a checkout page for a one-off payment. The idempotency key is the payment
// ID, so a repeated request returns the page the first one made.
func (c *Client) CreateSession(ctx context.Context, in provider.NewSession) (provider.Session, error) {
	p := url.Values{}
	p.Set("mode", "payment")
	p.Set("client_reference_id", in.PaymentID)
	p.Set("metadata["+metadataPayment+"]", in.PaymentID)
	p.Set("payment_intent_data[metadata]["+metadataPayment+"]", in.PaymentID)
	p.Set("line_items[0][quantity]", "1")
	p.Set("line_items[0][price_data][currency]", strings.ToLower(in.Currency))
	p.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(in.AmountMinor, 10))
	p.Set("line_items[0][price_data][product_data][name]", in.Description)
	// Cards settle at once; every other method could leave a purchase waiting for days.
	p.Set("allowed_payment_method_types[0]", "card")
	// The payer sees and pays exactly the amount on the purchase.
	p.Set("adaptive_pricing[enabled]", "false")
	p.Set("expires_at", strconv.FormatInt(in.ExpiresAt.Unix(), 10))
	p.Set("success_url", in.SuccessURL)
	p.Set("cancel_url", in.CancelURL)
	var s session
	if err := c.call(ctx, "create session", http.MethodPost, "/v1/checkout/sessions", p, "session-"+in.PaymentID, &s); err != nil {
		return provider.Session{}, err
	}
	return s.out(), nil
}

// GetSession returns the current state of a checkout page.
func (c *Client) GetSession(ctx context.Context, id string) (provider.Session, error) {
	if !idPattern.MatchString(id) {
		return provider.Session{}, &Error{Op: "get session", Code: "bad_id", kind: provider.ErrInvalid}
	}
	var s session
	if err := c.call(ctx, "get session", http.MethodGet, "/v1/checkout/sessions/"+id, url.Values{"expand[]": {"payment_intent"}}, "", &s); err != nil {
		return provider.Session{}, err
	}
	return s.out(), nil
}

// ExpireSession ends an open checkout page. Stripe refuses it for a page that is not open any
// more (provider.ErrInvalid); the caller then looks at what became of it.
func (c *Client) ExpireSession(ctx context.Context, id string) (provider.Session, error) {
	if !idPattern.MatchString(id) {
		return provider.Session{}, &Error{Op: "expire session", Code: "bad_id", kind: provider.ErrInvalid}
	}
	var s session
	if err := c.call(ctx, "expire session", http.MethodPost, "/v1/checkout/sessions/"+id+"/expire", nil, "", &s); err != nil {
		return provider.Session{}, err
	}
	return s.out(), nil
}

type refund struct {
	ID       string            `json:"id"`
	Amount   int64             `json:"amount"`
	Status   string            `json:"status"`
	Metadata map[string]string `json:"metadata"`
	Created  int64             `json:"created"`
}

func (r refund) out() provider.Refund {
	out := provider.Refund{ID: r.ID, RefundID: r.Metadata[metadataRefund], AmountMinor: r.Amount, State: provider.RefundPending, CreatedAt: time.Unix(r.Created, 0).UTC()}
	switch r.Status {
	case "succeeded":
		out.State = provider.RefundSucceeded
	case "failed", "canceled":
		out.State = provider.RefundFailed
	}
	return out
}

// CreateRefund returns the whole amount of a payment. The idempotency key is the refund ID.
func (c *Client) CreateRefund(ctx context.Context, in provider.NewRefund) (provider.Refund, error) {
	p := url.Values{}
	p.Set("payment_intent", in.ProviderPaymentID)
	p.Set("amount", strconv.FormatInt(in.AmountMinor, 10))
	p.Set("metadata["+metadataRefund+"]", in.RefundID)
	var r refund
	if err := c.call(ctx, "create refund", http.MethodPost, "/v1/refunds", p, "refund-"+in.RefundID, &r); err != nil {
		return provider.Refund{}, err
	}
	return r.out(), nil
}

// listLimit is the most Stripe returns at once; one payment never has that many refunds or disputes.
const listLimit = "100"

// Refunds lists the refunds of a payment, whoever made them.
func (c *Client) Refunds(ctx context.Context, providerPaymentID string) ([]provider.Refund, error) {
	var list struct {
		Data []refund `json:"data"`
	}
	if err := c.call(ctx, "list refunds", http.MethodGet, "/v1/refunds", url.Values{"payment_intent": {providerPaymentID}, "limit": {listLimit}}, "", &list); err != nil {
		return nil, err
	}
	var out []provider.Refund
	for _, r := range list.Data {
		out = append(out, r.out())
	}
	return out, nil
}

// Disputes lists the disputes of a payment.
func (c *Client) Disputes(ctx context.Context, providerPaymentID string) ([]provider.Dispute, error) {
	var list struct {
		Data []struct {
			ID      string `json:"id"`
			Status  string `json:"status"`
			Created int64  `json:"created"`
		} `json:"data"`
	}
	if err := c.call(ctx, "list disputes", http.MethodGet, "/v1/disputes", url.Values{"payment_intent": {providerPaymentID}, "limit": {listLimit}}, "", &list); err != nil {
		return nil, err
	}
	var out []provider.Dispute
	for _, d := range list.Data {
		status := d.Status
		if !codePattern.MatchString(status) || len(status) > 32 {
			status = "unknown"
		}
		out = append(out, provider.Dispute{ID: d.ID, Status: status, CreatedAt: time.Unix(d.Created, 0).UTC()})
	}
	return out, nil
}
