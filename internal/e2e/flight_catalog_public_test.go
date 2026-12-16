package e2e_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/bff/app"
	"github.com/kongken/mono/internal/bff/config"
	"github.com/kongken/mono/internal/bff/gateway"
	flightapp "github.com/kongken/mono/internal/flight/app"
	flightconfig "github.com/kongken/mono/internal/flight/config"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/platform/servicetoken"
	"github.com/kongken/mono/internal/platform/testkit"
	bffflightv1 "github.com/kongken/mono/pkg/proto/bff/flight/v1"
	"github.com/kongken/mono/pkg/proto/bff/flight/v1/bffflightv1connect"
	bfftripmapv1 "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
	"github.com/kongken/mono/pkg/proto/bff/tripmap/v1/bfftripmapv1connect"
	tripmapv1 "github.com/kongken/mono/pkg/proto/tripmap/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

// The non-flight product here is a signed status stub; the database-backed
// companion test exercises a real signed-in tripmap request.
type airportTripmap struct {
	tripmapv1.UnimplementedSystemServiceServer
	srv *grpcx.Server
}

func (*airportTripmap) GetStatus(context.Context, *tripmapv1.GetStatusRequest) (*tripmapv1.GetStatusResponse, error) {
	return &tripmapv1.GetStatusResponse{Ready: true}, nil
}

type airportStack struct {
	bff        *httptest.Server
	flight     *flightapp.Handlers
	flightHTTP *httptest.Server
	trip       *airportTripmap
	client     bffflightv1connect.AirportServiceClient
	airlines   bffflightv1connect.AirlineServiceClient
	directory  bffflightv1connect.AirportDirectoryServiceClient
}

// No account stores or session layer: this always runs, including on a clean
// checkout. Flight is the real app with the importer's validated golden output.
func newAirportStack(t *testing.T, transport, fixture string, enabled bool) *airportStack {
	t.Helper()
	return newAirportStackFor(t, transport, fixture, enabled, []string{"https://flight.example.com"})
}

// pilotAirlineSeed is the committed airline lookup sample, the file flight loads when an airline catalog is configured.
const pilotAirlineSeed = "../flight/airlines/seed/airlines.pilot.json"

// newAirportStackFor is the same stack with the browser origins the BFF's exact CORS list admits (the real
// browser smoke serves apps/flight from one of its own).
//
// airlineSeed is the optional airline seed path: leave it out and flight runs without an airline catalog.
func newAirportStackFor(t *testing.T, transport, fixture string, enabled bool, origins []string, airlineSeed ...string) *airportStack {
	t.Helper()
	return newAirportStackDirectory(t, transport, fixture, enabled, origins, "", airlineSeed...)
}

