package flight_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

type airlineClient struct {
	flightv1.AirlineServiceClient
	get  func(context.Context) (*flightv1.GetAirlineResponse, error)
	list func(context.Context) (*flightv1.ListAirlinesResponse, error)
}

func (a airlineClient) GetAirline(ctx context.Context, _ *flightv1.GetAirlineRequest, _ ...grpc.CallOption) (*flightv1.GetAirlineResponse, error) {
	return a.get(ctx)
}

func (a airlineClient) ListAirlines(ctx context.Context, _ *flightv1.ListAirlinesRequest, _ ...grpc.CallOption) (*flightv1.ListAirlinesResponse, error) {
	return a.list(ctx)
}

func ptr(s string) *string { return &s }

func TestAirlineIngressNeverCreatesAUserOrReadsASession(t *testing.T) {
	upstream := airlineClient{get: func(ctx context.Context) (*flightv1.GetAirlineResponse, error) {
		call := rpcauth.CallFrom(ctx)
		if call.UserID != "" || len(call.Roles) != 0 {
			t.Errorf("invented identity: %+v", call)
		}
		if d, ok := ctx.Deadline(); !ok || time.Until(d) > ingress.DefaultTimeout {
			t.Error("unbounded query")
		}
		return &flightv1.GetAirlineResponse{}, nil
	}}
	_, httpHandler := bffflightv1connect.NewAirlineServiceHandler(flight.NewAirline(upstream, nil), connect.WithInterceptors(ingress.Interceptor(ingress.Policy{
		Authenticate: func(context.Context, http.Header) (session.BrowserSession, error) {
			t.Error("airline read looked up a browser session")
			return session.BrowserSession{UserID: "u1"}, nil
		},
	})))
	srv := httptest.NewServer(httpHandler)
	defer srv.Close()
	client := bffflightv1connect.NewAirlineServiceClient(srv.Client(), srv.URL)
	req := connect.NewRequest(&bffv1.GetAirlineRequest{})
	req.Header().Set("Cookie", "bff_session=pretend")
	req.Header().Set("Authorization", "Bearer forged")
	req.Header().Set("X-Kongken-User", "u1")
	if _, err := client.GetAirline(context.Background(), req); err != nil {
		t.Fatal(err)
	}
}

