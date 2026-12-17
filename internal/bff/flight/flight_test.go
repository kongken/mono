package flight_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/bff/flight"
	"github.com/kongken/mono/internal/bff/ingress"
	"github.com/kongken/mono/internal/bff/session"
	"github.com/kongken/mono/internal/platform/rpcauth"
	bffv1 "github.com/kongken/mono/pkg/proto/bff/flight/v1"
	"github.com/kongken/mono/pkg/proto/bff/flight/v1/bffflightv1connect"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type airports struct {
	flightv1.AirportServiceClient
	get func(context.Context) (*flightv1.GetAirportResponse, error)
}

func (a airports) GetAirport(ctx context.Context, _ *flightv1.GetAirportRequest, _ ...grpc.CallOption) (*flightv1.GetAirportResponse, error) {
	return a.get(ctx)
}

type limiterFunc func(context.Context, string, int64, time.Duration) (bool, error)

func (f limiterFunc) Allow(c context.Context, k string, n int64, w time.Duration) (bool, error) {
	return f(c, k, n, w)
}

func TestAnonymousIngressNeverCreatesAUserOrReadsASession(t *testing.T) {
	upstream := airports{get: func(ctx context.Context) (*flightv1.GetAirportResponse, error) {
		call := rpcauth.CallFrom(ctx)
		if call.UserID != "" || len(call.Roles) != 0 {
			t.Errorf("invented identity: %+v", call)
		}
		d, ok := ctx.Deadline()
		if !ok || time.Until(d) > ingress.DefaultTimeout {
			t.Error("unbounded query")
		}
		return &flightv1.GetAirportResponse{}, nil
	}}
	handler := flight.New(upstream, nil)
	_, httpHandler := bffflightv1connect.NewAirportServiceHandler(handler, connect.WithInterceptors(ingress.Interceptor(ingress.Policy{
		Authenticate: func(context.Context, http.Header) (session.BrowserSession, error) {
			t.Error("airport read looked up a browser session")
			return session.BrowserSession{UserID: "u1"}, nil
		},
	})))
	srv := httptest.NewServer(httpHandler)
	defer srv.Close()
	client := bffflightv1connect.NewAirportServiceClient(srv.Client(), srv.URL)
	req := connect.NewRequest(&bffv1.GetAirportRequest{})
	req.Header().Set("Cookie", "bff_session=pretend")
	req.Header().Set("Authorization", "Bearer forged")
	req.Header().Set("X-Kongken-User", "u1")
	if _, err := client.GetAirport(context.Background(), req); err != nil {
		t.Fatal(err)
	}
}

func TestAirportConcurrencyIsBoundedAndSlotsAreReleased(t *testing.T) {
	started, release := make(chan struct{}, flight.MaxConcurrent), make(chan struct{})
	h := flight.New(airports{get: func(context.Context) (*flightv1.GetAirportResponse, error) {
		started <- struct{}{}
		<-release
		return nil, status.Error(codes.Unavailable, "secret internal address")
	}}, nil)
	done := make(chan error, flight.MaxConcurrent)
	for i := 0; i < flight.MaxConcurrent; i++ {
		go func() {
			_, err := h.GetAirport(context.Background(), connect.NewRequest(&bffv1.GetAirportRequest{}))
			done <- err
		}()
	}
	for i := 0; i < flight.MaxConcurrent; i++ {
		<-started
	}
	if _, err := h.GetAirport(context.Background(), connect.NewRequest(&bffv1.GetAirportRequest{})); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("overload: %v", err)
	}
	close(release)
	for i := 0; i < flight.MaxConcurrent; i++ {
		if err := <-done; connect.CodeOf(err) != connect.CodeUnavailable || err.Error() != "unavailable: service unavailable" {
			t.Errorf("error mapping: %v", err)
		}
	}
	if _, err := h.GetAirport(context.Background(), connect.NewRequest(&bffv1.GetAirportRequest{})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("slot not released: %v", err)
	}
}

func TestAirportRateLimitUsesTheSharedClientIPBudget(t *testing.T) {
	for _, tc := range []struct {
		name  string
		allow bool
		err   error
		want  connect.Code
	}{{"exhausted", false, nil, connect.CodeResourceExhausted}, {"redis down", false, errors.New("redis credentials"), connect.CodeUnavailable}} {
		t.Run(tc.name, func(t *testing.T) {
			h := flight.New(airports{get: func(context.Context) (*flightv1.GetAirportResponse, error) {
				t.Error("limited call reached flight")
				return nil, nil
			}}, limiterFunc(func(_ context.Context, key string, limit int64, window time.Duration) (bool, error) {
				if key != "flight:airports:203.0.113.1" || limit != 120 || window != time.Minute {
					t.Errorf("wrong budget: %s %d %v", key, limit, window)
				}
				return tc.allow, tc.err
			}))
			ctx := rpcauth.WithCall(context.Background(), rpcauth.Call{ClientIP: "203.0.113.1"})
			for i := 0; i < flight.MaxConcurrent+1; i++ {
				var err error
				if i%2 == 0 {
					_, err = h.GetAirport(ctx, connect.NewRequest(&bffv1.GetAirportRequest{}))
				} else {
					_, err = h.ListAirports(ctx, connect.NewRequest(&bffv1.ListAirportsRequest{}))
				}
				if connect.CodeOf(err) != tc.want {
					t.Fatalf("limited: %v", err)
				}
			}
		})
	}
}
