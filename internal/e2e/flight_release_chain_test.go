package e2e_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	bffconfig "github.com/kongken/mono/internal/bff/config"
	bffent "github.com/kongken/mono/internal/bff/ent"
	"github.com/kongken/mono/internal/bff/ent/flightreleaseaudit"
	"github.com/kongken/mono/internal/bff/flightrelease"
	"github.com/kongken/mono/internal/bff/upstream"
	filesrvapp "github.com/kongken/mono/internal/filesrv/app"
	"github.com/kongken/mono/internal/filesrv/artifacts"
	filesrvconfig "github.com/kongken/mono/internal/filesrv/config"
	"github.com/kongken/mono/internal/filesrv/files"
	filesrvtestutil "github.com/kongken/mono/internal/filesrv/testutil"
	flightapp "github.com/kongken/mono/internal/flight/app"
	flightconfig "github.com/kongken/mono/internal/flight/config"
	"github.com/kongken/mono/internal/platform/blobstore"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/platform/servicetoken"
	"github.com/kongken/mono/internal/platform/testkit"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// releaseStack is the real release chain: BFF release handler → (signed gRPC) → filesrv with its
// database and object store, and → flight in managed mode. Only the browser, Redis and the S3 service
// itself are absent.
type releaseStack struct {
	t        *testing.T
	flight   *flightapp.Handlers
	files    *filesrvapp.Handlers
	blobs    *releaseBlobs
	airports flightv1.AirportServiceClient
	api      *httptest.Server
	catalog  string
	token    string
	audit    *bffent.Client
}

// releaseBlobs lets a test take the object store down for reads and writes.
type releaseBlobs struct {
	*blobstore.Memory
	failGet bool
}

func (b *releaseBlobs) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if b.failGet {
		return nil, context.DeadlineExceeded
	}
	return b.Memory.Get(ctx, key)
}

const releaseToken = "test-only-release-token-0123456789abcdef0123456789abcdef"

func startReleaseStack(t *testing.T) *releaseStack {
	t.Helper()
	keys := testkit.NewKeys(t)
	trusted := func(aud string) servicetoken.VerifyConfig {
		return servicetoken.VerifyConfig{Issuer: issuer, Audience: aud, TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}}
	}
	s := &releaseStack{t: t, token: releaseToken, catalog: filepath.Join(t.TempDir(), "airports.json")}

	db := filesrvtestutil.DB(t)
	s.blobs = &releaseBlobs{Memory: blobstore.NewMemory()}
	fcfg := &filesrvconfig.AppConfig{GRPC: grpcx.ServerConfig{Transport: grpcx.TransportH2C, Listen: "127.0.0.1:0"}, InternalAuth: trusted("filesrv")}
	svcCfg, err := fcfg.ServiceConfig()
	if err != nil {
		t.Fatal(err)
	}
	s.files = filesrvapp.New(fcfg)
	s.files.SetResources(&filesrvapp.Resources{DB: db, Blobs: s.blobs, Files: files.New(db, s.blobs, svcCfg), Artifacts: artifacts.New(db, s.blobs, fcfg.SystemArtifacts.Service()),
		Health: health.New(health.Probe{Name: "postgres", Check: func(ctx context.Context) error { _, err := db.File.Query().Exist(ctx); return err }})})
	if err = s.files.StartGRPC(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.files.Shutdown() })

	s.flight = flightapp.New(&flightconfig.AppConfig{
		Catalog:      flightconfig.CatalogConfig{Path: s.catalog, Mode: flightconfig.ModeManaged},
		GRPC:         grpcx.ServerConfig{Transport: grpcx.TransportH2C, Listen: "127.0.0.1:0"},
		InternalAuth: trusted("flight"),
	})
	if err = s.flight.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.flight.Shutdown() })

	// The BFF side: the real upstream dialer with the BFF's signing identity.
	cfg := &bffconfig.Config{
		InternalAuth: bffconfig.InternalAuth{Issuer: issuer, KID: "k1", PrivateKeyFile: keys.PrivateFile},
		GRPC: bffconfig.GRPCConfig{Services: map[string]bffconfig.GRPCService{
			"filesrv": {Address: s.files.GRPCAddr(), Transport: "h2c"},
			"flight":  {Address: s.flight.GRPCAddr(), Transport: "h2c"},
		}},
	}
	clients, err := upstream.Dial(cfg, []string{"filesrv", "flight"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clients.Close() })
	s.airports = flightv1.NewAirportServiceClient(clients.Conn("flight"))

	sum := sha256.Sum256([]byte(releaseToken))
	other := sha256.Sum256([]byte("another-publisher-token-0123456789abcdef0123456789"))
	rcfg := bffconfig.FlightReleaseConfig{
		Publishers: []bffconfig.FlightPublisher{
			{ID: "release-bot", TokenSHA256: hex.EncodeToString(sum[:])},
			{ID: "release-two", TokenSHA256: hex.EncodeToString(other[:])},
		},
		AllowedCIDRs: []string{"127.0.0.0/8", "::1/128"},
	}
	s.audit = bffAuditDB(t)
	orch := flightrelease.New(filesrvv1.NewSystemArtifactServiceClient(clients.Conn("filesrv")), flightv1.NewCatalogSnapshotServiceClient(clients.Conn("flight")), flightrelease.DBAuditor{DB: s.audit})
	handler, err := flightrelease.NewHandler(orch, rcfg)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Any(flightrelease.Path, gin.WrapH(handler))
	router.Any(flightrelease.Path+"/*rest", gin.WrapH(handler))
	s.api = httptest.NewServer(router)
	t.Cleanup(s.api.Close)
	return s
}

