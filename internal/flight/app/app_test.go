package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/flight/app"
	"github.com/kongken/mono/internal/flight/catalog"
	"github.com/kongken/mono/internal/flight/config"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/platform/servicetoken"
	"github.com/kongken/mono/internal/platform/testkit"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// The fixtures are the golden outputs of the airport importer (cmd/flight-import-airports),
// so the service is tested against exactly what the importer writes.
const (
	pilotFixture    = "../catalog/testdata/pilot.golden.json"
	warningsFixture = "../catalog/testdata/warnings.golden.json"
)

type stack struct {
	h       *app.Handlers
	keys    testkit.Keys
	conn    *grpc.ClientConn
	airport flightv1.AirportServiceClient
	system  flightv1.SystemServiceClient
}

func newConfig(t *testing.T, catalogPath string) (*config.AppConfig, testkit.Keys) {
	t.Helper()
	keys := testkit.NewKeys(t)
	return &config.AppConfig{
		Catalog: config.CatalogConfig{Path: catalogPath},
		GRPC:    grpcx.ServerConfig{Transport: grpcx.TransportH2C, Listen: "127.0.0.1:0"},
		InternalAuth: servicetoken.VerifyConfig{Issuer: "tripmap-bff", Audience: "flight",
			TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}},
	}, keys
}

// start boots the service the way main does: Bootstrap loads the file, builds the index and listens.
func start(t *testing.T, catalogPath string) *stack {
	t.Helper()
	cfg, keys := newConfig(t, catalogPath)
	h := app.New(cfg)
	if err := h.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Shutdown() })
	signer := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: keys.Private}
	conn := dial(t, h.GRPCAddr(), grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(signer, "flight")))
	return &stack{h: h, keys: keys, conn: conn,
		airport: flightv1.NewAirportServiceClient(conn), system: flightv1.NewSystemServiceClient(conn)}
}

func dial(t *testing.T, addr string, opts ...grpc.DialOption) *grpc.ClientConn {
	t.Helper()
	conn, err := grpc.NewClient("passthrough:///"+addr, append([]grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// as is a call on behalf of a signed-in user, the way the BFF calls.
func as(user string) context.Context {
	return rpcauth.WithCall(context.Background(), rpcauth.Call{UserID: user})
}

func code(err error) codes.Code { return status.Code(err) }

func iata(code string) *flightv1.GetAirportRequest {
	return &flightv1.GetAirportRequest{Code: &flightv1.GetAirportRequest_IataCode{IataCode: code}}
}

func icao(code string) *flightv1.GetAirportRequest {
	return &flightv1.GetAirportRequest{Code: &flightv1.GetAirportRequest_IcaoCode{IcaoCode: code}}
}

func codesOf(as []*flightv1.Airport) string {
	var out []string
	for _, a := range as {
		out = append(out, a.GetIataCode())
	}
	return strings.Join(out, ",")
}

func TestEveryCallNeedsAValidBFFCredential(t *testing.T) {
	s := start(t, pilotFixture)
	// A client without a signing interceptor is refused for every method, anonymous ones included.
	bare := dial(t, s.h.GRPCAddr())
	if _, err := flightv1.NewSystemServiceClient(bare).GetStatus(context.Background(), &flightv1.GetStatusRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("unsigned status call got %v", err)
	}
	if _, err := flightv1.NewAirportServiceClient(bare).GetAirport(context.Background(), iata("HKG")); code(err) != codes.Unauthenticated {
		t.Fatalf("unsigned GetAirport got %v", err)
	}
	if _, err := flightv1.NewAirportServiceClient(bare).ListAirports(context.Background(), &flightv1.ListAirportsRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("unsigned ListAirports got %v", err)
	}
	// A credential for another audience is useless here.
	signer := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: s.keys.Private}
	wrongAud := dial(t, s.h.GRPCAddr(), grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(signer, "filesrv")))
	if _, err := flightv1.NewAirportServiceClient(wrongAud).GetAirport(as("u1"), iata("HKG")); code(err) != codes.Unauthenticated {
		t.Fatalf("a token for another service got %v", err)
	}
	// So is a credential signed by a key nobody trusts.
	stranger := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: testkit.NewKeys(t).Private}
	forged := dial(t, s.h.GRPCAddr(), grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(stranger, "flight")))
	if _, err := flightv1.NewAirportServiceClient(forged).GetAirport(as("u1"), iata("HKG")); code(err) != codes.Unauthenticated {
		t.Fatalf("an untrusted key got %v", err)
	}
}

