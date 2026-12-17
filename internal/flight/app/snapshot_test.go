package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/flight/app"
	"github.com/kongken/mono/internal/flight/config"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/platform/servicetoken"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
)

type managed struct {
	*stack
	path string
	snap flightv1.CatalogSnapshotServiceClient
}

func releaseCtx() context.Context {
	return rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: "release:platform-release", Roles: []string{rpcauth.ReleaseRole}})
}

func fixtureBytes(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(pilotFixture)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func variantBytes(t *testing.T, tag string) []byte {
	t.Helper()
	out := bytes.Replace(fixtureBytes(t), []byte(`"version": "fixture-1"`), []byte(`"version": "`+tag+`"`), 1)
	if bytes.Equal(out, fixtureBytes(t)) {
		t.Fatal("fixture lost its version")
	}
	return out
}

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// startManaged boots flight in managed mode over path, with signed unary and stream clients.
func startManaged(t *testing.T, path string, mutate func(*config.AppConfig)) *managed {
	t.Helper()
	cfg, keys := newConfig(t, path)
	cfg.Catalog.Mode = config.ModeManaged
	if mutate != nil {
		mutate(cfg)
	}
	h := app.New(cfg)
	if err := h.Bootstrap(context.Background()); err != nil {
		t.Fatalf("a managed service must start: %v", err)
	}
	t.Cleanup(func() { _ = h.Shutdown() })
	signer := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: keys.Private}
	conn := dial(t, h.GRPCAddr(), grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(signer, "flight")),
		grpc.WithStreamInterceptor(rpcauth.StreamClientInterceptor(signer, "flight")))
	return &managed{stack: &stack{h: h, keys: keys, conn: conn, airport: flightv1.NewAirportServiceClient(conn), system: flightv1.NewSystemServiceClient(conn)},
		path: path, snap: flightv1.NewCatalogSnapshotServiceClient(conn)}
}

func (m *managed) load(ctx context.Context, data []byte, size int64, digest, id string) (*flightv1.LoadCatalogSnapshotResponse, error) {
	stream, err := m.snap.LoadCatalogSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	hdr := &flightv1.SnapshotHeader{VersionId: id, Sequence: 1, SizeBytes: size, Sha256: digest}
	if err = stream.Send(&flightv1.LoadCatalogSnapshotRequest{Payload: &flightv1.LoadCatalogSnapshotRequest_Header{Header: hdr}}); err != nil {
		return stream.CloseAndRecv()
	}
	for rest := data; len(rest) > 0; {
		n := min(len(rest), 4<<10)
		if err = stream.Send(&flightv1.LoadCatalogSnapshotRequest{Payload: &flightv1.LoadCatalogSnapshotRequest_Chunk{Chunk: rest[:n]}}); err != nil {
			break
		}
		rest = rest[n:]
	}
	return stream.CloseAndRecv()
}

func (m *managed) mustLoad(data []byte, id string) *flightv1.LoadCatalogSnapshotResponse {
	res, err := m.load(releaseCtx(), data, int64(len(data)), sha(data), id)
	if err != nil {
		panic(err)
	}
	return res
}

func ready(t *testing.T, h *app.Handlers) int {
	t.Helper()
	router := gin.New()
	h.Routes(router)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	return rec.Code
}