// newAirportStackDirectory is newAirportStackFor with an optional global airport directory: directoryPath is a
// version directory written by the offline importer ("" leaves the directory unconfigured, like production today).
func newAirportStackDirectory(t *testing.T, transport, fixture string, enabled bool, origins []string, directoryPath string, airlineSeed ...string) *airportStack {
	t.Helper()
	gin.SetMode(gin.TestMode)
	keys, ca := testkit.NewKeys(t), testkit.NewCA(t)
	serverCfg := func() grpcx.ServerConfig {
		c := grpcx.ServerConfig{Transport: transport, Listen: "127.0.0.1:0"}
		if transport == "tls" {
			cert := ca.Issue(t)
			c.CertFile, c.KeyFile = cert.CertFile, cert.KeyFile
		}
		return c
	}
	trip := &airportTripmap{}
	verifier := &servicetoken.Verifier{Issuer: "bff", Audience: "tripmap", Keys: map[string]ed25519.PublicKey{"k1": keys.Private.Public().(ed25519.PublicKey)}}
	srv, err := grpcx.Start(serverCfg(), func(r grpc.ServiceRegistrar) { tripmapv1.RegisterSystemServiceServer(r, trip) }, []grpc.UnaryServerInterceptor{rpcauth.UnaryServerInterceptor(verifier)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Shutdown(time.Second) })
	trip.srv = srv
	tripHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	t.Cleanup(tripHTTP.Close)
	cfg := &config.Config{Upstreams: map[string]string{"tripmap": tripHTTP.URL},
		CORSAllowedOrigins: origins,
		InternalAuth:       config.InternalAuth{Issuer: "bff", KID: "k1", PrivateKeyFile: keys.PrivateFile},
		GRPC:               config.GRPCConfig{CAFile: ca.CAFile, Services: map[string]config.GRPCService{"tripmap": {Address: srv.Addr(), Transport: transport}}},
	}
	stack := &airportStack{trip: trip}
	if enabled {
		airlinePath := ""
		if len(airlineSeed) > 0 {
			airlinePath = airlineSeed[0]
		}
		f := flightapp.New(&flightconfig.AppConfig{Catalog: flightconfig.CatalogConfig{Path: "../flight/catalog/testdata/" + fixture}, GRPC: serverCfg(),
			Airlines:         flightconfig.AirlinesConfig{Path: airlinePath},
			AirportDirectory: flightconfig.AirportDirectoryConfig{Path: directoryPath},
			InternalAuth:     servicetoken.VerifyConfig{Issuer: "bff", Audience: "flight", TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}},
		})
		if err := f.Bootstrap(context.Background()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Shutdown() })
		router := gin.New()
		f.Routes(router)
		stack.flight, stack.flightHTTP = f, httptest.NewServer(router)
		t.Cleanup(stack.flightHTTP.Close)
		cfg.Upstreams["flight"] = stack.flightHTTP.URL
		cfg.GRPC.Services["flight"] = config.GRPCService{Address: f.GRPCAddr(), Transport: transport}
	}
	h := app.New(cfg)
	h.SetServices([]gateway.Service{{Name: "tripmap", GRPC: true}, {Name: "flight", GRPC: true, Optional: true}})
	if err := h.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Shutdown() })
	router := gin.New()
	h.Routes(router)
	stack.bff = httptest.NewServer(router)
	t.Cleanup(stack.bff.Close)
	stack.client = bffflightv1connect.NewAirportServiceClient(stack.bff.Client(), stack.bff.URL+"/api")
	stack.airlines = bffflightv1connect.NewAirlineServiceClient(stack.bff.Client(), stack.bff.URL+"/api")
	stack.directory = bffflightv1connect.NewAirportDirectoryServiceClient(stack.bff.Client(), stack.bff.URL+"/api")
	return stack
}

