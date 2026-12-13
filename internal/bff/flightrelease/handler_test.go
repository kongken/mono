package flightrelease_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kongken/mono/internal/bff/config"
	"github.com/kongken/mono/internal/bff/flightrelease"
)

func TestTheHandlerRefusesBeforeTouchingAnyService(t *testing.T) {
	sum := sha256.Sum256([]byte("test-only-token"))
	cfg := config.FlightReleaseConfig{
		Publishers:      []config.FlightPublisher{{ID: "release-bot", TokenSHA256: hex.EncodeToString(sum[:])}},
		AllowedCIDRs:    []string{"192.0.2.0/24"},
		TrustedProxies:  []string{"198.51.100.0/24"},
		ForwardedHeader: "X-Forwarded-For",
	}
	// A nil orchestrator panics on any use: every case below must be refused before it is reached.
	h, err := flightrelease.NewHandler(nil, cfg)
	if err != nil {
		t.Fatal(err)
	}
	do := func(remote string, header map[string]string) int {
		req := httptest.NewRequest(http.MethodPost, flightrelease.Path+"/sync", strings.NewReader(""))
		req.RemoteAddr = remote
		for k, v := range header {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("Cache-Control = %q", cc)
		}
		return rec.Code
	}
	bearer := map[string]string{"Authorization": "Bearer test-only-token"}
	if got := do("203.0.113.9:4000", bearer); got != http.StatusForbidden {
		t.Errorf("outside the allowlist: %d", got)
	}
	// A forwarded header from a peer that is not a trusted proxy is not believed.
	if got := do("203.0.113.9:4000", map[string]string{"Authorization": bearer["Authorization"], "X-Forwarded-For": "192.0.2.5"}); got != http.StatusForbidden {
		t.Errorf("spoofed forwarded header: %d", got)
	}
	// Inside the allowlist, a wrong or missing credential is 401.
	if got := do("192.0.2.5:4000", nil); got != http.StatusUnauthorized {
		t.Errorf("no credential: %d", got)
	}
	if got := do("192.0.2.5:4000", map[string]string{"Authorization": "Bearer test-only-tokem"}); got != http.StatusUnauthorized {
		t.Errorf("wrong credential: %d", got)
	}
	if got := do("192.0.2.5:4000", map[string]string{"Authorization": bearer["Authorization"], "Origin": "https://app.example.com"}); got != http.StatusForbidden {
		t.Errorf("browser request: %d", got)
	}
	// An unknown path is a 404 only after authentication.
	req := httptest.NewRequest(http.MethodGet, flightrelease.Path+"/nothing", nil)
	req.RemoteAddr = "192.0.2.5:4000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unknown path without a credential: %d", rec.Code)
	}
}

func TestAnEmptyAllowlistRefusesEveryone(t *testing.T) {
	sum := sha256.Sum256([]byte("test-only-token"))
	h, err := flightrelease.NewHandler(nil, config.FlightReleaseConfig{Publishers: []config.FlightPublisher{{ID: "release-bot", TokenSHA256: hex.EncodeToString(sum[:])}}})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, flightrelease.Path, nil)
	req.RemoteAddr = "127.0.0.1:1"
	req.Header.Set("Authorization", "Bearer test-only-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("got %d", rec.Code)
	}
}