func TestManagedServiceWithoutAValidSnapshotStartsNotReady(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "none.json")
	damaged := filepath.Join(dir, "damaged.json")
	if err := os.WriteFile(damaged, fixtureBytes(t)[:200], 0o644); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"missing": missing, "damaged": damaged} {
		t.Run(name, func(t *testing.T) {
			m := startManaged(t, path, nil)
			if got := ready(t, m.h); got != http.StatusServiceUnavailable {
				t.Fatalf("/readyz = %d", got)
			}
			st, err := m.system.GetStatus(context.Background(), &flightv1.GetStatusRequest{})
			if err != nil || st.GetReady() {
				t.Fatalf("GetStatus: %v %v", st, err)
			}
			// There is no catalog to answer from.
			if _, err = m.airport.GetAirport(as("u1"), iata("HKG")); code(err) != codes.Unavailable {
				t.Fatalf("GetAirport without a catalog: %v", err)
			}
			if _, err = m.airport.ListAirports(as("u1"), &flightv1.ListAirportsRequest{}); code(err) != codes.Unavailable {
				t.Fatalf("ListAirports without a catalog: %v", err)
			}
			status, err := m.snap.GetCatalogSnapshotStatus(releaseCtx(), &flightv1.GetCatalogSnapshotStatusRequest{})
			if err != nil || status.GetLoaded() || status.GetActive() != nil || status.GetLastRefreshStatus() != "none" {
				t.Fatalf("snapshot status: %v %v", status, err)
			}
			// The first snapshot makes it ready.
			data := fixtureBytes(t)
			res, err := m.load(releaseCtx(), data, int64(len(data)), sha(data), "sav_first")
			if err != nil || !res.GetChanged() || res.GetPrevious() != nil || res.GetActive().GetVersionId() != "sav_first" {
				t.Fatalf("first load: %v %v", res, err)
			}
			if got := ready(t, m.h); got != http.StatusOK {
				t.Fatalf("/readyz after the first snapshot = %d", got)
			}
			if _, err = m.airport.GetAirport(as("u1"), iata("HKG")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStaticServiceRefusesSnapshotsAndKeepsItsStartSemantics(t *testing.T) {
	s := start(t, pilotFixture)
	signer := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: s.keys.Private}
	snap := flightv1.NewCatalogSnapshotServiceClient(dial(t, s.h.GRPCAddr(), grpc.WithStreamInterceptor(rpcauth.StreamClientInterceptor(signer, "flight"))))
	stream, err := snap.LoadCatalogSnapshot(releaseCtx())
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Send(&flightv1.LoadCatalogSnapshotRequest{Payload: &flightv1.LoadCatalogSnapshotRequest_Header{Header: &flightv1.SnapshotHeader{SizeBytes: 1, Sha256: sha([]byte("x"))}}})
	if _, err = stream.CloseAndRecv(); code(err) != codes.FailedPrecondition {
		t.Fatalf("static catalog replaced: %v", err)
	}
	// The missing-catalog start is still an error.
	cfg, _ := newConfig(t, filepath.Join(t.TempDir(), "none.json"))
	if err := app.New(cfg).Bootstrap(context.Background()); err == nil {
		t.Fatal("a static service started without a catalog")
	}
}

func TestSnapshotRPCsAreForTheReleaseIdentityOnly(t *testing.T) {
	m := startManaged(t, filepath.Join(t.TempDir(), "airports.json"), nil)
	data := fixtureBytes(t)
	cases := map[string]struct {
		ctx  context.Context
		want codes.Code
	}{
		"anonymous":                    {context.Background(), codes.Unauthenticated},
		"signed-in user":               {as("u1"), codes.PermissionDenied},
		"user with the role name":      {rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: "u1", Roles: []string{rpcauth.ReleaseRole}}), codes.PermissionDenied},
		"release subject without role": {rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: "release:platform-release"}), codes.PermissionDenied},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := m.load(c.ctx, data, int64(len(data)), sha(data), "sav_x"); code(err) != c.want {
				t.Fatalf("LoadCatalogSnapshot: %v", err)
			}
			if _, err := m.snap.GetCatalogSnapshotStatus(c.ctx, &flightv1.GetCatalogSnapshotStatusRequest{}); code(err) != c.want {
				t.Fatalf("GetCatalogSnapshotStatus: %v", err)
			}
		})
	}
	if _, err := os.Stat(m.path); err == nil {
		t.Fatal("a refused call wrote the snapshot")
	}
	if ready(t, m.h) != http.StatusServiceUnavailable {
		t.Fatal("a refused call made the service ready")
	}
}

func TestLoadingKeepsTheOldIndexOnEveryRefusal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "airports.json")
	m := startManaged(t, path, nil)
	good := fixtureBytes(t)
	if res := m.mustLoad(good, "sav_a"); !res.GetChanged() {
		t.Fatalf("first load: %v", res)
	}
	flipped := bytes.Clone(good)
	flipped[len(flipped)/2] ^= 0x01
	duplicate := bytes.Replace(good, []byte(`"iata_code": "SZX"`), []byte(`"iata_code": "HKG"`), 1)
	for name, run := range map[string]func() error{
		"checksum mismatch": func() error {
			_, err := m.load(releaseCtx(), flipped, int64(len(good)), sha(good), "sav_b")
			return err
		},
		"size mismatch": func() error { _, err := m.load(releaseCtx(), good, int64(len(good))-5, sha(good), "sav_b"); return err },
		"catalog rules": func() error {
			_, err := m.load(releaseCtx(), duplicate, int64(len(duplicate)), sha(duplicate), "sav_b")
			return err
		},
		"truncated": func() error {
			_, err := m.load(releaseCtx(), good[:100], int64(len(good)), sha(good), "sav_b")
			return err
		},
		"over the bound": func() error { _, err := m.load(releaseCtx(), good, 1<<40, sha(good), "sav_b"); return err },
	} {
		t.Run(name, func(t *testing.T) {
			if err := run(); code(err) != codes.InvalidArgument {
				t.Fatalf("got %v", err)
			}
			if got, _ := os.ReadFile(path); !bytes.Equal(got, good) {
				t.Fatal("the last-known-good file changed")
			}
			res, err := m.airport.ListAirports(as("u1"), &flightv1.ListAirportsRequest{})
			if err != nil || len(res.GetAirports()) != 6 || res.GetCatalog().GetSourceVersion() != "fixture-1" {
				t.Fatalf("the served catalog changed: %v %v", res, err)
			}
			status, err := m.snap.GetCatalogSnapshotStatus(releaseCtx(), &flightv1.GetCatalogSnapshotStatusRequest{})
			if err != nil || status.GetActive().GetVersionId() != "sav_a" || status.GetLastRefreshStatus() != "failed" || status.GetLastRefreshError() == "" || status.GetLastRefreshAt() == nil {
				t.Fatalf("status: %v %v", status, err)
			}
		})
	}
}

func TestLoadReplacesTheCatalogReportsAndSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "airports.json")
	m := startManaged(t, path, nil)
	a, b := fixtureBytes(t), variantBytes(t, "fixture-2")
	m.mustLoad(a, "sav_a")
	res := m.mustLoad(b, "sav_b")
	if !res.GetChanged() || res.GetPrevious().GetVersionId() != "sav_a" || res.GetActive().GetSha256() != sha(b) || res.GetActive().GetAirportCount() != 6 || res.GetActive().GetOrigin() != "snapshot_rpc" {
		t.Fatalf("replace: %v", res)
	}
	got, err := m.airport.GetAirport(as("u1"), iata("HKG"))
	if err != nil || got.GetCatalog().GetSourceVersion() != "fixture-2" {
		t.Fatalf("the new catalog is not served: %v %v", got, err)
	}
	if again := m.mustLoad(b, "sav_b"); again.GetChanged() {
		t.Fatalf("the same bytes must be a no-op: %v", again)
	}
	status, err := m.snap.GetCatalogSnapshotStatus(releaseCtx(), &flightv1.GetCatalogSnapshotStatusRequest{})
	if err != nil || !status.GetLoaded() || status.GetActive().GetSha256() != sha(b) || status.GetLastRefreshStatus() != "ok" {
		t.Fatalf("status: %v %v", status, err)
	}

	// A restart serves the last-known-good snapshot and still knows which version it is.
	restarted := startManaged(t, path, nil)
	if ready(t, restarted.h) != http.StatusOK {
		t.Fatal("a restart with a valid snapshot must be ready")
	}
	status, err = restarted.snap.GetCatalogSnapshotStatus(releaseCtx(), &flightv1.GetCatalogSnapshotStatusRequest{})
	if err != nil || status.GetActive().GetVersionId() != "sav_b" || status.GetActive().GetOrigin() != "local_file" || status.GetActive().GetSha256() != sha(b) {
		t.Fatalf("restored status: %v %v", status, err)
	}
	if res, err := restarted.airport.GetAirport(as("u1"), iata("SIN")); err != nil || res.GetCatalog().GetSourceVersion() != "fixture-2" {
		t.Fatalf("restored catalog: %v %v", res, err)
	}
}

// The airline seed is independent of how the airport catalog is delivered: a managed service that has no
// airport snapshot yet still answers airline queries, and a broken seed stops the start in both modes.
func TestManagedServiceLoadsTheAirlineSeedIndependently(t *testing.T) {
	m := startManaged(t, filepath.Join(t.TempDir(), "airports.json"), func(c *config.AppConfig) { c.Airlines.Path = pilotSeed })
	airline := flightv1.NewAirlineServiceClient(m.conn)
	res, err := airline.ListAirlines(as("u1"), &flightv1.ListAirlinesRequest{})
	if err != nil || len(res.GetAirlines()) == 0 {
		t.Fatalf("ListAirlines on a managed service without an airport snapshot: %v %v", res, err)
	}
	if got := ready(t, m.h); got != http.StatusServiceUnavailable {
		t.Fatalf("/readyz = %d: airports are still missing", got)
	}
	cfg, _ := newConfig(t, filepath.Join(t.TempDir(), "airports.json"))
	cfg.Catalog.Mode = config.ModeManaged
	cfg.Airlines.Path = filepath.Join(t.TempDir(), "missing.json")
	if err := app.New(cfg).Bootstrap(context.Background()); err == nil {
		t.Fatal("a managed service started with a missing airline seed")
	}
}
