// Package fakestripe is a local stand-in for the parts of the Stripe API billing uses, for tests
// only. It follows the documented behaviour of the pinned API version: it refuses unknown
// parameters, keeps idempotency keys with their parameters, expires checkout pages by the clock,
// refuses to end a page that is not open, and signs its webhooks. Its answers and webhooks carry a
// payer's name and address, as the real ones do, so a test can look for them where they must not be.
// Nothing here talks to Stripe, and every key, ID and amount is made up.
package fakestripe

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kongken/mono/internal/billing/config"
	"github.com/kongken/mono/internal/billing/stripe"
)

// What the fake says about the payer. None of it may reach billing's database or logs.
const (
	PayerEmail = "pat.payer@example.test"
	PayerName  = "Pat Payer"
	CardLast4  = "0341"
)

// Session is one checkout page.
type Session struct {
	ID            string
	Reference     string
	Status        string // open, complete, expired
	PaymentStatus string // unpaid, paid
	Amount        int64
	Currency      string
	Livemode      bool
	Name          string
	SuccessURL    string
	CancelURL     string
	ExpiresAt     time.Time
	Intent        string
	IntentStatus  string
	Metadata      map[string]string
}

// URL is the address of the page.
func (s Session) URL() string { return "https://checkout.stripe.com/c/pay/" + s.ID + "#fake" }

// Refund is one refund.
type Refund struct {
	ID       string
	Intent   string
	Amount   int64
	Status   string
	Metadata map[string]string
	Created  time.Time
}

type dispute struct {
	id, intent, status string
	created            time.Time
}

// Request is one API call as it arrived.
type Request struct {
	Method string
	Path   string
	Form   url.Values
	Key    string // the idempotency key
}

// Event is a webhook the fake would send.
type Event struct {
	ID      string
	Type    string
	Payload []byte
}

type saved struct {
	params string
	status int
	body   []byte
}

// Server is the fake. Its exported methods are safe for concurrent use.
type Server struct {
	http *httptest.Server
	live bool

	mu       sync.Mutex
	now      func() time.Time
	next     int
	sessions map[string]*Session
	refunds  []*Refund
	disputes []*dispute
	keys     map[string]saved
	requests []Request
	events   []Event
	fail     func(Request) int
	drop     func(Request) bool
	before   func(Request)
	// refundStatus is what a new refund starts as.
	refundStatus string
	refuseRefund string
}

// New starts the fake in test mode; it stops with the test.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{now: time.Now, sessions: map[string]*Session{}, keys: map[string]saved{}, refundStatus: "succeeded"}
	s.http = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.http.Close)
	return s
}

// The credentials are put together here so that nothing in the repository looks like a key.
func (s *Server) mode() string {
	if s.live {
		return config.ModeLive
	}
	return config.ModeTest
}

func (s *Server) key() string { return "sk_" + s.mode() + "_" + "fake" }

// WebhookSecret signs the webhooks.
func (s *Server) WebhookSecret() string { return "whsec_" + "fake-signing-secret" }

// Credentials are what billing is configured with to use the fake.
func (s *Server) Credentials() config.Credentials {
	return config.Credentials{Live: s.live, SecretKey: s.key(), WebhookSecrets: []string{s.WebhookSecret()}}
}

// Options point the adapter at the fake.
func (s *Server) Options() []stripe.Option { return []stripe.Option{stripe.WithBaseURL(s.http.URL)} }

