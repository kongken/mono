package e2e_test

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/bff/app"
	bffconfig "github.com/kongken/mono/internal/bff/config"
	"github.com/kongken/mono/internal/bff/gateway"
	"github.com/kongken/mono/internal/platform/grpcx"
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
	"gopkg.in/yaml.v3"
)

// TestFlightPreviewAcceptance is the repeatable acceptance run for the airport-lookup preview
// (docs/flight/preview.md). Unlike TestFlightBrowserChain it uses
//
//   - the REAL open airport catalogue: the file scripts/flight-preview-catalog.sh writes from the official
//     OurAirports airports.csv (FLIGHT_PREVIEW_CATALOG), never the importer's synthetic fixture;
//   - the REAL `flight` binary as its own process, started from deploy/flight/config.flight.preview.example.yaml
//     (TLS gRPC, the catalogue as a read-only file) and the real BFF on the preview's BFF overlay values
//     (deploy/flight/config.bff.flight-preview.example.yaml: the exact preview origin, tls, server_name);
//   - the reserved example names of the shipped examples themselves (https://flight.example.com for the page,
//     https://api.example.com/api for the BFF) in a real Chromium: only the host names are mapped to the local
//     HTTPS front, so no real name, DNS entry or network is involved.
//
// It does not use Nginx or Caddy (a Go HTTPS front stands in for the gateway; the gateway scenario is
// TestGatewayDomainSets and does not cover flight) and it does not prove any deployment. It needs node with the
// workspace dependencies and Playwright's Chromium, so it only runs with FLIGHT_PREVIEW_E2E=1.
func TestFlightPreviewAcceptance(t *testing.T) {
	if os.Getenv("FLIGHT_PREVIEW_E2E") != "1" {
		t.Skip("set FLIGHT_PREVIEW_E2E=1 and FLIGHT_PREVIEW_CATALOG=<airports.pilot.json> (see scripts/flight-preview-acceptance.sh)")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	catalogPath := os.Getenv("FLIGHT_PREVIEW_CATALOG")
	if catalogPath == "" {
		t.Fatal("FLIGHT_PREVIEW_CATALOG is required: generate it with scripts/flight-preview-catalog.sh")
	}
	catalogBytes, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	cat := readRealCatalog(t, catalogBytes)

	// The addresses are the ones the shipped examples name, not ones this test makes up.
	var overlay bffconfig.Config
	mustYAML(t, filepath.Join(root, "deploy/flight/config.bff.flight-preview.example.yaml"), &overlay)
	if len(overlay.CORSAllowedOrigins) != 1 {
		t.Fatalf("the BFF overlay must name exactly one preview origin: %v", overlay.CORSAllowedOrigins)
	}
	webO := overlay.CORSAllowedOrigins[0]
	var compose composeBuild
	mustYAML(t, filepath.Join(root, "deploy/flight/compose.preview.example.yaml"), &compose)
	apiBase := compose.Services.FlightWeb.Build.Args["VITE_API_BASE_URL"]
	apiURL, err := url.Parse(apiBase)
	if err != nil || apiURL.Scheme != "https" || apiURL.Port() != "" || strings.TrimPrefix(apiURL.Path, "/") != "api" {
		t.Fatalf("the compose overlay's VITE_API_BASE_URL %q is not an https origin plus /api", apiBase)
	}
	apiO := apiURL.Scheme + "://" + apiURL.Host
	const otherO = "https://other.example.com" // a page origin the BFF does not list
	for _, o := range []string{webO, apiO, otherO} {
		if !strings.HasSuffix(strings.TrimPrefix(o, "https://"), ".example.com") {
			t.Fatalf("%q is not a reserved example name", o)
		}
	}

	// flight: the real binary, the catalogue as a read-only file, TLS gRPC, the BFF's key as the only trusted caller.
	// Two certificate authorities, as in a real stack: the one that already signs the BFF's existing TLS upstreams
	// (here tripmap) and one that signs flight. The BFF has a single trust pool for all of its TLS upstreams
	// (grpc.ca_file), so enabling flight means a bundle that keeps the existing roots (docs/flight/preview.md).
	keys, existingCA, flightCA := testkit.NewKeys(t), testkit.NewCA(t), testkit.NewCA(t)
	bundle := filepath.Join(t.TempDir(), "ca-bundle.pem")
	if err := os.WriteFile(bundle, append(mustRead(t, existingCA.CAFile), mustRead(t, flightCA.CAFile)...), 0o644); err != nil {
		t.Fatal(err)
	}
	fp := newFlightProcess(t, root, catalogBytes, keys, flightCA)
	fp.start(t)
	fp.requireReady(t)

	trip := &airportTripmap{}
	bff := newPreviewBFF(t, keys, existingCA, bundle, trip, fp, webO, true)

	// The page, built for the BFF's canonical absolute address, behind one HTTPS front (the stand-in gateway).
	run(t, root, []string{"VITE_API_BASE_URL=" + apiBase}, "npm", "run", "build", "-w", "@kongken/flight")
	dist := filepath.Join(root, "apps", "flight", "dist")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	bffURL, _ := url.Parse(bff.URL)
	proxy := httputil.NewSingleHostReverseProxy(bffURL) // keeps the browser's Host and Origin
	static := http.FileServer(http.Dir(dist))
	front := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch "https://" + r.Host {
			case apiO:
				proxy.ServeHTTP(w, r)
			case webO, otherO:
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

	t.Run("origin policy: only the named preview origin is admitted", func(t *testing.T) {
		path := "/api/bff.flight.v1.AirportService/GetAirport"
		call := func(method, origin string) *http.Response {
			req, _ := http.NewRequest(method, bff.URL+path, strings.NewReader(`{"iataCode":"HKG"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Connect-Protocol-Version", "1")
			req.Header.Set("Origin", origin)
			if method == http.MethodOptions {
				req.Header.Set("Access-Control-Request-Method", "POST")
				req.Header.Set("Access-Control-Request-Headers", "content-type,connect-protocol-version")
			}
			res, err := bff.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			return res
		}
		for _, method := range []string{http.MethodOptions, http.MethodPost} {
			if got := call(method, webO).Header.Get("Access-Control-Allow-Origin"); got != webO {
				t.Errorf("%s from the preview origin: Access-Control-Allow-Origin %q, want %q", method, got, webO)
			}
			for _, origin := range []string{
				otherO, apiO, "https://example.com", "https://evil.example.com", "http://flight.example.com",
				"https://flight.example.com:8443", "https://flight.example.com.evil.test", "https://xflight.example.com",
				"https://FLIGHT.example.com.", "null", "*",
			} {
				if got := call(method, origin).Header.Get("Access-Control-Allow-Origin"); got != "" {
					t.Errorf("%s from %q is granted CORS (%q)", method, origin, got)
				}
			}
		}
	})

	t.Run("the BFF serves the recorded provenance of the open data, and HKG and VHHH are one record", func(t *testing.T) {
		client := bffflightv1connect.NewAirportServiceClient(bff.Client(), bff.URL+"/api")
		byIATA, err := client.GetAirport(context.Background(), connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IataCode{IataCode: "HKG"}}))
		if err != nil {
			t.Fatal(err)
		}
		byICAO, err := client.GetAirport(context.Background(), connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IcaoCode{IcaoCode: "VHHH"}}))
		if err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(byIATA.Msg, byICAO.Msg) {
			t.Fatalf("HKG and VHHH differ: %v %v", byIATA.Msg, byICAO.Msg)
		}
		info, a := byIATA.Msg.Catalog, byIATA.Msg.Airport
		if info.GetSourceName() != "OurAirports" || info.GetLicense() != cat.Source.License || info.GetInputSha256() != cat.Source.InputSHA256 || info.GetRetrievedAt() != *cat.Source.RetrievedAt {
			t.Errorf("catalogue provenance: %v", info)
		}
		if (info.SnapshotDate == nil) != (cat.Source.SnapshotDate == nil) || (info.SourceVersion == nil) != (cat.Source.Version == nil) {
			t.Errorf("an unknown snapshot date or version must stay unknown: %v", info)
		}
		if a.GetName() != cat.hkg.Name || a.GetTimezone() != "Asia/Hong_Kong" || a.GetLatitudeDeg() != cat.hkg.Latitude || info.GetAirportCount() != 6 {
			t.Errorf("airport: %v", a)
		}
	})

	stackJSON, _ := json.Marshal(map[string]any{"web": webO, "api": apiO, "other": otherO, "catalog": cat.forSpec()})
	playwright := func(args ...string) {
		base := []string{"playwright", "test", "-c", "apps/flight/playwright.preview.config.ts"}
		env := []string{
			"FLIGHT_PREVIEW_STACK=" + string(stackJSON),
			fmt.Sprintf("FLIGHT_PREVIEW_PORT=%d", port),
		}
		run(t, root, env, "npx", append(base, args...)...)
	}

	// Part one: flight is up. Both viewports.
	playwright("--grep-invert", "flight stopped")

	// Part two: flight is stopped. The BFF and the existing product stay ready; only the lookup says unavailable.
	fp.stop(t)
	previewReadiness(t, bff, 200, 503)
	other := bfftripmapv1connect.NewStatusServiceClient(bff.Client(), bff.URL+"/api")
	if _, err := other.GetStatus(context.Background(), connect.NewRequest(&bfftripmapv1.GetStatusRequest{})); err != nil {
		t.Fatalf("the existing product with flight stopped: %v", err)
	}
	playwright("--grep", "flight stopped")

	// Part three: the runbook's recovery drills (docs/flight/preview.md).
	t.Run("a bad replacement catalogue never becomes ready and the BFF stays up", func(t *testing.T) {
		fp.replaceCatalog(t, []byte(`{"schema_version":1}`))
		if exited := fp.startExpectingExit(t); !exited {
			t.Fatal("flight must refuse to start with an invalid catalogue file")
		}
		previewReadiness(t, bff, 200, 503)
	})
	t.Run("restoring the previous verified file and restarting brings the same airport back", func(t *testing.T) {
		fp.replaceCatalog(t, catalogBytes)
		fp.start(t)
		fp.requireReady(t)
		deadline := time.Now().Add(30 * time.Second)
		for {
			res, err := bff.Client().Get(bff.URL + "/readyz/flight")
			if err == nil {
				_ = res.Body.Close()
				if res.StatusCode == 200 {
					break
				}
			}
			if time.Now().After(deadline) {
				t.Fatal("/readyz/flight did not recover after flight was restarted")
			}
			time.Sleep(200 * time.Millisecond)
		}
		client := bffflightv1connect.NewAirportServiceClient(bff.Client(), bff.URL+"/api")
		a, err := client.GetAirport(context.Background(), connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IataCode{IataCode: "HKG"}}))
		if err != nil {
			t.Fatal(err)
		}
		b, err := client.GetAirport(context.Background(), connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IcaoCode{IcaoCode: "VHHH"}}))
		if err != nil || !proto.Equal(a.Msg, b.Msg) || a.Msg.Airport.Name != cat.hkg.Name || a.Msg.Catalog.GetInputSha256() != cat.Source.InputSHA256 {
			t.Fatalf("restored lookup: %v %v", b, err)
		}
	})
	t.Run("a trust pool with only flight's CA would cut the existing TLS upstream off (why the bundle keeps the old roots)", func(t *testing.T) {
		only := newPreviewBFF(t, keys, existingCA, flightCA.CAFile, trip, fp, webO, true)
		other := bfftripmapv1connect.NewStatusServiceClient(only.Client(), only.URL+"/api")
		if _, err := other.GetStatus(context.Background(), connect.NewRequest(&bfftripmapv1.GetStatusRequest{})); err == nil {
			t.Fatal("the existing TLS upstream must fail when its CA is no longer trusted")
		}
		res, err := only.Client().Get(only.URL + "/readyz")
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode == http.StatusOK {
			t.Fatal("global readiness must report the existing upstream as down, not hide it")
		}
	})
	t.Run("rollback by disabling the flight upstream keeps the existing product", func(t *testing.T) {
		// Back to the configuration as it was before the preview: the existing CA file, no flight.
		off := newPreviewBFF(t, keys, existingCA, existingCA.CAFile, trip, fp, webO, false)
		for _, method := range []string{"GetAirport", "ListAirports"} {
			res, err := off.Client().Post(off.URL+"/api/bff.flight.v1.AirportService/"+method, "application/json", strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode != http.StatusNotFound {
				t.Errorf("%s with flight disabled: %d, want 404", method, res.StatusCode)
			}
		}
		res, err := off.Client().Get(off.URL + "/readyz/flight")
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("/readyz/flight with flight disabled: %d, want 404", res.StatusCode)
		}
		res, err = off.Client().Get(off.URL + "/readyz")
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Errorf("/readyz with flight disabled: %d, want 200", res.StatusCode)
		}
		offOther := bfftripmapv1connect.NewStatusServiceClient(off.Client(), off.URL+"/api")
		if _, err := offOther.GetStatus(context.Background(), connect.NewRequest(&bfftripmapv1.GetStatusRequest{})); err != nil {
			t.Errorf("the existing product with flight disabled: %v", err)
		}
	})
}

// ---- the catalogue ----------------------------------------------------------------------------------------------

type realCatalog struct {
	Source struct {
		Name         string  `json:"name"`
		License      string  `json:"license"`
		Version      *string `json:"version"`
		SnapshotDate *string `json:"snapshot_date"`
		RetrievedAt  *string `json:"retrieved_at"`
		InputSHA256  string  `json:"input_sha256"`
	} `json:"source"`
	Airports []previewAirport `json:"airports"`
	hkg      previewAirport
}

type previewAirport struct {
	SourceID    string  `json:"source_id"`
	IATA        string  `json:"iata_code"`
	ICAO        string  `json:"icao_code"`
	Name        string  `json:"name"`
	ServiceCity string  `json:"service_city"`
	Country     string  `json:"country_code"`
	Latitude    float64 `json:"latitude_deg"`
	Longitude   float64 `json:"longitude_deg"`
	Timezone    string  `json:"timezone"`
}

// readRealCatalog refuses anything that is not the importer's output for the real OurAirports file.
func readRealCatalog(t *testing.T, raw []byte) *realCatalog {
	t.Helper()
	var c realCatalog
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatalf("the catalogue is not JSON: %v", err)
	}
	if c.Source.Name != "OurAirports" || len(c.Source.InputSHA256) != 64 || c.Source.RetrievedAt == nil {
		t.Fatalf("not an OurAirports import with a recorded digest and retrieval date: %+v", c.Source)
	}
	if c.Source.Version != nil && strings.HasPrefix(*c.Source.Version, "fixture") {
		t.Fatalf("this is the importer's synthetic fixture (version %q), not the open airport data", *c.Source.Version)
	}
	if len(c.Airports) != 6 {
		t.Fatalf("the preview catalogue holds the six pilot airports, got %d", len(c.Airports))
	}
	for _, a := range c.Airports {
		if a.IATA == "HKG" {
			c.hkg = a
		}
	}
	if c.hkg.ICAO != "VHHH" || c.hkg.Timezone != "Asia/Hong_Kong" || c.hkg.Name == "" {
		t.Fatalf("HKG is not the Hong Kong airport the pilot expects: %+v", c.hkg)
	}
	return &c
}

func (c *realCatalog) forSpec() map[string]any {
	str := func(p *string) any {
		if p == nil {
			return nil
		}
		return *p
	}
	var codes []string
	for _, a := range c.Airports {
		codes = append(codes, a.IATA)
	}
	return map[string]any{
		"license": c.Source.License, "version": str(c.Source.Version), "snapshotDate": str(c.Source.SnapshotDate),
		"retrievedAt": str(c.Source.RetrievedAt), "sha256": c.Source.InputSHA256, "codes": codes, "hkg": c.hkg,
	}
}

type composeBuild struct {
	Services struct {
		FlightWeb struct {
			Build struct {
				Args map[string]string `yaml:"args"`
			} `yaml:"build"`
		} `yaml:"flight-web"`
	} `yaml:"services"`
}

func mustRead(t *testing.T, file string) []byte {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustYAML(t *testing.T, file string, out any) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, out); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
}

// ---- the flight process -----------------------------------------------------------------------------------------

type flightProcess struct {
	root, bin, dir, catalog, config string
	httpPort, grpcPort              int
	cmd                             *exec.Cmd
	exited                          chan error
	logs                            *strings.Builder
}

// newFlightProcess builds the real binary and writes its configuration from the shipped preview example: the only
// edits are the mount points and the listen address, and each must be present in the example, so a change of the
// example cannot silently stop being what is tested.
func newFlightProcess(t *testing.T, root string, catalog []byte, keys testkit.Keys, ca *testkit.CA) *flightProcess {
	t.Helper()
	dir := t.TempDir()
	p := &flightProcess{root: root, bin: filepath.Join(dir, "flight"), dir: dir}
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", p.bin, filepath.Join(root, "cmd/flight")).CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/flight: %v\n%s", err, out)
	}
	cert := ca.Issue(t, "flight") // the BFF overlay's grpc.services.flight.server_name
	p.httpPort, p.grpcPort = freeTCPPort(t), freeTCPPort(t)

	catalogDir := filepath.Join(dir, "catalog")
	if err := os.Mkdir(catalogDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p.catalog = filepath.Join(catalogDir, "airports.pilot.json")
	p.replaceCatalog(t, catalog)
	t.Cleanup(func() { _ = os.Chmod(catalogDir, 0o755) }) // runs before t.TempDir's removal

	raw, err := os.ReadFile(filepath.Join(root, "deploy/flight/config.flight.preview.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(raw)
	for from, to := range map[string]string{
		"/catalog/airports.pilot.json": p.catalog,
		"0.0.0.0:18093":                fmt.Sprintf("127.0.0.1:%d", p.grpcPort),
		"/secrets/flight.pem":          cert.CertFile,
		"/secrets/flight.key":          cert.KeyFile,
		"/secrets/bff.pub":             keys.PublicFile,
	} {
		if !strings.Contains(cfg, from) {
			t.Fatalf("the preview example no longer contains %q", from)
		}
		cfg = strings.ReplaceAll(cfg, from, to)
	}
	p.config = filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p.config, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.kill()
		if t.Failed() && p.logs != nil {
			t.Logf("flight output:\n%s", p.logs.String())
		}
	})
	return p
}

// replaceCatalog swaps the file the way an operator does: a new read-only file renamed over the old one.
func (p *flightProcess) replaceCatalog(t *testing.T, content []byte) {
	t.Helper()
	dir := filepath.Dir(p.catalog)
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := p.catalog + ".new"
	if err := os.WriteFile(tmp, content, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p.catalog); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil { // read-only: the service has no reason to write here
		t.Fatal(err)
	}
}

func (p *flightProcess) launch(t *testing.T) {
	t.Helper()
	p.kill()
	p.logs = &strings.Builder{}
	cmd := exec.Command(p.bin)
	cmd.Env = append(os.Environ(), "BUTTERFLY_CONFIG_TYPE=file", "BUTTERFLY_CONFIG_FILE_PATH="+p.config, fmt.Sprintf("PORT=%d", p.httpPort))
	cmd.Stdout, cmd.Stderr = p.logs, p.logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p.cmd, p.exited = cmd, make(chan error, 1)
	go func(c *exec.Cmd, ch chan error) { ch <- c.Wait() }(cmd, p.exited)
}

func (p *flightProcess) start(t *testing.T) { t.Helper(); p.launch(t) }

func (p *flightProcess) kill() {
	if p.cmd == nil {
		return
	}
	_ = p.cmd.Process.Signal(syscall.SIGKILL)
	select {
	case <-p.exited:
	case <-time.After(5 * time.Second):
	}
	p.cmd = nil
}

func (p *flightProcess) stop(t *testing.T) {
	t.Helper()
	if p.cmd == nil {
		t.Fatal("flight is not running")
	}
	p.kill()
}

// requireReady waits for flight's own /readyz (the independent probe an orchestrator would use).
func (p *flightProcess) requireReady(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		select {
		case err := <-p.exited:
			t.Fatalf("flight exited before it was ready: %v\n%s", err, p.logs.String())
		default:
		}
		res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/readyz", p.httpPort))
		if err == nil {
			body, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK && strings.Contains(string(body), `"ready":true`) {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("flight never became ready\n%s", p.logs.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// startExpectingExit starts the process and reports whether it exited non-zero without ever answering /readyz.
func (p *flightProcess) startExpectingExit(t *testing.T) bool {
	t.Helper()
	p.launch(t)
	select {
	case err := <-p.exited:
		p.cmd = nil
		if err == nil {
			return false
		}
		// It must have refused because of the catalogue, not for some other reason.
		if !strings.Contains(p.logs.String(), "panic: airport catalog is not valid") {
			t.Fatalf("flight exited, but not because of the catalogue:\n%s", p.logs.String())
		}
		t.Logf("flight refused the bad catalogue: %v", err)
		res, herr := http.Get(fmt.Sprintf("http://127.0.0.1:%d/readyz", p.httpPort))
		if herr == nil {
			_ = res.Body.Close()
			t.Fatalf("an exited flight still answers /readyz: %d", res.StatusCode)
		}
		return true
	case <-time.After(60 * time.Second):
		return false
	}
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// ---- the BFF ----------------------------------------------------------------------------------------------------

// newPreviewBFF is the real BFF handler set with one existing product (a signed tripmap status stub) and, when
// withFlight is set, the preview overlay's flight settings: its HTTP probe upstream, a TLS gRPC service verified by
// server_name, the key id the flight example trusts, and the exact preview origin as the only CORS origin.
func newPreviewBFF(t *testing.T, keys testkit.Keys, tripCA *testkit.CA, caFile string, trip *airportTripmap, fp *flightProcess, origin string, withFlight bool) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	if trip.srv == nil {
		verifier := &servicetoken.Verifier{Issuer: "tripmap-bff", Audience: "tripmap", Keys: map[string]ed25519.PublicKey{"bff-1": keys.Private.Public().(ed25519.PublicKey)}}
		// The existing product is a TLS upstream signed by the existing CA, so that a trust pool that loses it is visible.
		cert := tripCA.Issue(t)
		srv, err := grpcx.Start(grpcx.ServerConfig{Transport: "tls", Listen: "127.0.0.1:0", CertFile: cert.CertFile, KeyFile: cert.KeyFile}, func(r grpc.ServiceRegistrar) { tripmapv1.RegisterSystemServiceServer(r, trip) }, []grpc.UnaryServerInterceptor{rpcauth.UnaryServerInterceptor(verifier)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { srv.Shutdown(time.Second) })
		trip.srv = srv
	}
	tripHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	t.Cleanup(tripHTTP.Close)
	cfg := &bffconfig.Config{
		Upstreams:          map[string]string{"tripmap": tripHTTP.URL},
		CORSAllowedOrigins: []string{origin},
		InternalAuth:       bffconfig.InternalAuth{Issuer: "tripmap-bff", KID: "bff-1", PrivateKeyFile: keys.PrivateFile},
		GRPC:               bffconfig.GRPCConfig{CAFile: caFile, Services: map[string]bffconfig.GRPCService{"tripmap": {Address: trip.srv.Addr(), Transport: "tls"}}},
	}
	services := []gateway.Service{{Name: "tripmap", GRPC: true}, {Name: "flight", GRPC: true, Optional: true}}
	if withFlight {
		cfg.Upstreams["flight"] = fmt.Sprintf("http://127.0.0.1:%d", fp.httpPort)
		cfg.GRPC.Services["flight"] = bffconfig.GRPCService{Address: fmt.Sprintf("127.0.0.1:%d", fp.grpcPort), Transport: "tls", ServerName: "flight"}
	}
	h := app.New(cfg)
	h.SetServices(services)
	if err := h.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Shutdown() })
	router := gin.New()
	h.Routes(router)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv
}

// previewReadiness checks the BFF's global /readyz and its separate /readyz/flight.
func previewReadiness(t *testing.T, bff *httptest.Server, wantGlobal, wantFlight int) {
	t.Helper()
	for path, want := range map[string]int{"/readyz": wantGlobal, "/readyz/flight": wantFlight} {
		res, err := bff.Client().Get(bff.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("BFF %s is %d, want %d", path, res.StatusCode, want)
		}
	}
}
