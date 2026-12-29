package billing

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kongken/mono/internal/platform/rpcauth"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// stub answers IngestStripeEvent and records what it got.
type stub struct {
	err  error
	got  *billingv1.IngestStripeEventRequest
	call rpcauth.Call
}

func (s *stub) Invoke(ctx context.Context, method string, in, _ any, _ ...grpc.CallOption) error {
	if method != billingv1.PaymentService_IngestStripeEvent_FullMethodName {
		return status.Error(codes.Unimplemented, method)
	}
	s.got, s.call = proto.CloneOf(in.(*billingv1.IngestStripeEventRequest)), rpcauth.CallFrom(ctx)
	return s.err
}

func (s *stub) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, status.Error(codes.Unimplemented, "stream")
}

func TestWebhookPassesTheRawBodyOn(t *testing.T) {
	body := []byte("{ \"b\":1,\n\t\"a\": \"\u00e9\" }  ")
	for _, c := range []struct {
		name, method string
		body         []byte
		header       []string
		answer       error
		code         int
		called       bool
	}{
		{"accepted", http.MethodPost, body, []string{"t=1,v1=ab"}, nil, http.StatusOK, true},
		{"refused signature", http.MethodPost, body, []string{"t=1,v1=ab"}, status.Error(codes.InvalidArgument, "invalid"), http.StatusBadRequest, true},
		{"not stored", http.MethodPost, body, []string{"t=1,v1=ab"}, status.Error(codes.Internal, "database"), http.StatusServiceUnavailable, true},
		{"billing is down", http.MethodPost, body, []string{"t=1,v1=ab"}, status.Error(codes.Unavailable, "down"), http.StatusServiceUnavailable, true},
		{"unsigned", http.MethodPost, body, nil, nil, http.StatusBadRequest, false},
		{"two signatures headers", http.MethodPost, body, []string{"t=1,v1=ab", "t=1,v1=cd"}, nil, http.StatusBadRequest, false},
		{"endless signature", http.MethodPost, body, []string{strings.Repeat("a", maxSignature+1)}, nil, http.StatusBadRequest, false},
		{"largest body", http.MethodPost, bytes.Repeat([]byte("x"), maxWebhook), []string{"t=1,v1=ab"}, nil, http.StatusOK, true},
		{"too large", http.MethodPost, bytes.Repeat([]byte("x"), maxWebhook+1), []string{"t=1,v1=ab"}, nil, http.StatusRequestEntityTooLarge, false},
		{"another method", http.MethodGet, nil, []string{"t=1,v1=ab"}, nil, http.StatusMethodNotAllowed, false},
	} {
		s := &stub{err: c.answer}
		r := httptest.NewRequest(c.method, WebhookPath, bytes.NewReader(c.body))
		r.Header.Set("Cookie", "session=somebody")
		for _, h := range c.header {
			r.Header.Add("Stripe-Signature", h)
		}
		w := httptest.NewRecorder()
		NewWebhook(s).ServeHTTP(w, r)
		if w.Code != c.code || (s.got != nil) != c.called {
			t.Errorf("%s: status %d, called %v", c.name, w.Code, s.got != nil)
			continue
		}
		if c.called && (!bytes.Equal(s.got.GetPayload(), c.body) || s.got.GetSignature() != c.header[0] || s.call.UserID != "" || len(s.call.Roles) != 0) {
			t.Errorf("%s: billing got something else than what arrived", c.name)
		}
		if w.Body.Len() != 0 {
			t.Errorf("%s: the answer says %q", c.name, w.Body)
		}
	}
}
