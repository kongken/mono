package stripe

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kongken/mono/internal/billing/provider"
)

const testSecret = "whsec_" + "unit-test"

func sign(payload, secret string, at time.Time) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.%s", at.Unix(), payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// Scenario 11: a wrong signature and an old one are refused; rolling two secrets works.
func TestWebhookSignature(t *testing.T) {
	now := time.Unix(1_900_000_000, 0)
	const payload = `{"id":"evt_fake1","type":"checkout.session.completed","livemode":false,"data":{"object":{"id":"cs_test_fake1","client_reference_id":"ref","payment_intent":null}}}`
	good := sign(payload, testSecret, now)
	c, err := New("k", []string{"whsec_" + "retired", testSecret})
	if err != nil {
		t.Fatal(err)
	}
	stamp := func(at time.Time) string { return fmt.Sprintf("t=%d", at.Unix()) }
	for _, x := range []struct {
		name, payload, header string
		ok                    bool
	}{
		{"valid", payload, stamp(now) + ",v1=" + good, true},
		{"valid beside the signature of another secret", payload, stamp(now) + ",v1=" + strings.Repeat("ab", 32) + ",v1=" + good, true},
		{"with spaces and unknown entries", payload, stamp(now) + ", v0=" + good + ", v1=" + good + ", foo=bar", true},
		{"at the edge of the tolerance", payload, stamp(now.Add(-5*time.Minute)) + ",v1=" + sign(payload, testSecret, now.Add(-5*time.Minute)), true},
		{"too old", payload, stamp(now.Add(-5*time.Minute-time.Second)) + ",v1=" + sign(payload, testSecret, now.Add(-5*time.Minute-time.Second)), false},
		{"from the future", payload, stamp(now.Add(6*time.Minute)) + ",v1=" + sign(payload, testSecret, now.Add(6*time.Minute)), false},
		{"changed body", payload + " ", stamp(now) + ",v1=" + good, false},
		{"changed time", payload, stamp(now.Add(time.Second)) + ",v1=" + good, false},
		{"two times", payload, stamp(now) + "," + stamp(now) + ",v1=" + good, false},
		{"another secret", payload, stamp(now) + ",v1=" + sign(payload, "whsec_"+"wrong", now), false},
		{"only the v0 scheme", payload, stamp(now) + ",v0=" + good, false},
		{"no time", payload, "v1=" + good, false},
		{"no signature", payload, stamp(now), false},
		{"empty", payload, "", false},
		{"not hexadecimal", payload, stamp(now) + ",v1=zz", false},
	} {
		ev, err := c.Event([]byte(x.payload), x.header, now)
		if x.ok && (err != nil || ev.SessionID != "cs_test_fake1" || ev.PaymentID != "ref") {
			t.Errorf("%s: %+v %v", x.name, ev, err)
		}
		if !x.ok && !errors.Is(err, provider.ErrSignature) {
			t.Errorf("%s: accepted (%v)", x.name, err)
		}
	}
	for _, body := range []string{"", "[]", "{}", `{"id":"../evt"}`} {
		if _, err := c.Event([]byte(body), stamp(now)+",v1="+sign(body, testSecret, now), now); !errors.Is(err, provider.ErrPayload) {
			t.Errorf("signed body %q: %v", body, err)
		}
	}
}

// Nothing but what is listed here may be taken from an event.
func TestEventTargets(t *testing.T) {
	now := time.Unix(1_900_000_000, 0)
	c, _ := New("k", []string{testSecret})
	for name, want := range map[string]provider.Event{
		"checkout.session.expired":              {SessionID: "x_1"},
		"checkout.session.async_payment_failed": {SessionID: "x_1"},
		"charge.refunded":                       {ProviderPaymentID: "pi_fake1"},
		"refund.failed":                         {ProviderPaymentID: "pi_fake1"},
		"charge.dispute.created":                {ProviderPaymentID: "pi_fake1"},
		"customer.created":                      {},
		"payment_intent.succeeded":              {},
	} {
		body := `{"id":"evt_fake1","type":"` + name + `","livemode":true,"data":{"object":{"id":"x_1","payment_intent":{"id":"pi_fake1"}}}}`
		got, err := c.Event([]byte(body), fmt.Sprintf("t=%d,v1=%s", now.Unix(), sign(body, testSecret, now)), now)
		want.ID, want.Type, want.Livemode = "evt_fake1", name, true
		if err != nil || got != want {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}
