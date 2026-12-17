package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kongken/mono/internal/platform/testkit"
)

// These tests start the real binary the way an operator does (Butterfly reads
// the config file and serves HTTP on $PORT), instead of calling the handlers.

func buildFlight(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "flight")
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// start launches the binary with a config pointing at catalog and returns the
// process, its HTTP port and a channel that reports how it exited.
func start(t *testing.T, bin, catalog string, catalogSettings ...string) (*exec.Cmd, int, <-chan error) {
	t.Helper()
	keys := testkit.NewKeys(t)
	dir := t.TempDir()
	cfg := fmt.Sprintf(`catalog:
  path: %s
%sgrpc:
  listen: 127.0.0.1:0
  transport: h2c
internal_auth:
  issuer: tripmap-bff
  audience: flight
  trusted_keys:
    - kid: k1
      public_key_file: %s
`, catalog, strings.Join(catalogSettings, ""), keys.PublicFile)
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), "BUTTERFLY_CONFIG_TYPE=file", "BUTTERFLY_CONFIG_FILE_PATH="+cfgPath, fmt.Sprintf("PORT=%d", port))
	var logs strings.Builder
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
		}
		if t.Failed() {
			t.Logf("flight output:\n%s", logs.String())
		}
	})
	return cmd, port, exited
}

func get(port int, path string) (int, string, error) {
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), nil
}

func TestBinaryStartsReadyWithAValidCatalog(t *testing.T) {
	bin := buildFlight(t)
	catalog, err := filepath.Abs("../../internal/flight/catalog/testdata/pilot.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	_, port, exited := start(t, bin, catalog)

	deadline := time.Now().Add(30 * time.Second)
	for {
		select {
		case err := <-exited:
			t.Fatalf("the service exited early: %v", err)
		default:
		}
		code, body, err := get(port, "/readyz")
		if err == nil && code == http.StatusOK {
			if !strings.Contains(body, `"ready":true`) || !strings.Contains(body, "airport_catalog") {
				t.Fatalf("/readyz body = %s", body)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the service never became ready (last: %d %v)", code, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if code, _, err := get(port, "/ping"); err != nil || code != http.StatusOK {
		t.Fatalf("/ping = %d %v", code, err)
	}
	for _, path := range []string{"/airports", "/api/airports", "/api/airports/HKG"} {
		if code, _, err := get(port, path); err != nil || code != http.StatusNotFound {
			t.Errorf("%s = %d %v, want 404", path, code, err)
		}
	}
}

func TestBinaryRefusesToStartWithoutAValidCatalog(t *testing.T) {
	bin := buildFlight(t)
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"schema_version":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, catalog := range map[string]string{"missing file": filepath.Join(dir, "missing.json"), "invalid file": bad} {
		_, port, exited := start(t, bin, catalog)
		select {
		case err := <-exited:
			if err == nil {
				t.Errorf("%s: the service exited successfully", name)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: the service kept running", name)
		}
		if code, _, err := get(port, "/readyz"); err == nil {
			t.Errorf("%s: something answers on the HTTP port (%d) although startup failed", name, code)
		}
	}
}

// A managed service starts without a snapshot so that the release identity can deliver the first one:
// it listens, but it is not ready and answers nothing.
func TestBinaryManagedModeStartsNotReadyWithoutASnapshot(t *testing.T) {
	bin := buildFlight(t)
	missing := filepath.Join(t.TempDir(), "airports.json")
	_, port, exited := start(t, bin, missing, "  mode: managed\n")
	deadline := time.Now().Add(30 * time.Second)
	for {
		select {
		case err := <-exited:
			t.Fatalf("a managed service must stay up without a snapshot: %v", err)
		default:
		}
		code, body, err := get(port, "/readyz")
		if err == nil {
			if code != http.StatusServiceUnavailable || !strings.Contains(body, `"ready":false`) {
				t.Fatalf("/readyz = %d %s", code, body)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the service never answered: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