func TestAirportMethodsAcceptSignedAnonymousCredentials(t *testing.T) {
	s := start(t, pilotFixture)
	// A validly signed credential without a signed-in subject opens anonymous methods only.
	ctx := context.Background()
	if _, err := s.airport.GetAirport(ctx, iata("HKG")); err != nil {
		t.Fatalf("anonymous GetAirport got %v", err)
	}
	if _, err := s.airport.ListAirports(ctx, &flightv1.ListAirportsRequest{}); err != nil {
		t.Fatalf("anonymous ListAirports got %v", err)
	}
	if _, err := s.system.GetStatus(ctx, &flightv1.GetStatusRequest{}); err != nil {
		t.Fatalf("the anonymous readiness method failed: %v", err)
	}
	if _, err := s.airport.GetAirport(as("u1"), iata("HKG")); err != nil {
		t.Fatal(err)
	}
}

func TestGetAirportByIATAAndICAOReturnTheSameRecord(t *testing.T) {
	s := start(t, pilotFixture)
	byIATA, err := s.airport.GetAirport(as("u1"), iata("HKG"))
	if err != nil {
		t.Fatal(err)
	}
	byICAO, err := s.airport.GetAirport(as("u1"), icao("VHHH"))
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(byIATA, byICAO) {
		t.Fatalf("HKG and VHHH differ:\n%v\n%v", byIATA, byICAO)
	}
	want := &flightv1.Airport{SourceId: "26535", IataCode: "HKG", IcaoCode: "VHHH", Name: "Hong Kong International Airport",
		ServiceCity: "Hong Kong", CountryCode: "HK", LatitudeDeg: 22.31184, LongitudeDeg: 113.914862, Timezone: "Asia/Hong_Kong"}
	if !proto.Equal(byIATA.GetAirport(), want) {
		t.Fatalf("airport = %v, want %v", byIATA.GetAirport(), want)
	}
	// Codes are case-insensitive.
	lower, err := s.airport.GetAirport(as("u1"), iata("hkg"))
	if err != nil || !proto.Equal(lower, byIATA) {
		t.Fatalf("lower-case lookup: %v %v", lower, err)
	}
	// The catalog description is the importer's metadata, as written.
	info := byIATA.GetCatalog()
	if info.GetSourceName() != "OurAirports" || info.GetLicense() != "Public Domain" || info.GetSourceVersion() != "fixture-1" ||
		info.GetSnapshotDate() != "2026-12-08" || info.GetRetrievedAt() != "2026-12-08" || info.GetAirportCount() != 6 ||
		info.GetInputSha256() != "41a8fccff1c976e973981846404c8df9ac1e4070a2d708d487960f6f1e3b8b2b" ||
		info.GetTimezoneSourceName() != "IANA Time Zone Database" || info.GetTimezoneSourceVersion() != "2026f" || info.GetSchemaVersion() != 1 {
		t.Fatalf("catalog info = %v", info)
	}
}