type releaseReply struct {
	code int
	body map[string]any
}

func (s *releaseStack) call(method, path string, body []byte, headers map[string]string) releaseReply {
	s.t.Helper()
	req, err := http.NewRequest(method, s.api.URL+path, bytes.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := releaseReply{code: res.StatusCode, body: map[string]any{}}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &out.body); err != nil {
			s.t.Fatalf("%s %s: not JSON: %q", method, path, raw)
		}
	}
	if strings.Contains(string(raw), "mem://") || strings.Contains(string(raw), "system-artifacts/") {
		s.t.Fatalf("a storage address reached the operator: %s", raw)
	}
	return out
}

func (s *releaseStack) publish(data []byte) releaseReply {
	return s.call(http.MethodPost, flightrelease.Path+"/versions", data, nil)
}

func (s *releaseStack) activate(id string) releaseReply {
	return s.call(http.MethodPost, flightrelease.Path+"/versions/"+id+"/activate", nil, nil)
}

func versionID(r releaseReply) string {
	v, _ := r.body["version"].(map[string]any)
	id, _ := v["version_id"].(string)
	return id
}

func (s *releaseStack) served() (string, int) {
	res, err := s.airports.ListAirports(rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: "u1"}), &flightv1.ListAirportsRequest{})
	if err != nil {
		s.t.Fatalf("flight does not serve a catalog: %v", err)
	}
	return res.GetCatalog().GetSourceVersion(), len(res.GetAirports())
}

func (s *releaseStack) flightReady() int {
	router := gin.New()
	s.flight.Routes(router)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	return rec.Code
}