// Client builds the real adapter against the fake.
func (s *Server) Client(t testing.TB) *stripe.Client {
	t.Helper()
	c, err := stripe.New(s.key(), []string{s.WebhookSecret()}, s.Options()...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// SetClock replaces the clock.
func (s *Server) SetClock(now func() time.Time) { s.mu.Lock(); s.now = now; s.mu.Unlock() }

// FailWith answers matching calls with a status instead of handling them (0 handles them); nil clears it.
func (s *Server) FailWith(f func(Request) int) { s.mu.Lock(); s.fail = f; s.mu.Unlock() }

// DropResponse handles matching calls and then breaks the connection, so the caller cannot know that
// they took effect; nil clears it.
func (s *Server) DropResponse(f func(Request) bool) { s.mu.Lock(); s.drop = f; s.mu.Unlock() }

// Before runs f ahead of every call, outside the fake's lock, to let something else happen first.
func (s *Server) Before(f func(Request)) { s.mu.Lock(); s.before = f; s.mu.Unlock() }

// StartRefundsAs sets the status new refunds have.
func (s *Server) StartRefundsAs(status string) { s.mu.Lock(); s.refundStatus = status; s.mu.Unlock() }

// RefuseRefunds refuses new refunds with an error code; "" accepts them again.
func (s *Server) RefuseRefunds(code string) { s.mu.Lock(); s.refuseRefund = code; s.mu.Unlock() }

// Requests returns the API calls so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// Count counts the calls of a method whose path starts with prefix.
func (s *Server) Count(method, prefix string) int {
	n := 0
	for _, r := range s.Requests() {
		if r.Method == method && strings.HasPrefix(r.Path, prefix) {
			n++
		}
	}
	return n
}

// Sessions returns copies of every page, oldest first.
func (s *Server) Sessions() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Session{}
	for _, v := range s.sessions {
		s.age(v)
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b Session) int { return len(a.ID)*1000 - len(b.ID)*1000 + strings.Compare(a.ID, b.ID) })
	return out
}

// ByReference returns the page opened for a billing payment.
func (s *Server) ByReference(id string) (Session, bool) {
	for _, v := range s.Sessions() {
		if v.Reference == id {
			return v, true
		}
	}
	return Session{}, false
}

// Refunds returns copies of every refund, oldest first.
func (s *Server) Refunds() []Refund {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Refund{}
	for _, r := range s.refunds {
		out = append(out, *r)
	}
	return out
}

// Charged is the money taken and not sent back, over all pages.
func (s *Server) Charged() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var total int64
	for _, v := range s.sessions {
		if v.PaymentStatus == "paid" {
			total += v.Amount
		}
	}
	for _, r := range s.refunds {
		if r.Status != "failed" && r.Status != "canceled" {
			total -= r.Amount
		}
	}
	return total
}

// Edit changes a page behind billing's back.
func (s *Server) Edit(id string, f func(*Session)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s.sessions[id])
}

// Pay pays a page like a payer would. It reports false when the page can no longer be paid.
func (s *Server) Pay(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.sessions[id]
	if v == nil {
		return false
	}
	if s.age(v); v.Status != "open" {
		return false
	}
	v.Status, v.PaymentStatus, v.Intent, v.IntentStatus = "complete", "paid", s.id("pi"), "succeeded"
	s.sessionEvent("checkout.session.completed", v)
	return true
}

// Submit completes a page whose money arrives later; Resolve decides that.
func (s *Server) Submit(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.sessions[id]
	v.Status, v.Intent, v.IntentStatus = "complete", s.id("pi"), "processing"
	s.sessionEvent("checkout.session.completed", v)
}

func (s *Server) Resolve(id string, paid bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.sessions[id]
	if paid {
		v.PaymentStatus, v.IntentStatus = "paid", "succeeded"
		s.sessionEvent("checkout.session.async_payment_succeeded", v)
		return
	}
	v.IntentStatus = "requires_payment_method"
	s.sessionEvent("checkout.session.async_payment_failed", v)
}

// RefundOutside refunds a payment in the dashboard.
func (s *Server) RefundOutside(intent string, amount int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := &Refund{ID: s.id("re"), Intent: intent, Amount: amount, Status: "succeeded", Created: s.now()}
	s.refunds = append(s.refunds, r)
	s.refundEvent("refund.created", r)
	return r.ID
}

// SetRefund moves a refund to another status.
func (s *Server) SetRefund(id, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.refunds {
		if r.ID == id {
			r.Status = status
			name := "refund.updated"
			if status == "failed" {
				name = "refund.failed"
			}
			s.refundEvent(name, r)
		}
	}
}

