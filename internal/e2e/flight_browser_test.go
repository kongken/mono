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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kongken/mono/internal/flight/airportdir/airportdirtest"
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
// The global airport directory is found at run time (there is no build switch), so the SAME production build of the
// front end is driven through every backend state: a version directory the real importer wrote (ready), no directory
// configured, a damaged version, an older BFF that has no directory method, a connection that fails and a probe that
// never answers. The front (a Go stand-in for the gateway) switches which real BFF answers the API origin through a
// control address the specs open, so nothing is rebuilt or reconfigured in the page between states. The ready state
// covers the default and all-types scopes, paging to the end, candidates for a shared code, closed and code-less
// records, detail by source id, the real NOT_FOUND, a tampered page token answered by the real service as an expired
// token, and the real UNAVAILABLE once flight is stopped.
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

	dirAll, dirPassenger := airportdirtest.StandardCounts()
	// The ready backend: a version the importer wrote. The others are the same stack with no directory, and with a
	// version whose bytes were changed after the importer wrote it (the service refuses it as UNAVAILABLE).
	stack := newAirportStackDirectory(t, "h2c", "pilot.golden.json", true, []string{flightO}, airportdirtest.Write(t, airportdirtest.Standard()), pilotAirlineSeed)
	plain := newAirportStackFor(t, "h2c", "pilot.golden.json", true, []string{flightO}, pilotAirlineSeed)
	damaged := airportdirtest.Files(t, airportdirtest.Standard())
	damaged["airports.ndjson"] = append([]byte("x"), damaged["airports.ndjson"][1:]...)
	broken := newAirportStackDirectory(t, "h2c", "pilot.golden.json", true, []string{flightO}, airportdirtest.WriteFiles(t, damaged), pilotAirlineSeed)

	// One production build: only the BFF address is set. No directory variable exists.
	run(t, root, []string{"VITE_API_BASE_URL=" + apiO + "/api"}, "npm", "run", "build", "-w", "@kongken/flight")
	dist := filepath.Join(root, "apps", "flight", "dist")

	proxyTo := func(s *airportStack) *httputil.ReverseProxy {
		u, err := url.Parse(s.bff.URL)
		if err != nil {
			t.Fatal(err)
		}
		return httputil.NewSingleHostReverseProxy(u) // keeps the browser's Host and Origin
	}
	readyProxy, plainProxy, brokenProxy := proxyTo(stack), proxyTo(plain), proxyTo(broken)
	// An older BFF has no AirportDirectoryService: the same real BFF answers its own 404 (with its own CORS headers)
	// for an address it does not serve.
	oldProxy := proxyTo(plain)
	oldDirector := oldProxy.Director
	oldProxy.Director = func(r *http.Request) {
		oldDirector(r)
		r.URL.Path = strings.Replace(r.URL.Path, "AirportDirectoryService/", "AirportDirectoryServiceRemoved/", 1)
	}
	var mode atomic.Value
	mode.Store("ready")
	static := http.FileServer(http.Dir(dist))
	front := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Host {
			case apiO[len("https://"):]:
				if r.URL.Path == "/__e2e/mode" { // the specs open this address to switch the backend state
					mode.Store(r.URL.Query().Get("m"))
					w.Header().Set("Cache-Control", "no-store")
					_, _ = io.WriteString(w, "mode "+mode.Load().(string))
					return
				}
				m := mode.Load().(string)
				isDirectory := strings.Contains(r.URL.Path, "AirportDirectoryService/")
				switch {
				case m == "notconfigured":
					plainProxy.ServeHTTP(w, r)
				case m == "unavailable":
					brokenProxy.ServeHTTP(w, r)
				case m == "old" && isDirectory:
					oldProxy.ServeHTTP(w, r)
				case m == "old":
					plainProxy.ServeHTTP(w, r)
				case m == "network" && isDirectory && r.Method != http.MethodOptions:
					panic(http.ErrAbortHandler) // the connection is reset: a network failure in the browser
				case m == "stall" && isDirectory && r.Method != http.MethodOptions:
					select { // never answers, until the browser gives up
					case <-r.Context().Done():
					case <-time.After(20 * time.Second):
					}
				default:
					readyProxy.ServeHTTP(w, r)
				}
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

	stackJSON, _ := json.Marshal(map[string]any{"flight": flightO, "api": apiO, "directoryAll": dirAll, "directoryPassenger": dirPassenger})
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
