// Package google is the Workspace adapter of the mail service and the only code that holds
// Google credentials. It signs its own service-account assertions (domain-wide delegation) and
// calls the REST APIs directly.
//
// No request leaves without a grant: every operation first turns its target into one through
// the Authorizer, which only knows the managed domains, and the request helper takes nothing
// else. The one exception is CheckHosting, which looks at a domain an administrator wants to add
// and only reads. The adapter never lists the domains of the Workspace customer.
package google

import (
	"bytes"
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

	"github.com/kongken/mono/internal/mail/provider"
)

// Authorizer decides whether a domain is managed and names the administrator to act as.
type Authorizer interface {
	// Authorize returns the admin subject for domain, or provider.ErrUnmanaged.
	Authorize(ctx context.Context, domain string) (adminSubject string, err error)
	// AuthorizeDomain is the permission to add, verify or delete the domain itself: only for a
	// custom domain this service registered, never for a hosted one.
	AuthorizeDomain(ctx context.Context, domain string) (adminSubject string, err error)
}

// Endpoints are the API roots. Only tests change them; there is no configuration for it, so the
// credentials cannot be pointed at another host by a setting.
type Endpoints struct {
	Token     string
	Directory string
	Gmail     string
	Reports   string
	// SiteVerification proves control of a domain over DNS.
	SiteVerification string
}

// ProductionEndpoints are Google's.
var ProductionEndpoints = Endpoints{
	Token:     "https://oauth2.googleapis.com/token",
	Directory: "https://admin.googleapis.com/admin/directory/v1",
	Gmail:     "https://gmail.googleapis.com/gmail/v1",
	Reports:   "https://admin.googleapis.com/admin/reports/v1",

	SiteVerification: "https://www.googleapis.com/siteVerification/v1",
}

const (
	// callTimeout bounds one HTTP exchange.
	callTimeout = 20 * time.Second
	// maxResponse bounds an ordinary JSON answer.
	maxResponse = 16 << 20
)

// Client implements the provider interfaces.
type Client struct {
	auth      Authorizer
	endpoints Endpoints
	http      *http.Client
	// stream serves downloads: the caller's context bounds them instead of a fixed time.
	stream *http.Client
	tokens *tokenSource
}

// Option adjusts a Client in tests.
type Option func(*Client)

// WithEndpoints replaces the API roots.
func WithEndpoints(e Endpoints) Option { return func(c *Client) { c.endpoints = e } }

// New builds the client from a service account key.
func New(key ServiceAccount, auth Authorizer, opts ...Option) (*Client, error) {
	if auth == nil {
		return nil, errors.New("an authorizer is required")
	}
	// An API answer is never a redirect; following one would carry the token elsewhere.
	stay := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c := &Client{auth: auth, endpoints: ProductionEndpoints, http: &http.Client{Timeout: callTimeout, CheckRedirect: stay}, stream: &http.Client{CheckRedirect: stay}}
	for _, o := range opts {
		o(c)
	}
	c.tokens = newTokenSource(key, c.endpoints.Token, c.http)
	return c, nil
}

// grant is the permission to send requests about one managed domain. Only authorize and
// authorizeDomain make one, and CheckHosting its own.
type grant struct {
	domain string
	admin  string
}

// authorize checks that every address (or bare domain) is on one and the same managed domain.
func (c *Client) authorize(ctx context.Context, target string, more ...string) (grant, error) {
	domain := domainOf(target)
	for _, m := range more {
		if domainOf(m) != domain {
			return grant{}, provider.ErrUnmanaged
		}
	}
	if domain == "" {
		return grant{}, provider.ErrUnmanaged
	}
	admin, err := c.auth.Authorize(ctx, domain)
	if err != nil {
		return grant{}, err
	}
	if admin == "" {
		return grant{}, provider.ErrUnmanaged
	}
	return grant{domain: domain, admin: admin}, nil
}

// domainOf returns the part after the last @, or the whole string when there is none.
func domainOf(target string) string {
	if i := strings.LastIndexByte(target, '@'); i >= 0 {
		if i == 0 {
			return ""
		}
		target = target[i+1:]
	}
	return target
}

// call is one API request.
type call struct {
	op      string
	method  string
	url     string
	scope   string
	subject string
	in      any
	out     any
	// limit bounds the answer (maxResponse by default).
	limit int64
	// stream leaves the time limit to the context.
	stream bool
}

// send performs a JSON call under a grant.
func (c *Client) send(ctx context.Context, g grant, r call) error {
	res, err := c.open(ctx, g, r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if r.out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return nil
	}
	limit := r.limit
	if limit == 0 {
		limit = maxResponse
	}
	body := &io.LimitedReader{R: res.Body, N: limit}
	if err = json.NewDecoder(body).Decode(r.out); err != nil {
		if body.N <= 0 {
			return &Error{Op: r.op, Status: res.StatusCode, Reason: "over_limit", kind: provider.ErrTooLarge}
		}
		return &Error{Op: r.op, Status: res.StatusCode, Reason: "unreadable_response", kind: provider.ErrTemporary}
	}
	return nil
}