// Dispute opens a dispute, or moves the one that is there.
func (s *Server) Dispute(intent, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := "charge.dispute.created"
	var d *dispute
	for _, v := range s.disputes {
		if v.intent == intent {
			d, name = v, "charge.dispute.updated"
		}
	}
	if d == nil {
		d = &dispute{id: s.id("dp"), intent: intent, created: s.now()}
		s.disputes = append(s.disputes, d)
	}
	d.status = status
	if status == "won" || status == "lost" {
		name = "charge.dispute.closed"
	}
	s.event(name, map[string]any{"id": d.id, "object": "dispute", "payment_intent": intent, "status": status})
}

// Events returns the webhooks so far, in the order they happened.
func (s *Server) Events() []Event { s.mu.Lock(); defer s.mu.Unlock(); return slices.Clone(s.events) }

// Sign makes the Stripe-Signature header of a payload.
func Sign(payload []byte, secret string, at time.Time) string {
	stamp := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stamp + "."))
	mac.Write(payload)
	return "t=" + stamp + ",v1=" + hex.EncodeToString(mac.Sum(nil)) + ",v0=" + strings.Repeat("0", 64)
}

// Signature signs an event with the current time.
func (s *Server) Signature(payload []byte) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Sign(payload, s.WebhookSecret(), s.now())
}

// ---- the API ----

func (s *Server) id(prefix string) string {
	s.next++
	return fmt.Sprintf("%s_fake%d", prefix, s.next)
}

// age expires a page whose time is over.
func (s *Server) age(v *Session) {
	if v.Status == "open" && !v.ExpiresAt.After(s.now()) {
		v.Status = "expired"
		s.sessionEvent("checkout.session.expired", v)
	}
}

func (s *Server) event(name string, object map[string]any) {
	e := Event{ID: s.id("evt"), Type: name}
	e.Payload, _ = json.Marshal(map[string]any{"id": e.ID, "object": "event", "api_version": stripe.APIVersion, "type": name, "livemode": s.live,
		"created": s.now().Unix(), "data": map[string]any{"object": object}})
	s.events = append(s.events, e)
}

func (s *Server) sessionEvent(name string, v *Session) { s.event(name, s.sessionJSON(v, false)) }

func (s *Server) refundEvent(name string, r *Refund) { s.event(name, refundJSON(r)) }

func (s *Server) sessionJSON(v *Session, expand bool) map[string]any {
	out := map[string]any{"id": v.ID, "object": "checkout.session", "client_reference_id": v.Reference, "status": v.Status, "payment_status": v.PaymentStatus,
		"amount_total": v.Amount, "currency": v.Currency, "livemode": v.Livemode, "expires_at": v.ExpiresAt.Unix(), "metadata": v.Metadata,
		"payment_intent": nil, "url": nil, "success_url": v.SuccessURL, "cancel_url": v.CancelURL}
	if v.Status == "open" {
		out["url"] = v.URL()
	}
	if v.Intent != "" {
		out["payment_intent"] = v.Intent
		if expand {
			out["payment_intent"] = map[string]any{"id": v.Intent, "object": "payment_intent", "status": v.IntentStatus, "receipt_email": PayerEmail}
		}
		out["customer_details"] = map[string]any{"email": PayerEmail, "name": PayerName}
		out["payment_method_details"] = map[string]any{"card": map[string]any{"last4": CardLast4}}
	}
	return out
}

func refundJSON(r *Refund) map[string]any {
	return map[string]any{"id": r.ID, "object": "refund", "amount": r.Amount, "currency": "usd", "payment_intent": r.Intent, "status": r.Status,
		"metadata": r.Metadata, "created": r.Created.Unix(), "destination_details": map[string]any{"card": map[string]any{"reference": CardLast4}}}
}

type answer struct {
	status int
	body   any
}