func TestFlightAnonymousCatalogChain(t *testing.T) {
	for _, transport := range []string{"tls", "h2c"} {
		t.Run(transport, func(t *testing.T) {
			s := newAirportStack(t, transport, "pilot.golden.json", true)
			ctx := context.Background()
			req := connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IataCode{IataCode: " hkg "}})
			// Browser credentials and identity claims must not be passed to flight or
			// cause a session lookup. No CSRF token is supplied.
			req.Header().Set("Cookie", "bff_session=invalid")
			req.Header().Set("Authorization", "Bearer browser-token")
			req.Header().Set("X-Kongken-User", "invented-user")
			a, err := s.client.GetAirport(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			b, err := s.client.GetAirport(ctx, connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IcaoCode{IcaoCode: " vhhh "}}))
			if err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(a.Msg, b.Msg) || a.Msg.Airport.IataCode != "HKG" || a.Msg.Airport.Timezone != "Asia/Hong_Kong" || a.Msg.Catalog.GetSourceVersion() != "fixture-1" || a.Msg.Catalog.GetSnapshotDate() != "2026-12-08" {
				t.Fatalf("airport or metadata mismatch: %v %v", a.Msg, b.Msg)
			}
			for _, tc := range []struct{ query, code string }{{"Hong  KONG", "HKG"}, {"cHaNgI", "SIN"}} {
				res, err := s.client.ListAirports(ctx, connect.NewRequest(&bffflightv1.ListAirportsRequest{Query: tc.query}))
				if err != nil || len(res.Msg.Airports) != 1 || res.Msg.Airports[0].IataCode != tc.code {
					t.Fatalf("query %q: %v %v", tc.query, res, err)
				}
			}
			all, err := s.client.ListAirports(ctx, connect.NewRequest(&bffflightv1.ListAirportsRequest{}))
			if err != nil {
				t.Fatal(err)
			}
			var order []string
			for _, a := range all.Msg.Airports {
				order = append(order, a.IataCode)
			}
			if strings.Join(order, ",") != "BKK,CAN,HKG,SIN,SZX,TPE" || all.Msg.TotalMatches != 6 || all.Msg.Truncated {
				t.Fatalf("list: %v", all.Msg)
			}
			limited, err := s.client.ListAirports(ctx, connect.NewRequest(&bffflightv1.ListAirportsRequest{Limit: 2}))
			if err != nil || len(limited.Msg.Airports) != 2 || limited.Msg.TotalMatches != 6 || !limited.Msg.Truncated {
				t.Fatalf("limit: %v %v", limited, err)
			}
			for _, query := range []string{"no such city", "HKG"} {
				empty, err := s.client.ListAirports(ctx, connect.NewRequest(&bffflightv1.ListAirportsRequest{Query: query}))
				if err != nil || len(empty.Msg.Airports) != 0 || empty.Msg.TotalMatches != 0 || empty.Msg.Truncated {
					t.Fatalf("empty %q: %v %v", query, empty, err)
				}
			}
			for _, tc := range []struct {
				code string
				want connect.Code
			}{{"AAA", connect.CodeNotFound}, {"HK", connect.CodeInvalidArgument}, {"H!G", connect.CodeInvalidArgument}} {
				_, err := s.client.GetAirport(ctx, connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IataCode{IataCode: tc.code}}))
				if connect.CodeOf(err) != tc.want {
					t.Fatalf("%q: %v", tc.code, err)
				}
			}
			if _, err := s.client.GetAirport(ctx, connect.NewRequest(&bffflightv1.GetAirportRequest{})); connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("missing code: %v", err)
			}
			for _, req := range []*bffflightv1.ListAirportsRequest{{Limit: -1}, {Query: strings.Repeat("界", 101)}} {
				if _, err := s.client.ListAirports(ctx, connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeInvalidArgument {
					t.Fatalf("invalid list: %v", err)
				}
			}
		})
	}
}

func TestFlightUnknownMetadataStaysUnknown(t *testing.T) {
	s := newAirportStack(t, "h2c", "warnings.golden.json", true)
	res, err := s.client.GetAirport(context.Background(), connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IataCode{IataCode: "CDG"}}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Msg.Airport.Timezone != "unknown" || res.Msg.Catalog.SourceVersion != nil || res.Msg.Catalog.SnapshotDate != nil || res.Msg.Catalog.RetrievedAt != nil {
		t.Fatalf("unknown fields inferred: %v", res.Msg)
	}
}

func TestFlightOutageDoesNotGateOtherProducts(t *testing.T) {
	for _, transport := range []string{"tls", "h2c"} {
		t.Run(transport, func(t *testing.T) {
			s := newAirportStack(t, transport, "pilot.golden.json", true)
			check := func(wantReady, wantFlight bool) {
				t.Helper()
				res, err := s.bff.Client().Get(s.bff.URL + "/readyz")
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				var body struct {
					Ready        bool
					Dependencies []health.Status
				}
				if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Ready != wantReady || (res.StatusCode == 200) != wantReady {
					t.Fatalf("global readiness: %d %+v", res.StatusCode, body)
				}
				productRes, err := s.bff.Client().Get(s.bff.URL + "/readyz/flight")
				if err != nil {
					t.Fatal(err)
				}
				defer productRes.Body.Close()
				var product struct {
					Ready        bool
					Dependencies []health.Status
				}
				if err := json.NewDecoder(productRes.Body).Decode(&product); err != nil {
					t.Fatal(err)
				}
				if product.Ready != wantFlight || (productRes.StatusCode == 200) != wantFlight {
					t.Fatalf("flight readiness: %d %+v", productRes.StatusCode, product)
				}
				if len(product.Dependencies) != 2 {
					t.Fatalf("flight not observable: %+v", body)
				}
				for _, status := range product.Dependencies {
					if status.Ready != wantFlight {
						t.Fatalf("flight status: %+v", product.Dependencies)
					}
				}
			}
			check(true, true)
			_ = s.flight.Shutdown()
			s.flightHTTP.Close()
			for _, call := range []func() error{
				func() error {
					_, err := s.client.GetAirport(context.Background(), connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IataCode{IataCode: "HKG"}}))
					return err
				},
				func() error {
					_, err := s.client.ListAirports(context.Background(), connect.NewRequest(&bffflightv1.ListAirportsRequest{}))
					return err
				},
			} {
				if err := call(); connect.CodeOf(err) != connect.CodeUnavailable || strings.Contains(err.Error(), "127.0.0.1") {
					t.Fatalf("outage: %v", err)
				}
			}
			check(true, false)
			other := bfftripmapv1connect.NewStatusServiceClient(s.bff.Client(), s.bff.URL+"/api")
			if _, err := other.GetStatus(context.Background(), connect.NewRequest(&bfftripmapv1.GetStatusRequest{})); err != nil {
				t.Fatalf("other product: %v", err)
			}
			// Existing upstream health semantics remain strict.
			s.trip.srv.Shutdown(time.Second)
			check(false, false)
		})
	}
}

