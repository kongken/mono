// Package stripe is the payment adapter of the billing service and the only code that holds the
// Stripe keys. It calls the REST API directly with a pinned API version and verifies webhooks.
//
// Nothing about the payer passes through it: a checkout page is opened with a plan's name, an amount
// and billing's payment ID, and of an answer only the fields in package provider are read. Errors
// name the operation, the HTTP status and Stripe's code, never a message, a key or an address.
package stripe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/kongken/mono/internal/billing/provider"
)

const (
	// productionURL is Stripe's API. Only tests change it; there is no configuration for it, so the
	// key cannot be pointed at another host by a setting.
	productionURL = "https://api.stripe.com"
	// APIVersion pins the shape of requests and answers, whatever the account's default is.
	APIVersion = "2026-12-16.endive"
	// checkoutHost serves the hosted checkout page. Custom checkout domains are not supported.
	checkoutHost = "checkout.stripe.com"

	callTimeout = 20 * time.Second
	maxResponse = 1 << 20

	busyAttempts = 5
	busyWait     = 200 * time.Millisecond
)

// Client implements the provider operations.
type Client struct {
	base    string
	key     string
	secrets []string
	http    *http.Client
}

// Option adjusts a Client in tests.
type Option func(*Client)

// WithBaseURL replaces the API root.
func WithBaseURL(u string) Option { return func(c *Client) { c.base = strings.TrimSuffix(u, "/") } }

// New builds the client from an API key and the signing secrets of the webhook endpoint.
func New(key string, webhookSecrets []string, opts ...Option) (*Client, error) {
	if key == "" || len(webhookSecrets) == 0 {
		return nil, errors.New("stripe: a key and a webhook secret are required")
	}
	c := &Client{base: productionURL, key: key, secrets: webhookSecrets, http: &http.Client{
		Timeout: callTimeout,
		// An API answer is never a redirect; following one would carry the key elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// Error is a failed call.
type Error struct {
	Op     string
	Status int
	Code   string
	kind   error
}

func (e *Error) Error() string {
	return fmt.Sprintf("stripe %s: %v (http %d, %s)", e.Op, e.kind, e.Status, e.Code)
}

func (e *Error) Unwrap() error { return e.kind }

// idPattern is what an object ID may look like; anything else never becomes part of a path.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,255}$`)

// call performs one request. idempotencyKey is required for everything that creates something. When
// the same key is being worked on at this moment (a double click), it waits for that answer.
func (c *Client) call(ctx context.Context, op, method, path string, params url.Values, idempotencyKey string, out any) error {
	for attempt := 1; ; attempt++ {
		err := c.once(ctx, op, method, path, params, idempotencyKey, out)
		var e *Error
		if attempt >= busyAttempts || !errors.As(err, &e) || e.Code != "idempotency_key_in_use" {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Duration(attempt) * busyWait):
		}
	}
}

func (c *Client) once(ctx context.Context, op, method, path string, params url.Values, idempotencyKey string, out any) error {
	target, body := c.base+path, io.Reader(nil)
	if len(params) > 0 {
		if method == http.MethodGet {
			target += "?" + params.Encode()
		} else {
			body = strings.NewReader(params.Encode())
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return &Error{Op: op, Code: "bad_request_url", kind: provider.ErrInvalid}
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Stripe-Version", APIVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	res, err := c.http.Do(req)
	if err != nil {
		// net/http's own error repeats the URL; only the kind of failure is kept.
		code := "network"
		var u *url.Error
		switch {
		case ctx.Err() != nil:
			code = "canceled"
		case errors.As(err, &u) && u.Timeout():
			code = "timeout"
		}
		return &Error{Op: op, Code: code, kind: provider.ErrTemporary}
	}
	defer res.Body.Close()
	raw := io.LimitReader(res.Body, maxResponse)
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return apiError(op, res.StatusCode, raw)
	}
	if err = json.NewDecoder(raw).Decode(out); err != nil {
		return &Error{Op: op, Status: res.StatusCode, Code: "unreadable_response", kind: provider.ErrTemporary}
	}
	return nil
}

var codePattern = regexp.MustCompile(`^[a-z_]{1,64}$`)

func apiError(op string, status int, body io.Reader) error {
	var b struct {
		Error struct {
			Type string `json:"type"`
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.NewDecoder(body).Decode(&b)
	code := b.Error.Code
	if code == "" {
		code = b.Error.Type
	}
	if !codePattern.MatchString(code) {
		code = "unknown"
	}
	e := &Error{Op: op, Status: status, Code: code, kind: provider.ErrTemporary}
	switch status {
	case http.StatusBadRequest, http.StatusPaymentRequired:
		e.kind = provider.ErrInvalid
		if code == "charge_already_refunded" {
			e.kind = provider.ErrAlreadyRefunded
		}
	case http.StatusUnauthorized, http.StatusForbidden:
		e.kind = provider.ErrUnauthorized
	case http.StatusNotFound:
		e.kind = provider.ErrNotFound
	}
	// 409 (the same key is being processed), 424, 429 and every 5xx stay temporary.
	return e
}

// ref reads a field that is either an ID or the expanded object.
type ref struct {
	ID     string
	Status string
}

func (r *ref) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &r.ID)
	}
	var o struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	r.ID, r.Status = o.ID, o.Status
	return nil
}