func TestGetAirportErrors(t *testing.T) {
	s := start(t, pilotFixture)
	for name, tc := range map[string]struct {
		req  *flightv1.GetAirportRequest
		want codes.Code
	}{
		"unknown iata":      {iata("NRT"), codes.NotFound},
		"unknown icao":      {icao("RJAA"), codes.NotFound},
		"icao used as iata": {iata("VHHH"), codes.InvalidArgument},
		"iata used as icao": {icao("HKG"), codes.NotFound},
		"no code":           {&flightv1.GetAirportRequest{}, codes.InvalidArgument},
		"empty iata":        {iata(""), codes.InvalidArgument},
		"short iata":        {iata("HK"), codes.InvalidArgument},
		"digit iata":        {iata("H1G"), codes.InvalidArgument},
		"bad icao":          {icao("VH-H"), codes.InvalidArgument},
		"long icao":         {icao("VHHHH"), codes.InvalidArgument},
	} {
		if _, err := s.airport.GetAirport(as("u1"), tc.req); code(err) != tc.want {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

func TestListAirportsSearch(t *testing.T) {
	s := start(t, pilotFixture)
	list := func(query string, limit int32) *flightv1.ListAirportsResponse {
		t.Helper()
		res, err := s.airport.ListAirports(as("u1"), &flightv1.ListAirportsRequest{Query: query, Limit: limit})
		if err != nil {
			t.Fatalf("ListAirports(%q, %d): %v", query, limit, err)
		}
		return res
	}
	// An empty search lists the (small) pilot catalog in IATA order.
	all := list("", 0)
	if codesOf(all.GetAirports()) != "BKK,CAN,HKG,SIN,SZX,TPE" || all.GetTotalMatches() != 6 || all.GetTruncated() || all.GetCatalog().GetAirportCount() != 6 {
		t.Fatalf("empty query = %v", all)
	}
	for query, want := range map[string]string{
		"shenzhen":      "SZX",
		"HONG KONG":     "HKG",
		"guangzhou":     "CAN",
		"international": "CAN,HKG,SZX,TPE",
		"taoyuan":       "TPE",
	} {
		if got := codesOf(list(query, 0).GetAirports()); got != want {
			t.Errorf("query %q = %s, want %s", query, got, want)
		}
	}
	// No match is an empty list, not an error.
	none := list("atlantis", 0)
	if len(none.GetAirports()) != 0 || none.GetTotalMatches() != 0 || none.GetTruncated() || none.GetCatalog() == nil {
		t.Fatalf("no-result query = %v", none)
	}
	// The limit truncates and says so.
	limited := list("international", 2)
	if codesOf(limited.GetAirports()) != "CAN,HKG" || limited.GetTotalMatches() != 4 || !limited.GetTruncated() {
		t.Fatalf("limited = %v", limited)
	}
	// Repeated calls return byte-identical answers.
	first, _ := proto.MarshalOptions{Deterministic: true}.Marshal(list("airport", 4))
	for i := 0; i < 3; i++ {
		again, _ := proto.MarshalOptions{Deterministic: true}.Marshal(list("airport", 4))
		if string(first) != string(again) {
			t.Fatal("results are not stable")
		}
	}
	// A limit above the maximum is lowered, a negative one or a huge query is refused.
	if res := list("", 100000); len(res.GetAirports()) != 6 {
		t.Fatalf("large limit = %v", res)
	}
	if _, err := s.airport.ListAirports(as("u1"), &flightv1.ListAirportsRequest{Limit: -1}); code(err) != codes.InvalidArgument {
		t.Fatalf("negative limit got %v", err)
	}
	if _, err := s.airport.ListAirports(as("u1"), &flightv1.ListAirportsRequest{Query: strings.Repeat("a", 101)}); code(err) != codes.InvalidArgument {
		t.Fatalf("long query got %v", err)
	}
}

// writeBigCatalog writes a valid catalog with n airports (AAA, AAB, ...), all in one city except the first.
func writeBigCatalog(t *testing.T, n int) string {
	t.Helper()
	base, err := catalog.LoadFile(pilotFixture)
	if err != nil {
		t.Fatal(err)
	}
	c := *base
	c.Airports = nil
	for i := 0; i < n; i++ {
		code := fmt.Sprintf("%c%c%c", 'A'+i/676, 'A'+(i/26)%26, 'A'+i%26)
		c.Airports = append(c.Airports, catalog.Airport{
			SourceID: fmt.Sprint(1000 + i), IATACode: code, ICAOCode: "X" + code, Name: "Field " + code, ServiceCity: "Bulk City",
			CountryCode: "ZZ", Latitude: 1, Longitude: 2, Timezone: catalog.UnknownTimezone,
		})
	}
	data, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "big.json")
	if err = os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestListAirportsLimits(t *testing.T) {
	s := start(t, writeBigCatalog(t, 150))
	res, err := s.airport.ListAirports(as("u1"), &flightv1.ListAirportsRequest{})
	if err != nil || len(res.GetAirports()) != 50 || res.GetTotalMatches() != 150 || !res.GetTruncated() {
		t.Fatalf("default limit: %d airports, total %d, truncated %v, %v", len(res.GetAirports()), res.GetTotalMatches(), res.GetTruncated(), err)
	}
	if res.GetAirports()[0].GetIataCode() != "AAA" || res.GetAirports()[49].GetIataCode() != "ABX" {
		t.Fatalf("not in IATA order: %s ... %s", res.GetAirports()[0].GetIataCode(), res.GetAirports()[49].GetIataCode())
	}
	res, err = s.airport.ListAirports(as("u1"), &flightv1.ListAirportsRequest{Query: "bulk city", Limit: 1000})
	if err != nil || len(res.GetAirports()) != 100 || res.GetTotalMatches() != 150 || !res.GetTruncated() {
		t.Fatalf("maximum: %d airports, total %d, truncated %v, %v", len(res.GetAirports()), res.GetTotalMatches(), res.GetTruncated(), err)
	}
	res, err = s.airport.ListAirports(as("u1"), &flightv1.ListAirportsRequest{Query: "Field AAB", Limit: 5})
	if err != nil || codesOf(res.GetAirports()) != "AAB" || res.GetTruncated() {
		t.Fatalf("narrow search: %v %v", res, err)
	}
}

func TestUnknownValuesStayUnknown(t *testing.T) {
	s := start(t, warningsFixture)
	nrt, err := s.airport.GetAirport(as("u1"), iata("NRT"))
	if err != nil {
		t.Fatal(err)
	}
	if nrt.GetAirport().GetTimezone() != "unknown" {
		t.Fatalf("timezone = %q, want unknown", nrt.GetAirport().GetTimezone())
	}
	// The import carried no version or dates: they stay unset instead of being invented.
	info := nrt.GetCatalog()
	if info.SourceVersion != nil || info.SnapshotDate != nil || info.RetrievedAt != nil {
		t.Fatalf("metadata was invented: %v", info)
	}
	// An empty serving city stays empty.
	sin, err := s.airport.GetAirport(as("u1"), iata("SIN"))
	if err != nil || sin.GetAirport().GetServiceCity() != "" || sin.GetAirport().GetTimezone() != "Asia/Singapore" {
		t.Fatalf("%v %v", sin, err)
	}
}

func TestReadinessOverGRPCAndHTTP(t *testing.T) {
	s := start(t, pilotFixture)
	st, err := s.system.GetStatus(context.Background(), &flightv1.GetStatusRequest{})
	if err != nil || !st.GetReady() || len(st.GetDependencies()) != 1 || st.GetDependencies()[0].GetName() != app.CatalogProbe || !st.GetDependencies()[0].GetReady() {
		t.Fatalf("%v %v", st, err)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	s.h.Routes(r)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	if w := get("/ping"); w.Code != http.StatusOK {
		t.Fatalf("/ping = %d", w.Code)
	}
	if w := get("/readyz"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ready":true`) {
		t.Fatalf("/readyz = %d %s", w.Code, w.Body)
	}
	// HTTP has the probes and nothing else: no business path, public or not.
	for _, path := range []string{"/airports", "/api/airports", "/api/flight/airports/HKG", "/flight/v1/airports", "/flight.v1.AirportService/GetAirport"} {
		if w := get(path); w.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, w.Code)
		}
	}
	var routes []string
	for _, ri := range r.Routes() {
		routes = append(routes, ri.Method+" "+ri.Path)
	}
	if got := strings.Join(routes, ","); got != "GET /ping,GET /readyz" {
		t.Fatalf("HTTP routes = %s", got)
	}
}

func TestNotReadyWithoutACatalog(t *testing.T) {
	cfg, _ := newConfig(t, filepath.Join(t.TempDir(), "missing.json"))
	h := app.New(cfg)
	if err := h.Bootstrap(context.Background()); err == nil {
		t.Fatal("Bootstrap succeeded without a catalog file")
	}
	t.Cleanup(func() { _ = h.Shutdown() })
	if h.GRPCAddr() != "" {
		t.Fatal("a listener is open without a catalog")
	}
	r := gin.New()
	h.Routes(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), `"ready":false`) {
		t.Fatalf("/readyz = %d %s", w.Code, w.Body)
	}
	if err := h.StartGRPC(); err == nil {
		t.Fatal("StartGRPC succeeded without an index")
	}
}

func TestBootstrapRefusesAnInvalidCatalog(t *testing.T) {
	good, err := os.ReadFile(pilotFixture)
	if err != nil {
		t.Fatal(err)
	}
	// A second airport with the HKG IATA code: the whole catalog is refused, not "last one wins".
	dup := strings.Replace(string(good), `"iata_code": "SIN"`, `"iata_code": "HKG"`, 1)
	for name, content := range map[string]string{
		"duplicate code": dup,
		"not json":       "not json",
		"empty file":     "",
		"empty catalog":  `{"schema_version":1}`,
	} {
		path := filepath.Join(t.TempDir(), "airports.json")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, _ := newConfig(t, path)
		h := app.New(cfg)
		err := h.Bootstrap(context.Background())
		if err == nil {
			_ = h.Shutdown()
			t.Errorf("%s: Bootstrap succeeded", name)
			continue
		}
		if name == "duplicate code" && !strings.Contains(err.Error(), "duplicate iata_code") {
			t.Errorf("%s: error = %v", name, err)
		}
		if h.GRPCAddr() != "" {
			t.Errorf("%s: a listener is open", name)
		}
	}
}

func TestBootstrapRefusesIncompleteConfiguration(t *testing.T) {
	cfg, _ := newConfig(t, pilotFixture)
	cfg.InternalAuth.TrustedKeys = nil
	if err := app.New(cfg).Bootstrap(context.Background()); err == nil {
		t.Fatal("Bootstrap succeeded without trusted keys")
	}
}

func TestMissingOrNullCoordinatesNeverMakeTheServiceReady(t *testing.T) {
	raw, err := os.ReadFile(pilotFixture)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(map[string]any){
		"latitude missing":  func(a map[string]any) { delete(a, "latitude_deg") },
		"longitude missing": func(a map[string]any) { delete(a, "longitude_deg") },
		"latitude null":     func(a map[string]any) { a["latitude_deg"] = nil },
		"longitude null":    func(a map[string]any) { a["longitude_deg"] = nil },
	} {
		var fresh map[string]any
		_ = json.Unmarshal(raw, &fresh)
		edit(fresh["airports"].([]any)[0].(map[string]any))
		data, _ := json.Marshal(fresh)
		path := filepath.Join(t.TempDir(), "airports.json")
		if err = os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, _ := newConfig(t, path)
		h := app.New(cfg)
		if err = h.Bootstrap(context.Background()); err == nil {
			_ = h.Shutdown()
			t.Errorf("%s: Bootstrap succeeded", name)
			continue
		}
		if h.GRPCAddr() != "" {
			t.Errorf("%s: a listener is open", name)
		}
		r := gin.New()
		h.Routes(r)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: /readyz = %d, want 503", name, w.Code)
		}
	}
}

func TestAnonymousAirportCredentialIsStillMethodBound(t *testing.T) {
	s := start(t, pilotFixture)
	signer := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: s.keys.Private}
	token, err := signer.Sign("flight", flightv1.AirportService_GetAirport_FullMethodName, "")
	if err != nil {
		t.Fatal(err)
	}
	conn := dial(t, s.h.GRPCAddr(), grpc.WithUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		return invoke(metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+token)), method, req, reply, cc, opts...)
	}))
	client := flightv1.NewAirportServiceClient(conn)
	if _, err := client.GetAirport(context.Background(), iata("HKG")); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListAirports(context.Background(), &flightv1.ListAirportsRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("credential replayed for another method: %v", err)
	}
}
