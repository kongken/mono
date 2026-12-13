package e2e_test

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// TestFlightBrowserChain drives apps/flight (built for these addresses, with the real generated client) in a
// real Chromium against the real BFF, its signed internal gRPC and flight's local airport catalogue, over HTTPS
// on sibling sub-domains of one reserved test site. There is no account store, usersrv or OzID here and none is
// needed: the browser is anonymous, which is the point. It shows what the mocked-wire specs cannot: the real
// cross-origin CORS exchange of the two airport methods, `credentials: omit` (a Cookie planted for the API host
// is never sent), HKG and VHHH answered by the real catalogue with the same record, the real NOT_FOUND, and the
// real UNAVAILABLE once flight is stopped while the BFF itself stays ready. The airline lookup sample (the
// committed seed) runs through the same chain: list, designator and name search, the real NOT_FOUND, the sample
// notice, the same anonymity, and the real UNAVAILABLE with flight stopped.
//
// It builds the front end, so it takes a while, and needs node with the workspace dependencies and Playwright's
// Chromium: it only runs with FLIGHT_BROWSER_E2E=1. The catalogue is the importer's golden fixture; nothing here
// is a real deployment name, address or credential.
func TestFlightBrowserChain(t *testing.T) {
	if os.Getenv("FLIGHT_BROWSER_E2E") != "1" {
		t.Skip("set FLIGHT_BROWSER_E2E=1 (needs node, the workspace's npm dependencies and Playwright's Chromium)")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	origin := func(label string) string { return fmt.Sprintf("https://%s.%s:%d", label, ozidBrowserSite, port) }
	flightO, apiO := origin("flight"), origin("api")

	stack := newAirportStackFor(t, "h2c", "pilot.golden.json", true, []string{flightO}, pilotAirlineSeed)

	run(t, root, []string{"VITE_API_BASE_URL=" + apiO + "/api"}, "npm", "run", "build", "-w", "@kongken/flight")
	dist := filepath.Join(root, "apps", "flight", "dist")

	bff, err := url.Parse(stack.bff.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(bff) // keeps the browser's Host and Origin
	static := http.FileServer(http.Dir(dist))
	front := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Host {
			case apiO[len("https://"):]:
				proxy.ServeHTTP(w, r)
			case flightO[len("https://"):]:
				w.Header().Set("Cache-Control", "no-store")
				static.ServeHTTP(w, r)
			default:
				http.NotFound(w, r)
			}
		}),
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{throwawayCert(t)}},
	}
	go func() { _ = front.ServeTLS(ln, "", "") }()
	t.Cleanup(func() { _ = front.Close() })

	stackJSON, _ := json.Marshal(map[string]any{"flight": flightO, "api": apiO})
	playwright := func(env []string, args ...string) {
		base := []string{"playwright", "test", "-c", "apps/flight/playwright.real.config.ts"}
		run(t, root, append([]string{"FLIGHT_REAL_STACK=" + string(stackJSON)}, env...), "npx", append(base, args...)...)
	}

	// Part one: flight is up. Both viewports.
	playwright(nil, "--grep-invert", "flight stopped")

	// Part two: flight is stopped. The BFF stays ready and the page says the service is unavailable.
	if err := stack.flight.Shutdown(); err != nil {
		t.Fatal(err)
	}
	res, err := stack.bff.Client().Get(stack.bff.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("the BFF's /readyz is %d with flight stopped: %s", res.StatusCode, body)
	}
	playwright(nil, "--grep", "flight stopped")
}