func TestFlightEntryPolicyAndDisabledRoutes(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "enabled"}[enabled], func(t *testing.T) {
			s := newAirportStack(t, "h2c", "pilot.golden.json", enabled)
			call := func(method, path, body, media, origin string) *http.Response {
				t.Helper()
				req, _ := http.NewRequest(method, s.bff.URL+path, strings.NewReader(body))
				req.Header.Set("Content-Type", media)
				req.Header.Set("Connect-Protocol-Version", "1")
				if origin != "" {
					req.Header.Set("Origin", origin)
				}
				if method == "OPTIONS" {
					req.Header.Set("Access-Control-Request-Method", "POST")
				}
				res, err := s.bff.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				_ = res.Body.Close()
				return res
			}
			for _, method := range []string{"GetAirport", "ListAirports"} {
				path := "/api/bff.flight.v1.AirportService/" + method
				want := 200
				if !enabled {
					want = 404
				}
				body := "{}"
				if method == "GetAirport" {
					body = `{"iataCode":"HKG"}`
				}
				if res := call("POST", path, body, "application/json", ""); res.StatusCode != want {
					t.Fatalf("%s: %d", path, res.StatusCode)
				}
			}
			if !enabled {
				if res := call("GET", "/readyz/flight", "", "", ""); res.StatusCode != 404 {
					t.Fatalf("disabled flight health route: %d", res.StatusCode)
				}
				return
			}
			path := "/api/bff.flight.v1.AirportService/ListAirports"
			pre := call("OPTIONS", path, "", "", "https://flight.example.com")
			if pre.StatusCode != 204 || pre.Header.Get("Access-Control-Allow-Origin") != "https://flight.example.com" {
				t.Fatalf("preflight: %d %v", pre.StatusCode, pre.Header)
			}
			bad := call("POST", path, "{}", "application/json", "https://evil.example.com")
			if bad.Header.Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("unlisted origin: %d %v", bad.StatusCode, bad.Header)
			}
			for _, tc := range []struct {
				method, path, body, media string
				want                      int
			}{
				{"POST", path, "{}", "application/grpc", 415}, {"POST", path, "{}", "application/grpc-web+proto", 415},
				{"GET", path, "", "application/json", 405},
				{"POST", "/api/bff.flight.v1.AirportService/Write", "{}", "application/json", 404},
				{"POST", "/api/flight.v1.AirportService/GetAirport", "{}", "application/json", 404},
				{"POST", path, `{"query":"` + strings.Repeat("a", 5000) + `"}`, "application/json", 429},
			} {
				if res := call(tc.method, tc.path, tc.body, tc.media, ""); res.StatusCode != tc.want {
					t.Errorf("%s %s %s: got %d want %d", tc.method, tc.path, tc.media, res.StatusCode, tc.want)
				}
			}
		})
	}
}