func refuse(status int, kind, code string) answer {
	// Stripe's messages do repeat values of the request; the adapter must not pass them on.
	return answer{status, map[string]any{"error": map[string]any{"type": kind, "code": code, "message": "message naming " + PayerEmail}}}
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	req := Request{Method: r.Method, Path: r.URL.Path, Form: r.Form, Key: r.Header.Get("Idempotency-Key")}
	s.mu.Lock()
	s.requests = append(s.requests, req)
	fail, drop, before := s.fail, s.drop, s.before
	s.mu.Unlock()
	if before != nil {
		before(req)
	}
	write := func(a answer) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(a.status)
		_ = json.NewEncoder(w).Encode(a.body)
	}
	if fail != nil {
		if code := fail(req); code != 0 {
			write(refuse(code, "api_error", ""))
			return
		}
	}
	if r.Header.Get("Authorization") != "Bearer "+s.key() {
		write(refuse(http.StatusUnauthorized, "invalid_request_error", ""))
		return
	}
	if r.Header.Get("Stripe-Version") != stripe.APIVersion {
		write(refuse(http.StatusBadRequest, "invalid_request_error", "api_version_unpinned"))
		return
	}
	a := s.handle(req)
	if drop != nil && drop(req) {
		panic(http.ErrAbortHandler)
	}
	write(a)
}

func (s *Server) handle(r Request) answer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == http.MethodPost && r.Key != "" {
		params := r.Path + "?" + r.Form.Encode()
		if prev, ok := s.keys[r.Key]; ok {
			if prev.params != params {
				return refuse(http.StatusBadRequest, "idempotency_error", "")
			}
			return answer{prev.status, json.RawMessage(prev.body)}
		}
		a := s.route(r)
		if a.status != http.StatusBadRequest { // a refused validation is not saved
			body, _ := json.Marshal(a.body)
			s.keys[r.Key] = saved{params, a.status, body}
		}
		return a
	}
	return s.route(r)
}

func (s *Server) route(r Request) answer {
	const sessions = "/v1/checkout/sessions"
	switch {
	case r.Method == http.MethodPost && r.Path == sessions:
		return s.create(r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.Path, sessions+"/"):
		v := s.sessions[strings.TrimPrefix(r.Path, sessions+"/")]
		if v == nil {
			return refuse(http.StatusNotFound, "invalid_request_error", "resource_missing")
		}
		s.age(v)
		return answer{http.StatusOK, s.sessionJSON(v, slices.Contains(r.Form["expand[]"], "payment_intent"))}
	case r.Method == http.MethodPost && strings.HasPrefix(r.Path, sessions+"/") && strings.HasSuffix(r.Path, "/expire"):
		v := s.sessions[strings.TrimSuffix(strings.TrimPrefix(r.Path, sessions+"/"), "/expire")]
		if v == nil {
			return refuse(http.StatusNotFound, "invalid_request_error", "resource_missing")
		}
		if s.age(v); v.Status != "open" {
			return refuse(http.StatusBadRequest, "invalid_request_error", "")
		}
		v.Status = "expired"
		s.sessionEvent("checkout.session.expired", v)
		return answer{http.StatusOK, s.sessionJSON(v, false)}
	case r.Method == http.MethodPost && r.Path == "/v1/refunds":
		return s.refund(r)
	case r.Method == http.MethodGet && r.Path == "/v1/refunds":
		list := []any{}
		for _, v := range slices.Backward(s.refunds) {
			if v.Intent == r.Form.Get("payment_intent") {
				list = append(list, refundJSON(v))
			}
		}
		return answer{http.StatusOK, map[string]any{"object": "list", "data": list, "has_more": false}}
	case r.Method == http.MethodGet && r.Path == "/v1/disputes":
		list := []any{}
		for _, v := range s.disputes {
			if v.intent == r.Form.Get("payment_intent") {
				list = append(list, map[string]any{"id": v.id, "object": "dispute", "status": v.status, "created": v.created.Unix()})
			}
		}
		return answer{http.StatusOK, map[string]any{"object": "list", "data": list, "has_more": false}}
	}
	return refuse(http.StatusNotFound, "invalid_request_error", "")
}