func TestAirlineMappingKeepsUnknownValuesUnset(t *testing.T) {
	evidence := &flightv1.Evidence{Kind: "airport_official", SourceUrl: "https://airport.example/airlines", ReviewedAt: "2026-12-10"}
	upstream := airlineClient{
		get: func(context.Context) (*flightv1.GetAirlineResponse, error) {
			return &flightv1.GetAirlineResponse{Airline: &flightv1.Airline{
				WikidataId: "Q1", Name: "Sample Air", IataCode: ptr("SA"), WikidataReviewedAt: "2026-12-10",
				PilotBasis:     &flightv1.Claim{Value: "listed", Evidence: evidence},
				OperatingModel: &flightv1.Claim{Value: "Unknown"},
			}, Catalog: &flightv1.AirlineCatalogInfo{ScopeStatus: "explicit", AirlineCount: 1}}, nil
		},
		list: func(context.Context) (*flightv1.ListAirlinesResponse, error) {
			asOf := "2026-01-01"
			full := &flightv1.Airline{
				WikidataId: "Q2", Name: "Full Air", IataCode: ptr("FA"), IcaoCode: ptr("FUL"),
				PilotBasis:     &flightv1.Claim{Value: "x", Evidence: &flightv1.Evidence{Kind: "airline_official", SourceUrl: "https://full.example/", AsOf: &asOf, ReviewedAt: "2026-12-11"}},
				OperatingModel: &flightv1.Claim{Value: "LCC", Evidence: evidence},
				Group:          &flightv1.Claim{Value: "Full Group", Evidence: evidence},
				Hubs:           []*flightv1.Claim{{Value: "HKG", Evidence: evidence}},
			}
			return &flightv1.ListAirlinesResponse{Airlines: []*flightv1.Airline{full}, TotalMatches: 4, Truncated: true, Catalog: &flightv1.AirlineCatalogInfo{AirlineCount: 4}}, nil
		},
	}
	h := flight.NewAirline(upstream, nil)
	got, err := h.GetAirline(context.Background(), connect.NewRequest(&bffv1.GetAirlineRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	a := got.Msg.Airline
	if a.IataCode == nil || *a.IataCode != "SA" || a.IcaoCode != nil || a.Group != nil || len(a.Hubs) != 0 ||
		a.OperatingModel.Value != "Unknown" || a.OperatingModel.Evidence != nil || a.PilotBasis.Evidence.AsOf != nil ||
		a.PilotBasis.Evidence.SourceUrl != "https://airport.example/airlines" || got.Msg.Catalog.ScopeStatus != "explicit" {
		t.Fatalf("mapping altered the record: %v", got.Msg)
	}
	list, err := h.ListAirlines(context.Background(), connect.NewRequest(&bffv1.ListAirlinesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	f := list.Msg.Airlines[0]
	if list.Msg.TotalMatches != 4 || !list.Msg.Truncated || f.Group.Value != "Full Group" || f.Group.Evidence == nil || len(f.Hubs) != 1 || f.Hubs[0].Value != "HKG" ||
		f.PilotBasis.Evidence.AsOf == nil || *f.PilotBasis.Evidence.AsOf != "2026-01-01" || *f.IcaoCode != "FUL" {
		t.Fatalf("list mapping: %v", list.Msg)
	}
}

func TestAirlineUpstreamErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		in   codes.Code
		want connect.Code
	}{
		{codes.NotFound, connect.CodeNotFound},
		{codes.InvalidArgument, connect.CodeInvalidArgument},
		// "not configured" is told apart from "not found" and from an outage.
		{codes.FailedPrecondition, connect.CodeFailedPrecondition},
		{codes.Unavailable, connect.CodeUnavailable},
		{codes.Internal, connect.CodeInternal},
	} {
		fail := func() error { return status.Error(tc.in, "secret internal address 10.0.0.7") }
		h := flight.NewAirline(airlineClient{
			get:  func(context.Context) (*flightv1.GetAirlineResponse, error) { return nil, fail() },
			list: func(context.Context) (*flightv1.ListAirlinesResponse, error) { return nil, fail() },
		}, nil)
		_, err1 := h.GetAirline(context.Background(), connect.NewRequest(&bffv1.GetAirlineRequest{}))
		_, err2 := h.ListAirlines(context.Background(), connect.NewRequest(&bffv1.ListAirlinesRequest{}))
		for _, err := range []error{err1, err2} {
			if connect.CodeOf(err) != tc.want {
				t.Errorf("%v -> %v, want %v", tc.in, err, tc.want)
			}
			if tc.in == codes.Unavailable || tc.in == codes.Internal {
				if strings.Contains(err.Error(), "10.0.0.7") {
					t.Errorf("internal detail leaked: %v", err)
				}
			}
		}
	}
}

func TestAirlineConcurrencyIsBoundedAndSlotsAreReleased(t *testing.T) {
	started, release := make(chan struct{}, flight.MaxConcurrent), make(chan struct{})
	h := flight.NewAirline(airlineClient{list: func(context.Context) (*flightv1.ListAirlinesResponse, error) {
		started <- struct{}{}
		<-release
		return nil, status.Error(codes.Unavailable, "secret")
	}}, nil)
	done := make(chan error, flight.MaxConcurrent)
	for i := 0; i < flight.MaxConcurrent; i++ {
		go func() {
			_, err := h.ListAirlines(context.Background(), connect.NewRequest(&bffv1.ListAirlinesRequest{}))
			done <- err
		}()
	}
	for i := 0; i < flight.MaxConcurrent; i++ {
		<-started
	}
	if _, err := h.ListAirlines(context.Background(), connect.NewRequest(&bffv1.ListAirlinesRequest{})); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("overload: %v", err)
	}
	close(release)
	for i := 0; i < flight.MaxConcurrent; i++ {
		if err := <-done; connect.CodeOf(err) != connect.CodeUnavailable {
			t.Errorf("error mapping: %v", err)
		}
	}
	if _, err := h.ListAirlines(context.Background(), connect.NewRequest(&bffv1.ListAirlinesRequest{})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("slot not released: %v", err)
	}
}

func TestAirlineRateLimitUsesItsOwnClientIPBudget(t *testing.T) {
	for _, tc := range []struct {
		name  string
		allow bool
		err   error
		want  connect.Code
	}{{"exhausted", false, nil, connect.CodeResourceExhausted}, {"redis down", false, errors.New("redis credentials"), connect.CodeUnavailable}} {
		t.Run(tc.name, func(t *testing.T) {
			h := flight.NewAirline(airlineClient{
				get: func(context.Context) (*flightv1.GetAirlineResponse, error) {
					t.Error("limited call reached flight")
					return nil, nil
				},
				list: func(context.Context) (*flightv1.ListAirlinesResponse, error) {
					t.Error("limited call reached flight")
					return nil, nil
				},
			}, limiterFunc(func(_ context.Context, key string, limit int64, window time.Duration) (bool, error) {
				if key != "flight:airlines:203.0.113.1" || limit != 120 || window != time.Minute {
					t.Errorf("wrong budget: %s %d %v", key, limit, window)
				}
				return tc.allow, tc.err
			}))
			ctx := rpcauth.WithCall(context.Background(), rpcauth.Call{ClientIP: "203.0.113.1"})
			for i := 0; i < flight.MaxConcurrent+1; i++ {
				var err error
				if i%2 == 0 {
					_, err = h.GetAirline(ctx, connect.NewRequest(&bffv1.GetAirlineRequest{}))
				} else {
					_, err = h.ListAirlines(ctx, connect.NewRequest(&bffv1.ListAirlinesRequest{}))
				}
				if connect.CodeOf(err) != tc.want {
					t.Fatalf("limited: %v", err)
				}
			}
		})
	}
}
