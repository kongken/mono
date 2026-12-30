package integration

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kongken/mono/internal/billing/core"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/fakestripe"
)

// Scenario 18: after a payment, a refund, refused webhooks and failures of every kind, neither the
// database nor the log holds a key, a signature, a webhook's content, a checkout page's address or
// anything about the payer.
func TestNothingSecretIsStoredOrLogged(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.MultiWriter(&logs, os.Stderr), &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(previous)
	func() {
		// newWorld runs tests in parallel; the log is shared, so this one builds its own.
		w := sequentialWorld(t)
		p := w.paid()
		sess := w.fake.Sessions()[0]
		w.fake.FailWith(func(fakestripe.Request) int { return http.StatusInternalServerError })
		w.must(w.refund(p))
		w.tick()
		w.fake.FailWith(func(fakestripe.Request) int { return http.StatusUnauthorized })
		w.clock.advance(time.Hour)
		w.tick()
		w.fake.FailWith(nil)
		w.fake.RefuseRefunds("charge_disputed")
		w.clock.advance(time.Hour)
		w.tick()
		w.fake.RefuseRefunds("")
		w.fake.Dispute(p.ProviderPaymentID, "needs_response")
		events := w.fake.Events()
		w.deliver(events...)
		_ = w.core.Ingest(w.ctx(), events[0].Payload, "t=1,v1=00")
		signature := w.fake.Signature(events[0].Payload)
		w.must(w.refund(p))
		w.tick()
		w.status(p.ID, payment.StatusRefunded)
		if len(core.Attention(w.get(p.ID), w.clock.now())) == 0 {
			t.Fatal("the scenario did not reach the failures it is about")
		}

		var dump strings.Builder
		for _, table := range []string{"payments", "refunds", "settlements", "provider_events", "audit_logs"} {
			rows, err := w.sql.QueryContext(w.ctx(), `SELECT x::text FROM `+table+` x`)
			w.must(err)
			for rows.Next() {
				var line string
				w.must(rows.Scan(&line))
				dump.WriteString(line + "\n")
			}
			w.must(rows.Close())
		}
		if !strings.Contains(dump.String(), p.ProviderPaymentID) || logs.Len() == 0 {
			t.Fatal("the dump or the log is empty")
		}
		cred := w.fake.Credentials()
		for what, needle := range map[string]string{
			"the API key": cred.SecretKey, "the webhook secret": cred.WebhookSecrets[0], "a signature": strings.Split(strings.Split(signature, "v1=")[1], ",")[0],
			"the payer's address": fakestripe.PayerEmail, "the payer's name": fakestripe.PayerName, "the card": fakestripe.CardLast4,
			"the checkout address": "checkout.stripe.com", "a webhook's content": "client_reference_id", "the return address": sess.SuccessURL,
		} {
			for place, text := range map[string]string{"database": dump.String(), "log": logs.String()} {
				if strings.Contains(text, needle) {
					t.Errorf("%s is in the %s", what, place)
				}
			}
		}
	}()
}
