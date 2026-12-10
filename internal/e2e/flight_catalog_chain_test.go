package e2e_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/platform/health"
	bffflightv1 "github.com/kongken/mono/pkg/proto/bff/flight/v1"
	"github.com/kongken/mono/pkg/proto/bff/flight/v1/bffflightv1connect"
	bfftripmapv1 "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
)

// Complements the store-free real catalog chain in flight_catalog_public_test: production route
// table, Redis rate limiter and a signed-in product request across a flight outage.
func TestChainFlightOutageKeepsSignedInProductsAvailable(t *testing.T) {
	for _, transport := range []string{"tls", "h2c"} {
		t.Run(transport, func(t *testing.T) {
			h := NewChainHarness(t, ChainFlight{}, ChainTransport(transport))
			browser := h.FreshBrowser()
			client := bffflightv1connect.NewAirportServiceClient(browser.HTTP, h.BFFURL+"/api")
			req := func() *connect.Request[bffflightv1.GetAirportRequest] {
				return connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IataCode{IataCode: "HKG"}})
			}
			// There has been no sign-in and no CSRF request.
			if _, err := client.GetAirport(context.Background(), req()); err != nil {
				t.Fatal(err)
			}
			if _, err := browser.Register(context.Background(), "flight-isolation", "password-123", "Airport reader"); err != nil {
				t.Fatal(err)
			}
			check := func(wantFlight bool) {
				t.Helper()
				res, err := browser.HTTP.Get(h.BFFURL + "/readyz")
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
				if res.StatusCode != http.StatusOK || !body.Ready {
					t.Fatalf("readiness: %d %+v", res.StatusCode, body)
				}
				productRes, err := browser.HTTP.Get(h.BFFURL + "/readyz/flight")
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
				if product.Ready != wantFlight || (productRes.StatusCode == 200) != wantFlight || len(product.Dependencies) != 2 {
					t.Fatalf("flight health: %d %+v", productRes.StatusCode, product)
				}
				for _, st := range product.Dependencies {
					if st.Ready != wantFlight {
						t.Fatalf("flight health: %+v", product.Dependencies)
					}
				}
				if _, err := browser.Foot.GetFootprints(context.Background(), connect.NewRequest(&bfftripmapv1.GetFootprintsRequest{})); err != nil {
					t.Fatalf("signed-in product read: %v", err)
				}
			}
			check(true)
			_ = h.Flight.Shutdown()
			h.FlightHTTP.Close()
			if _, err := client.GetAirport(context.Background(), req()); connect.CodeOf(err) != connect.CodeUnavailable {
				t.Fatalf("flight outage: %v", err)
			}
			check(false)
		})
	}
}