func catalogVariant(t *testing.T, tag string) []byte {
	t.Helper()
	raw, err := os.ReadFile("../flight/catalog/testdata/pilot.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	out := bytes.Replace(raw, []byte(`"version": "fixture-1"`), []byte(`"version": "`+tag+`"`), 1)
	if tag != "fixture-1" && bytes.Equal(out, raw) {
		t.Fatal("the fixture lost its version")
	}
	return out
}

func TestChainFlightCatalogReleaseLifecycle(t *testing.T) {
	s := startReleaseStack(t)
	a, b := catalogVariant(t, "fixture-1"), catalogVariant(t, "fixture-2")

	// Without a snapshot flight is up but not ready, and serves nothing.
	if got := s.flightReady(); got != http.StatusServiceUnavailable {
		t.Fatalf("flight /readyz before the first release = %d", got)
	}
	if _, err := s.airports.ListAirports(rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: "u1"}), &flightv1.ListAirportsRequest{}); status.Code(err) != codes.Unavailable {
		t.Fatalf("ListAirports without a catalog: %v", err)
	}

	// Publishing alone changes nothing that users see.
	first := s.publish(a)
	if first.code != http.StatusCreated || first.body["created"] != true {
		t.Fatalf("publish: %d %v", first.code, first.body)
	}
	idA := versionID(first)
	if s.flightReady() != http.StatusServiceUnavailable {
		t.Fatal("publishing made flight ready; only activation may")
	}

	// Publishing the same bytes again is idempotent: the same version, nothing created.
	again := s.publish(a)
	if again.code != http.StatusOK || again.body["created"] != false || versionID(again) != idA {
		t.Fatalf("re-publish: %d %v", again.code, again.body)
	}

	// Activation loads flight first, then moves the pointer: six airports are served.
	act := s.activate(idA)
	if act.code != http.StatusOK || act.body["changed"] != true || act.body["flight_changed"] != true {
		t.Fatalf("activate: %d %v", act.code, act.body)
	}
	if v, n := s.served(); v != "fixture-1" || n != 6 {
		t.Fatalf("served catalog = %q with %d airports", v, n)
	}
	if s.flightReady() != http.StatusOK {
		t.Fatal("flight is not ready after the first activation")
	}
	if replay := s.activate(idA); replay.code != http.StatusOK || replay.body["changed"] != false || replay.body["flight_changed"] != false {
		t.Fatalf("activating the active version again: %d %v", replay.code, replay.body)
	}

	// A second version, then a failed publish and a failed activation keep the old one serving.
	idB := versionID(s.publish(b))
	if idB == "" || idB == idA {
		t.Fatalf("second version: %q", idB)
	}
	s.blobs.FailPut(true)
	if r := s.publish(catalogVariant(t, "fixture-3")); r.code != http.StatusServiceUnavailable {
		t.Fatalf("publish with the object store down: %d %v", r.code, r.body)
	}
	s.blobs.FailPut(false)
	s.blobs.failGet = true
	if r := s.activate(idB); r.code != http.StatusServiceUnavailable {
		t.Fatalf("activate with the object store down: %d %v", r.code, r.body)
	}
	s.blobs.failGet = false
	if v, n := s.served(); v != "fixture-1" || n != 6 {
		t.Fatalf("an outage changed the served catalog: %q %d", v, n)
	}
	st := s.call(http.MethodGet, flightrelease.Path, nil, nil)
	if st.code != http.StatusOK || st.body["active_version_id"] != idA || st.body["in_sync"] != true {
		t.Fatalf("status after the outage: %d %v", st.code, st.body)
	}

	// Activate B, then roll back to A.
	if r := s.activate(idB); r.code != http.StatusOK {
		t.Fatalf("activate B: %d %v", r.code, r.body)
	}
	if v, _ := s.served(); v != "fixture-2" {
		t.Fatalf("served %q after activating B", v)
	}
	rb := s.call(http.MethodPost, flightrelease.Path+"/rollback", nil, nil)
	if rb.code != http.StatusOK || versionID(rb) != idA || rb.body["previous_version_id"] != idB {
		t.Fatalf("rollback: %d %v", rb.code, rb.body)
	}
	if v, n := s.served(); v != "fixture-1" || n != 6 {
		t.Fatalf("served %q (%d) after rollback", v, n)
	}

	// Corrupted storage is refused at activation and never reaches flight.
	for _, key := range s.blobs.Keys() {
		if data, _, ok := s.blobs.Object(key); ok && bytes.Equal(data, b) {
			bad := bytes.Clone(data)
			bad[len(bad)-4] ^= 0x01
			_ = s.blobs.Put(context.Background(), key, bytes.NewReader(bad), int64(len(bad)), "application/json")
		}
	}
	if r := s.activate(idB); r.code != http.StatusBadGateway {
		t.Fatalf("activation of a corrupted version: %d %v", r.code, r.body)
	}
	if v, _ := s.served(); v != "fixture-1" {
		t.Fatalf("corruption changed the served catalog: %q", v)
	}
	// Every operation is on record, the failures with their class and none with a token or a message.
	want := []string{"publish/ok/", "publish/noop/", "activate/ok/", "activate/noop/", "publish/ok/", "publish/failed/Unavailable",
		"activate/failed/Unavailable", "activate/ok/", "rollback/ok/", "activate/failed/DataLoss"}
	if got := s.auditRows(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("audit trail:\n got %v\nwant %v", got, want)
	}
	last, err := s.audit.FlightReleaseAudit.Query().Order(bffent.Desc(flightreleaseaudit.FieldCreatedAt)).First(context.Background())
	if err != nil || last.TargetVersionID != idB || last.PreviousVersionID != idA {
		t.Fatalf("last audit row: %+v %v", last, err)
	}
	// Sync leaves matching sides alone.
	if r := s.call(http.MethodPost, flightrelease.Path+"/sync", nil, nil); r.code != http.StatusOK || r.body["flight_changed"] != false {
		t.Fatalf("sync: %d %v", r.code, r.body)
	}
}