// sessionParams is every parameter billing may send. payment_method_types is not among them: the
// pinned version answers 400 to it.
var sessionParams = []string{"mode", "client_reference_id", "metadata[billing_payment_id]", "payment_intent_data[metadata][billing_payment_id]",
	"line_items[0][quantity]", "line_items[0][price_data][currency]", "line_items[0][price_data][unit_amount]", "line_items[0][price_data][product_data][name]",
	"allowed_payment_method_types[0]", "adaptive_pricing[enabled]", "expires_at", "success_url", "cancel_url"}

func (s *Server) create(r Request) answer {
	for name := range r.Form {
		if !slices.Contains(sessionParams, name) {
			return refuse(http.StatusBadRequest, "invalid_request_error", "parameter_unknown")
		}
	}
	amount, err := strconv.ParseInt(r.Form.Get("line_items[0][price_data][unit_amount]"), 10, 64)
	if err != nil || r.Form.Get("mode") != "payment" || r.Form.Get("line_items[0][price_data][product_data][name]") == "" ||
		r.Form.Get("success_url") == "" || r.Key == "" {
		return refuse(http.StatusBadRequest, "invalid_request_error", "parameter_missing")
	}
	if amount < 50 {
		return refuse(http.StatusBadRequest, "invalid_request_error", "amount_too_small")
	}
	seconds, _ := strconv.ParseInt(r.Form.Get("expires_at"), 10, 64)
	expires := time.Unix(seconds, 0)
	if left := expires.Sub(s.now()); left < 30*time.Minute || left > 24*time.Hour {
		return refuse(http.StatusBadRequest, "invalid_request_error", "")
	}
	v := &Session{ID: s.id("cs_" + s.mode()), Reference: r.Form.Get("client_reference_id"), Status: "open", PaymentStatus: "unpaid", Amount: amount,
		Currency: r.Form.Get("line_items[0][price_data][currency]"), Livemode: s.live, Name: r.Form.Get("line_items[0][price_data][product_data][name]"),
		SuccessURL: r.Form.Get("success_url"), CancelURL: r.Form.Get("cancel_url"), ExpiresAt: expires,
		Metadata: map[string]string{"billing_payment_id": r.Form.Get("metadata[billing_payment_id]")}}
	s.sessions[v.ID] = v
	return answer{http.StatusOK, s.sessionJSON(v, false)}
}

func (s *Server) refund(r Request) answer {
	if s.refuseRefund != "" {
		return refuse(http.StatusBadRequest, "invalid_request_error", s.refuseRefund)
	}
	intent := r.Form.Get("payment_intent")
	var paid int64
	for _, v := range s.sessions {
		if v.Intent == intent && v.PaymentStatus == "paid" {
			paid = v.Amount
		}
	}
	for _, v := range s.refunds {
		if v.Intent == intent && v.Status != "failed" && v.Status != "canceled" {
			paid -= v.Amount
		}
	}
	amount, _ := strconv.ParseInt(r.Form.Get("amount"), 10, 64)
	switch {
	case intent == "" || amount <= 0 || r.Key == "":
		return refuse(http.StatusBadRequest, "invalid_request_error", "parameter_missing")
	case paid == 0:
		return refuse(http.StatusBadRequest, "invalid_request_error", "charge_already_refunded")
	case amount > paid:
		return refuse(http.StatusBadRequest, "invalid_request_error", "amount_too_large")
	}
	v := &Refund{ID: s.id("re"), Intent: intent, Amount: amount, Status: s.refundStatus, Created: s.now(),
		Metadata: map[string]string{"billing_refund_id": r.Form.Get("metadata[billing_refund_id]")}}
	s.refunds = append(s.refunds, v)
	s.refundEvent("refund.created", v)
	return answer{http.StatusOK, refundJSON(v)}
}
