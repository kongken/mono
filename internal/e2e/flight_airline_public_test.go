package e2e_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	bffflightv1 "github.com/kongken/mono/pkg/proto/bff/flight/v1"
	"google.golang.org/protobuf/proto"
)

func getAirline(s *airportStack, req *bffflightv1.GetAirlineRequest, headers ...string) (*connect.Response[bffflightv1.GetAirlineResponse], error) {
	r := connect.NewRequest(req)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header().Set(headers[i], headers[i+1])
	}
	return s.airlines.GetAirline(context.Background(), r)
}

func airlineIATAReq(code string) *bffflightv1.GetAirlineRequest {
	return &bffflightv1.GetAirlineRequest{Code: &bffflightv1.GetAirlineRequest_IataCode{IataCode: code}}
}

func airlineICAOReq(code string) *bffflightv1.GetAirlineRequest {
	return &bffflightv1.GetAirlineRequest{Code: &bffflightv1.GetAirlineRequest_IcaoCode{IcaoCode: code}}
}

func airlineList(t *testing.T, s *airportStack, req *bffflightv1.ListAirlinesRequest) *bffflightv1.ListAirlinesResponse {
	t.Helper()
	res, err := s.airlines.ListAirlines(context.Background(), connect.NewRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg
}

func iataOrder(as []*bffflightv1.Airline) string {
	var out []string
	for _, a := range as {
		out = append(out, a.GetIataCode())
	}
	return strings.Join(out, ",")
}

// The airline lookup sample is served through the real BFF and the real flight service over signed gRPC.
func TestFlightAirlineAnonymousChain(t *testing.T) {
	for _, transport := range []string{"tls", "h2c"} {
		t.Run(transport, func(t *testing.T) {
			s := newAirportStackFor(t, transport, "pilot.golden.json", true, []string{"https://flight.example.com"}, pilotAirlineSeed)
			// Browser credentials and identity claims change nothing: no session lookup, no CSRF token.
			a, err := getAirline(s, airlineIATAReq(" cx "), "Cookie", "bff_session=invalid", "Authorization", "Bearer browser-token", "X-Kongken-User", "invented-user")
			if err != nil {
				t.Fatal(err)
			}
			b, err := getAirline(s, airlineICAOReq(" cpa "))
			if err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(a.Msg, b.Msg) || a.Msg.Airline.Name != "Cathay Pacific" || a.Msg.Airline.WikidataId != "Q32141" {
				t.Fatalf("CX and CPA: %v %v", a.Msg, b.Msg)
			}
			air := a.Msg.Airline
			// Reviewed claims cross both hops with their evidence; the source gave no applicable date and no hub was reviewed.
			if air.OperatingModel.Value != "FSC" || air.OperatingModel.Evidence == nil || air.OperatingModel.Evidence.AsOf != nil ||
				air.Group == nil || air.Group.Value != "Cathay Group" || air.Group.Evidence == nil || len(air.Hubs) != 0 {
				t.Fatalf("reviewed claims = %v", air)
			}
			// Unknown stays unknown across both hops, each field on its own.
			ca, err := getAirline(s, airlineIATAReq("CA"))
			if err != nil {
				t.Fatal(err)
			}
			if m := ca.Msg.Airline.OperatingModel; m.Value != "Unknown" || m.Evidence != nil {
				t.Fatalf("CA operating model was filled: %v", m)
			}
			hx, err := getAirline(s, airlineIATAReq("HX"))
			if err != nil {
				t.Fatal(err)
			}
			if hx.Msg.Airline.Group != nil {
				t.Fatalf("HX group was filled: %v", hx.Msg.Airline.Group)
			}
			// An applicable date the source does state survives, apart from the review date.
			oz, err := getAirline(s, airlineIATAReq("OZ"))
			if err != nil {
				t.Fatal(err)
			}
			if g := oz.Msg.Airline.Group; g == nil || g.Value != "Hanjin Group" || g.Evidence.AsOf == nil || *g.Evidence.AsOf != "2025-05-01" || g.Evidence.ReviewedAt != "2027-01-01" {
				t.Fatalf("OZ group = %v", oz.Msg.Airline.Group)
			}
			ev := air.PilotBasis.Evidence
			if ev == nil || ev.Kind != "airport_official" || ev.AsOf != nil || ev.ReviewedAt != "2026-12-10" || !strings.HasPrefix(ev.SourceUrl, "https://") {
				t.Fatalf("evidence = %v", ev)
			}
			info := a.Msg.Catalog
			if info.SourceName != "Wikidata" || info.License != "CC0 1.0" || info.ScopeStatus != "explicit" || info.AirlineCount != 23 || len(info.InputSha256) != 64 ||
				!strings.Contains(info.ScopeBasis, "not current flights, route coverage") {
				t.Fatalf("catalog = %v", info)
			}

			all := airlineList(t, s, &bffflightv1.ListAirlinesRequest{})
			if all.TotalMatches != 23 || all.Truncated || iataOrder(all.Airlines) != "5J,AK,BR,CA,CI,CX,CZ,HX,JL,KE,MH,MM,MU,NH,OZ,PG,PR,SQ,TG,UO,VJ,VN,ZH" {
				t.Fatalf("list = %v", iataOrder(all.Airlines))
			}
			if got := airlineList(t, s, &bffflightv1.ListAirlinesRequest{Query: "  china   eastern "}); iataOrder(got.Airlines) != "MU" {
				t.Fatalf("name search = %v", got)
			}
			if got := airlineList(t, s, &bffflightv1.ListAirlinesRequest{Query: "cez"}); len(got.Airlines) != 0 || got.TotalMatches != 0 || got.Truncated || got.Catalog == nil {
				t.Fatalf("empty result = %v", got)
			}
			if got := airlineList(t, s, &bffflightv1.ListAirlinesRequest{Limit: 3}); len(got.Airlines) != 3 || got.TotalMatches != 23 || !got.Truncated {
				t.Fatalf("limit = %v", got)
			}
			for _, tc := range []struct {
				req  *bffflightv1.GetAirlineRequest
				want connect.Code
			}{
				{airlineIATAReq("ZZ"), connect.CodeNotFound}, {airlineICAOReq("ZZZ"), connect.CodeNotFound},
				{airlineIATAReq("C"), connect.CodeInvalidArgument}, {airlineIATAReq("CPA"), connect.CodeInvalidArgument},
				{airlineICAOReq("CX"), connect.CodeInvalidArgument}, {&bffflightv1.GetAirlineRequest{}, connect.CodeInvalidArgument},
			} {
				if _, err := getAirline(s, tc.req); connect.CodeOf(err) != tc.want {
					t.Errorf("%v: %v, want %v", tc.req, err, tc.want)
				}
			}
			for _, req := range []*bffflightv1.ListAirlinesRequest{{Limit: -1}, {Query: strings.Repeat("界", 101)}} {
				if _, err := s.airlines.ListAirlines(context.Background(), connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeInvalidArgument {
					t.Fatalf("invalid list: %v", err)
				}
			}
			// Airports keep working next to the airlines.
			if _, err := s.client.GetAirport(context.Background(), connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IataCode{IataCode: "HKG"}})); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Without an airline seed flight still serves airports; the airline methods say "not configured", which is neither
// NOT_FOUND nor an outage, and no readiness probe changes.
func TestFlightWithoutAirlineCatalogIsBackwardCompatible(t *testing.T) {
	s := newAirportStack(t, "h2c", "pilot.golden.json", true)
	if _, err := getAirline(s, airlineIATAReq("CX")); connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "airline catalog is not configured") {
		t.Fatalf("GetAirline: %v", err)
	}
	if _, err := s.airlines.ListAirlines(context.Background(), connect.NewRequest(&bffflightv1.ListAirlinesRequest{})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("ListAirlines: %v", err)
	}
	res, err := s.client.ListAirports(context.Background(), connect.NewRequest(&bffflightv1.ListAirportsRequest{}))
	if err != nil || res.Msg.TotalMatches != 6 {
		t.Fatalf("airports: %v %v", res, err)
	}
	for _, path := range []string{"/readyz", "/readyz/flight"} {
		r, err := s.bff.Client().Get(s.bff.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("%s = %d", path, r.StatusCode)
		}
	}
}

func TestFlightAirlineOutageIsIsolated(t *testing.T) {
	s := newAirportStackFor(t, "h2c", "pilot.golden.json", true, []string{"https://flight.example.com"}, pilotAirlineSeed)
	_ = s.flight.Shutdown()
	s.flightHTTP.Close()
	for _, call := range []func() error{
		func() error { _, err := getAirline(s, airlineIATAReq("CX")); return err },
		func() error {
			_, err := s.airlines.ListAirlines(context.Background(), connect.NewRequest(&bffflightv1.ListAirlinesRequest{}))
			return err
		},
	} {
		if err := call(); connect.CodeOf(err) != connect.CodeUnavailable || strings.Contains(err.Error(), "127.0.0.1") {
			t.Fatalf("outage: %v", err)
		}
	}
	r, err := s.bff.Client().Get(s.bff.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("global /readyz = %d with flight stopped", r.StatusCode)
	}
}

func TestFlightAirlineEntryPolicyAndDisabledRoutes(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "enabled"}[enabled], func(t *testing.T) {
			s := newAirportStackFor(t, "h2c", "pilot.golden.json", enabled, []string{"https://flight.example.com"}, pilotAirlineSeed)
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
			for method, body := range map[string]string{"GetAirline": `{"iataCode":"CX"}`, "ListAirlines": "{}"} {
				want := 200
				if !enabled {
					want = 404
				}
				if res := call("POST", "/api/bff.flight.v1.AirlineService/"+method, body, "application/json", ""); res.StatusCode != want {
					t.Fatalf("%s: %d, want %d", method, res.StatusCode, want)
				}
			}
			if !enabled {
				return
			}
			path := "/api/bff.flight.v1.AirlineService/ListAirlines"
			pre := call("OPTIONS", path, "", "", "https://flight.example.com")
			if pre.StatusCode != 204 || pre.Header.Get("Access-Control-Allow-Origin") != "https://flight.example.com" {
				t.Fatalf("preflight: %d %v", pre.StatusCode, pre.Header)
			}
			if bad := call("POST", path, "{}", "application/json", "https://evil.example.com"); bad.Header.Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("unlisted origin: %d %v", bad.StatusCode, bad.Header)
			}
			for _, tc := range []struct {
				method, path, body, media string
				want                      int
			}{
				{"POST", path, "{}", "application/grpc", 415}, {"POST", path, "{}", "application/grpc-web+proto", 415},
				{"GET", path, "", "application/json", 405},
				{"POST", "/api/bff.flight.v1.AirlineService/Write", "{}", "application/json", 404},
				{"POST", "/api/flight.v1.AirlineService/GetAirline", "{}", "application/json", 404},
				{"POST", path, `{"query":"` + strings.Repeat("a", 5000) + `"}`, "application/json", 429},
			} {
				if res := call(tc.method, tc.path, tc.body, tc.media, ""); res.StatusCode != tc.want {
					t.Errorf("%s %s %s: got %d want %d", tc.method, tc.path, tc.media, res.StatusCode, tc.want)
				}
			}
		})
	}
}