func TestChainFlightCatalogReleaseRefusesBadInput(t *testing.T) {
	s := startReleaseStack(t)
	good := catalogVariant(t, "fixture-1")
	if first := s.publish(good); first.code != http.StatusCreated {
		t.Fatalf("publish: %d %v", first.code, first.body)
	}
	sum := sha256.Sum256(good)

	cases := map[string]struct {
		body    []byte
		headers map[string]string
		want    int
	}{
		"declared checksum differs": {good, map[string]string{"X-Content-SHA256": strings.Repeat("0", 64)}, http.StatusUnprocessableEntity},
		"malformed checksum header": {good, map[string]string{"X-Content-SHA256": "nope"}, http.StatusBadRequest},
		"not json":                  {[]byte("airports"), nil, http.StatusUnprocessableEntity},
		"wrong content type":        {good, map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		"empty":                     {[]byte{}, nil, http.StatusUnprocessableEntity},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if r := s.call(http.MethodPost, flightrelease.Path+"/versions", c.body, c.headers); r.code != c.want {
				t.Fatalf("got %d %v, want %d", r.code, r.body, c.want)
			}
		})
	}
	// The matching digest is accepted (and is the same version).
	if r := s.call(http.MethodPost, flightrelease.Path+"/versions", good, map[string]string{"X-Content-SHA256": hex.EncodeToString(sum[:])}); r.code != http.StatusOK {
		t.Fatalf("matching checksum: %d %v", r.code, r.body)
	}
	// filesrv checks the envelope; the catalog's own rules (here a duplicate IATA code) are flight's, so
	// such a version can be stored but flight refuses to load it and it can never become active.
	broken := s.publish(bytes.Replace(good, []byte(`"iata_code": "SZX"`), []byte(`"iata_code": "HKG"`), 1))
	if broken.code != http.StatusCreated {
		t.Fatalf("publish of a rule-breaking catalog: %d %v", broken.code, broken.body)
	}
	if r := s.activate(versionID(broken)); r.code != http.StatusUnprocessableEntity {
		t.Fatalf("activation of a rule-breaking catalog: %d %v", r.code, r.body)
	}
	if st := s.call(http.MethodGet, flightrelease.Path, nil, nil); st.code != http.StatusOK || st.body["active_version_id"] != "" {
		t.Fatalf("a refused activation moved the pointer: %d %v", st.code, st.body)
	}
	// Nothing was activated by any of it.
	if s.flightReady() != http.StatusServiceUnavailable {
		t.Fatal("flight became ready without an activation")
	}
	if r := s.activate("sav_00000000000000000000000000"); r.code != http.StatusNotFound {
		t.Fatalf("activate an unknown version: %d %v", r.code, r.body)
	}
	if r := s.call(http.MethodPost, flightrelease.Path+"/rollback", nil, nil); r.code != http.StatusConflict {
		t.Fatalf("rollback without history: %d %v", r.code, r.body)
	}
}

func TestChainFlightCatalogReleaseRefusesUnauthorizedCallers(t *testing.T) {
	s := startReleaseStack(t)
	good := catalogVariant(t, "fixture-1")
	publish := func(headers map[string]string) releaseReply {
		return s.call(http.MethodPost, flightrelease.Path+"/versions", good, headers)
	}
	for name, c := range map[string]struct {
		headers map[string]string
		want    int
	}{
		"no credential":  {map[string]string{"Authorization": ""}, http.StatusUnauthorized},
		"wrong token":    {map[string]string{"Authorization": "Bearer not-the-token"}, http.StatusUnauthorized},
		"basic scheme":   {map[string]string{"Authorization": "Basic " + releaseToken}, http.StatusUnauthorized},
		"cookie only":    {map[string]string{"Authorization": "", "Cookie": "session=" + releaseToken}, http.StatusUnauthorized},
		"browser origin": {map[string]string{"Origin": "https://app.example.com"}, http.StatusForbidden},
		"fetch metadata": {map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			if r := publish(c.headers); r.code != c.want {
				t.Fatalf("got %d %v, want %d", r.code, r.body, c.want)
			}
		})
	}
	// Nothing was stored by any refused request.
	if keys := s.blobs.Keys(); len(keys) != 0 {
		t.Fatalf("refused requests stored %v", keys)
	}
	if r := s.call(http.MethodGet, flightrelease.Path+"/versions", nil, nil); r.code != http.StatusMethodNotAllowed {
		t.Fatalf("GET versions: %d", r.code)
	}
}

// bffAuditDB is the BFF's own schema in an isolated PostgreSQL schema (no Redis involved).
func bffAuditDB(t *testing.T) *bffent.Client {
	t.Helper()
	dsn := os.Getenv("TRIPMAP_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TRIPMAP_TEST_POSTGRES_DSN required")
	}
	schema := "bff_release_" + uuid.NewString()[:8]
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	if _, err = admin.ExecContext(context.Background(), `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`) })
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = schema
	scoped := stdlib.OpenDB(*cfg)
	client := bffent.NewClient(bffent.Driver(entsql.OpenDB(dialect.Postgres, scoped)))
	t.Cleanup(func() { _ = client.Close() })
	if err = client.Schema.Create(context.Background()); err != nil {
		t.Fatal(err)
	}
	return client
}

// auditRows are the recorded operations, oldest first, as "action/result/error_class".
func (s *releaseStack) auditRows() []string {
	s.t.Helper()
	rows, err := s.audit.FlightReleaseAudit.Query().Order(bffent.Asc(flightreleaseaudit.FieldCreatedAt)).All(context.Background())
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		if r.Actor != "release-bot" || r.ClientIP == "" {
			s.t.Fatalf("audit row without actor or address: %+v", r)
		}
		out = append(out, r.Action+"/"+r.Result+"/"+r.ErrorClass)
	}
	return out
}