// open performs a call and returns the successful response; the caller closes its body.
func (c *Client) open(ctx context.Context, g grant, r call) (*http.Response, error) {
	if g.domain == "" || g.admin == "" {
		return nil, provider.ErrUnmanaged
	}
	if !plainPath(r.url) {
		return nil, &Error{Op: r.op, Reason: "bad_id", kind: provider.ErrInvalid}
	}
	subject := r.subject
	if subject == "" {
		subject = g.admin
	}
	token, err := c.tokens.token(ctx, subject, r.scope)
	if err != nil {
		return nil, withOp(err, r.op)
	}
	var body io.Reader
	if r.in != nil {
		b, err := json.Marshal(r.in)
		if err != nil {
			return nil, &Error{Op: r.op, Reason: "unencodable_request", kind: provider.ErrInvalid}
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.url, body)
	if err != nil {
		return nil, &Error{Op: r.op, Reason: "bad_request_url", kind: provider.ErrInvalid}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.http
	if r.stream {
		hc = c.stream
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, transportError(ctx, r.op, err)
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return res, nil
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		c.tokens.forget(subject, r.scope)
	}
	return nil, apiError(r.op, res)
}

// Error is a failed call. It names the operation, the HTTP status and Google's reason code, and
// nothing about who or what the call was about.
type Error struct {
	Op     string
	Status int
	Reason string
	kind   error
}

func (e *Error) Error() string {
	return fmt.Sprintf("google %s: %v (http %d, %s)", e.Op, e.kind, e.Status, e.Reason)
}

func (e *Error) Unwrap() error { return e.kind }

func withOp(err error, op string) error {
	var e *Error
	if errors.As(err, &e) {
		c := *e
		c.Op = op + "/token"
		return &c
	}
	return err
}

// transportError classifies a failed exchange. net/http's own error repeats the URL, which holds
// addresses, so it is dropped.
func transportError(ctx context.Context, op string, err error) error {
	reason := "network"
	var u *url.Error
	switch {
	case ctx.Err() != nil:
		reason = "canceled"
	case errors.As(err, &u) && u.Timeout():
		reason = "timeout"
	}
	return &Error{Op: op, Reason: reason, kind: provider.ErrTemporary}
}

var reasonPattern = regexp.MustCompile(`^[A-Za-z_]{1,64}$`)

func cleanReason(r string) string {
	if reasonPattern.MatchString(r) {
		return r
	}
	return "unknown"
}

type apiErrorBody struct {
	Error struct {
		Status string `json:"status"`
		Errors []struct {
			Reason string `json:"reason"`
		} `json:"errors"`
		Details []struct {
			Reason string `json:"reason"`
		} `json:"details"`
	} `json:"error"`
}

// apiError maps an error answer to one of the provider errors.
func apiError(op string, res *http.Response) error {
	var body apiErrorBody
	_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&body)
	reason := "unknown"
	switch {
	case len(body.Error.Errors) > 0:
		reason = cleanReason(body.Error.Errors[0].Reason)
	case len(body.Error.Details) > 0:
		reason = cleanReason(body.Error.Details[0].Reason)
	case body.Error.Status != "":
		reason = cleanReason(body.Error.Status)
	}
	e := &Error{Op: op, Status: res.StatusCode, Reason: reason, kind: provider.ErrTemporary}
	switch res.StatusCode {
	case http.StatusBadRequest:
		e.kind = provider.ErrInvalid
		if reason == "failedPrecondition" || body.Error.Status == "FAILED_PRECONDITION" {
			e.kind = provider.ErrNotReady
		}
	case http.StatusForbidden:
		switch reason {
		case "rateLimitExceeded", "userRateLimitExceeded", "quotaExceeded", "dailyLimitExceeded", "RESOURCE_EXHAUSTED":
		default:
			e.kind = provider.ErrUnauthorized
		}
	case http.StatusNotFound:
		e.kind = provider.ErrNotFound
	case http.StatusConflict:
		e.kind = provider.ErrConflict
	case http.StatusPreconditionFailed:
		// The Directory API answers 412 for limits and states of the customer (no licence left).
		e.kind = provider.ErrTemporary
	case http.StatusRequestEntityTooLarge:
		e.kind = provider.ErrTooLarge
	}
	return e
}

func seg(s string) string { return url.PathEscape(s) }

// plainPath refuses a URL with an empty or dot segment, which escaping leaves as they are. A server
// may take them for the parent: deleting "users/1/tokens/.." must never become deleting the user.
func plainPath(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	for p := range strings.SplitSeq(strings.TrimPrefix(u.EscapedPath(), "/"), "/") {
		if p == "" || p == "." || p == ".." {
			return false
		}
	}
	return true
}
