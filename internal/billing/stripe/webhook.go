package stripe

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/kongken/mono/internal/billing/provider"
)

// signatureTolerance is how old, or how far ahead, a signed webhook may be.
const signatureTolerance = 5 * time.Minute

// verify checks a Stripe-Signature header ("t=<unix>,v1=<hex>[,v1=<hex>...]") over the raw body.
// While a secret is being rolled Stripe signs once per secret, so any v1 may match any secret.
// Entries of other schemes, v0 included, are ignored.
func verify(payload []byte, header string, secrets []string, now time.Time) error {
	var stamp string
	var signatures [][]byte
	for part := range strings.SplitSeq(header, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch name {
		case "t":
			if stamp != "" {
				return provider.ErrSignature
			}
			stamp = value
		case "v1":
			if b, err := hex.DecodeString(value); err == nil {
				signatures = append(signatures, b)
			}
		}
	}
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || len(signatures) == 0 {
		return provider.ErrSignature
	}
	match := false
	for _, secret := range secrets {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(stamp))
		mac.Write([]byte("."))
		mac.Write(payload)
		want := mac.Sum(nil)
		for _, got := range signatures {
			match = hmac.Equal(got, want) || match
		}
	}
	if age := now.Sub(time.Unix(seconds, 0)); !match || age > signatureTolerance || age < -signatureTolerance {
		return provider.ErrSignature
	}
	return nil
}

// Event verifies a webhook and returns what it is about. The state in it is not used: events
// arrive more than once and in any order, and their shape follows the API version of the endpoint.
func (c *Client) Event(payload []byte, signature string, now time.Time) (provider.Event, error) {
	if err := verify(payload, signature, c.secrets, now); err != nil {
		return provider.Event{}, err
	}
	var e struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Livemode bool   `json:"livemode"`
		Data     struct {
			Object struct {
				ID                string `json:"id"`
				ClientReferenceID string `json:"client_reference_id"`
				PaymentIntent     ref    `json:"payment_intent"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &e); err != nil || !idPattern.MatchString(e.ID) {
		return provider.Event{}, provider.ErrPayload
	}
	out := provider.Event{ID: e.ID, Type: e.Type, Livemode: e.Livemode}
	switch e.Type {
	case "checkout.session.completed", "checkout.session.expired", "checkout.session.async_payment_succeeded", "checkout.session.async_payment_failed":
		out.SessionID, out.PaymentID = e.Data.Object.ID, e.Data.Object.ClientReferenceID
	case "charge.refunded", "refund.created", "refund.updated", "refund.failed",
		"charge.dispute.created", "charge.dispute.updated", "charge.dispute.closed":
		out.ProviderPaymentID = e.Data.Object.PaymentIntent.ID
	}
	return out, nil
}
