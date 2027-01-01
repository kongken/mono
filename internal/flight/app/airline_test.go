package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/flight/app"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/platform/servicetoken"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
)

const (
	pilotSeed     = "../airlines/seed/airlines.pilot.json"
	syntheticSeed = "../airlines/testdata/synthetic.json"
)

type airlineStack struct {
	*stack
	airline flightv1.AirlineServiceClient
}

// startWithAirlines boots the service the way main does, with an airline seed
// when airlinePath is not empty.
func startWithAirlines(t *testing.T, airlinePath string) *airlineStack {
	t.Helper()
	cfg, keys := newConfig(t, pilotFixture)
	cfg.Airlines.Path = airlinePath
	h := app.New(cfg)
	if err := h.Bootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Shutdown() })
	signer := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: keys.Private}
	conn := dial(t, h.GRPCAddr(), grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(signer, "flight")))
	s := &stack{h: h, keys: keys, conn: conn, airport: flightv1.NewAirportServiceClient(conn), system: flightv1.NewSystemServiceClient(conn)}
	return &airlineStack{stack: s, airline: flightv1.NewAirlineServiceClient(conn)}
}

func airlineIATA(code string) *flightv1.GetAirlineRequest {
	return &flightv1.GetAirlineRequest{Code: &flightv1.GetAirlineRequest_IataCode{IataCode: code}}
}

func airlineICAO(code string) *flightv1.GetAirlineRequest {
	return &flightv1.GetAirlineRequest{Code: &flightv1.GetAirlineRequest_IcaoCode{IcaoCode: code}}
}

func airlineCodes(as []*flightv1.Airline) string {
	var out []string
	for _, a := range as {
		if a.IataCode == nil {
			out = append(out, "-")
		} else {
			out = append(out, a.GetIataCode())
		}
	}
	return strings.Join(out, ",")
}

func TestWithoutAirlineCatalogAirportsAreUnaffected(t *testing.T) {
	s := startWithAirlines(t, "")
	ctx := context.Background()
	// "Not configured" is its own answer: neither NOT_FOUND nor an outage.
	if _, err := s.airline.GetAirline(ctx, airlineIATA("CX")); code(err) != codes.FailedPrecondition {
		t.Fatalf("GetAirline = %v", err)
	}
	if _, err := s.airline.GetAirline(ctx, airlineICAO("CPA")); code(err) != codes.FailedPrecondition {
		t.Fatalf("GetAirline by ICAO = %v", err)
	}
	if _, err := s.airline.ListAirlines(ctx, &flightv1.ListAirlinesRequest{}); code(err) != codes.FailedPrecondition {
		t.Fatalf("ListAirlines = %v", err)
	}
	// Malformed input is still the caller's mistake, and negative limits too.
	if _, err := s.airline.GetAirline(ctx, airlineIATA("!!")); code(err) != codes.InvalidArgument {
		t.Fatalf("bad code = %v", err)
	}
	if _, err := s.airline.ListAirlines(ctx, &flightv1.ListAirlinesRequest{Limit: -1}); code(err) != codes.InvalidArgument {
		t.Fatalf("negative limit = %v", err)
	}
	// Airports and readiness work as before: one dependency, ready.
	if got, err := s.airport.GetAirport(ctx, iata("HKG")); err != nil || got.GetAirport().GetIcaoCode() != "VHHH" {
		t.Fatalf("GetAirport = %v %v", got, err)
	}
	st, err := s.system.GetStatus(ctx, &flightv1.GetStatusRequest{})
	if err != nil || !st.GetReady() || len(st.GetDependencies()) != 1 || st.GetDependencies()[0].GetName() != app.CatalogProbe {
		t.Fatalf("status = %v %v", st, err)
	}
}

func TestAirlineCatalogReadinessAndHTTP(t *testing.T) {
	s := startWithAirlines(t, pilotSeed)
	st, err := s.system.GetStatus(context.Background(), &flightv1.GetStatusRequest{})
	if err != nil || !st.GetReady() || len(st.GetDependencies()) != 2 || st.GetDependencies()[1].GetName() != app.AirlineProbe || !st.GetDependencies()[1].GetReady() {
		t.Fatalf("status = %v %v", st, err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	s.h.Routes(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "airline_catalog") {
		t.Fatalf("/readyz = %d %s", w.Code, w.Body)
	}
	// Still only the probes over HTTP.
	if w := httptest.NewRecorder(); true {
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/airlines", nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("/airlines = %d, want 404", w.Code)
		}
	}
	if len(r.Routes()) != 2 {
		t.Fatalf("HTTP routes = %v", r.Routes())
	}
}

func TestAirlineMethodsNeedAValidBFFCredential(t *testing.T) {
	s := startWithAirlines(t, pilotSeed)
	bare := flightv1.NewAirlineServiceClient(dial(t, s.h.GRPCAddr()))
	if _, err := bare.GetAirline(context.Background(), airlineIATA("CX")); code(err) != codes.Unauthenticated {
		t.Fatalf("unsigned GetAirline got %v", err)
	}
	if _, err := bare.ListAirlines(context.Background(), &flightv1.ListAirlinesRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("unsigned ListAirlines got %v", err)
	}
	signer := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: s.keys.Private}
	wrongAud := flightv1.NewAirlineServiceClient(dial(t, s.h.GRPCAddr(), grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(signer, "filesrv"))))
	if _, err := wrongAud.GetAirline(as("u1"), airlineIATA("CX")); code(err) != codes.Unauthenticated {
		t.Fatalf("a token for another service got %v", err)
	}
	// A signed anonymous credential is bound to its method: it cannot be replayed on the other one,
	// nor on an airport method.
	token, err := signer.Sign("flight", flightv1.AirlineService_GetAirline_FullMethodName, "")
	if err != nil {
		t.Fatal(err)
	}
	conn := dial(t, s.h.GRPCAddr(), grpc.WithUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		return invoke(metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+token)), method, req, reply, cc, opts...)
	}))
	if _, err := flightv1.NewAirlineServiceClient(conn).GetAirline(context.Background(), airlineIATA("CX")); err != nil {
		t.Fatal(err)
	}
	if _, err := flightv1.NewAirlineServiceClient(conn).ListAirlines(context.Background(), &flightv1.ListAirlinesRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("credential replayed for ListAirlines: %v", err)
	}
	if _, err := flightv1.NewAirportServiceClient(conn).GetAirport(context.Background(), iata("HKG")); code(err) != codes.Unauthenticated {
		t.Fatalf("credential replayed for an airport method: %v", err)
	}
}

func TestGetAirlineByIATAAndICAOReturnsTheSameRecord(t *testing.T) {
	s := startWithAirlines(t, pilotSeed)
	ctx := context.Background()
	byIATA, err := s.airline.GetAirline(ctx, airlineIATA(" cx "))
	if err != nil {
		t.Fatal(err)
	}
	byICAO, err := s.airline.GetAirline(ctx, airlineICAO("cpa"))
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(byIATA, byICAO) {
		t.Fatalf("CX and CPA differ:\n%v\n%v", byIATA, byICAO)
	}
	a := byIATA.GetAirline()
	if a.GetWikidataId() != "Q32141" || a.GetName() != "Cathay Pacific" || a.GetIataCode() != "CX" || a.GetIcaoCode() != "CPA" || a.GetWikidataReviewedAt() != "2026-12-10" {
		t.Fatalf("airline = %v", a)
	}
	// Evidence is carried as written: the directory gives no applicable date, so as_of stays unset.
	ev := a.GetPilotBasis().GetEvidence()
	if ev.GetKind() != "airport_official" || ev.GetSourceUrl() == "" || ev.AsOf != nil || ev.GetReviewedAt() != "2026-12-10" {
		t.Fatalf("pilot_basis evidence = %v", ev)
	}
	// Classification and group arrive with their own evidence; hubs are not reviewed and stay empty.
	if m := a.GetOperatingModel(); m.GetValue() != "FSC" || m.GetEvidence().GetKind() != "airline_official" || m.GetEvidence().AsOf != nil || m.GetEvidence().GetReviewedAt() != "2027-01-01" {
		t.Fatalf("operating_model = %v", m)
	}
	if g := a.GetGroup(); g.GetValue() != "Cathay Group" || g.GetEvidence().GetKind() != "group_disclosure" || g.GetEvidence().GetSourceUrl() == "" || len(a.GetHubs()) != 0 {
		t.Fatalf("group = %v, hubs = %v", g, a.GetHubs())
	}
	// Unknown stays unknown: no evidence, no group, no hubs.
	for code, unknown := range map[string]struct{ model, group bool }{"CA": {model: true}, "HX": {group: true}} {
		got, err := s.airline.GetAirline(ctx, airlineIATA(code))
		if err != nil {
			t.Fatal(err)
		}
		u := got.GetAirline()
		if isUnknown := u.GetOperatingModel().GetValue() == "Unknown" && u.GetOperatingModel().Evidence == nil; isUnknown != unknown.model || (u.Group == nil) != unknown.group || len(u.GetHubs()) != 0 {
			t.Fatalf("%s: unknown values were altered: %v", code, u)
		}
	}
	// An airline with a digit in its IATA code.
	if got, err := s.airline.GetAirline(ctx, airlineIATA("5J")); err != nil || got.GetAirline().GetName() != "Cebu Pacific" {
		t.Fatalf("5J = %v %v", got, err)
	}
	// Catalog description: source, scope and digest, count.
	info := byIATA.GetCatalog()
	if info.GetSchemaVersion() != 1 || info.GetSourceName() != "Wikidata" || info.GetLicense() != "CC0 1.0" || info.GetIataProperty() != "P229" || info.GetIcaoProperty() != "P230" ||
		info.GetScopeStatus() != "explicit" || !strings.Contains(info.GetScopeBasis(), "not current flights, route coverage") || info.GetAirlineCount() != 23 || len(info.GetInputSha256()) != 64 {
		t.Fatalf("catalog = %v", info)
	}
}

func TestGetAirlineErrors(t *testing.T) {
	s := startWithAirlines(t, pilotSeed)
	for name, tc := range map[string]struct {
		req  *flightv1.GetAirlineRequest
		want codes.Code
	}{
		"no code":            {&flightv1.GetAirlineRequest{}, codes.InvalidArgument},
		"empty iata":         {airlineIATA(""), codes.InvalidArgument},
		"one letter":         {airlineIATA("C"), codes.InvalidArgument},
		"three letters iata": {airlineIATA("CPA"), codes.InvalidArgument},
		"digits only iata":   {airlineIATA("12"), codes.InvalidArgument},
		"icao two letters":   {airlineICAO("CX"), codes.InvalidArgument},
		"icao four":          {airlineICAO("CPAA"), codes.InvalidArgument},
		"icao digit":         {airlineICAO("CP1"), codes.InvalidArgument},
		"unknown iata":       {airlineIATA("ZZ"), codes.NotFound},
		"unknown icao":       {airlineICAO("ZZZ"), codes.NotFound},
	} {
		if _, err := s.airline.GetAirline(as("u1"), tc.req); code(err) != tc.want {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

func TestListAirlinesSearchAndLimits(t *testing.T) {
	s := startWithAirlines(t, pilotSeed)
	ctx := context.Background()
	all, err := s.airline.ListAirlines(ctx, &flightv1.ListAirlinesRequest{})
	if err != nil || len(all.GetAirlines()) != 23 || all.GetTotalMatches() != 23 || all.Truncated || all.GetCatalog().GetAirlineCount() != 23 {
		t.Fatalf("list all = %v %v", all, err)
	}
	if got := airlineCodes(all.GetAirlines()); got != "5J,AK,BR,CA,CI,CX,CZ,HX,JL,KE,MH,MM,MU,NH,OZ,PG,PR,SQ,TG,UO,VJ,VN,ZH" {
		t.Fatalf("order = %s", got)
	}
	// Name, case-insensitive with collapsed white space.
	if got, err := s.airline.ListAirlines(ctx, &flightv1.ListAirlinesRequest{Query: "  CATHAY   pacific "}); err != nil || airlineCodes(got.GetAirlines()) != "CX" {
		t.Fatalf("name search = %v %v", got, err)
	}
	// Code, both designators.
	for q, want := range map[string]string{"sq": "SQ", "SIA": "AK,MH,OZ,SQ", "hve": "", "HVN": "VN", "5j": "5J"} {
		got, err := s.airline.ListAirlines(ctx, &flightv1.ListAirlinesRequest{Query: q})
		if err != nil || airlineCodes(got.GetAirlines()) != want || int(got.GetTotalMatches()) != len(got.GetAirlines()) {
			t.Errorf("Search(%q) = %v %v, want %q", q, got, err, want)
		}
	}
	// No match is an empty list, not an error.
	none, err := s.airline.ListAirlines(ctx, &flightv1.ListAirlinesRequest{Query: "no such airline"})
	if err != nil || len(none.GetAirlines()) != 0 || none.GetTotalMatches() != 0 || none.Truncated || none.GetCatalog() == nil {
		t.Fatalf("no match = %v %v", none, err)
	}
	// Bounded results report the real number of matches.
	capped, err := s.airline.ListAirlines(ctx, &flightv1.ListAirlinesRequest{Limit: 5})
	if err != nil || len(capped.GetAirlines()) != 5 || capped.GetTotalMatches() != 23 || !capped.GetTruncated() {
		t.Fatalf("limit 5 = %v %v", capped, err)
	}
	huge, err := s.airline.ListAirlines(ctx, &flightv1.ListAirlinesRequest{Limit: 100000})
	if err != nil || len(huge.GetAirlines()) != 23 {
		t.Fatalf("huge limit = %v %v", huge, err)
	}
	if _, err := s.airline.ListAirlines(ctx, &flightv1.ListAirlinesRequest{Limit: -1}); code(err) != codes.InvalidArgument {
		t.Fatalf("negative limit = %v", err)
	}
	if _, err := s.airline.ListAirlines(ctx, &flightv1.ListAirlinesRequest{Query: strings.Repeat("a", 101)}); code(err) != codes.InvalidArgument {
		t.Fatalf("long query = %v", err)
	}
}

func TestMissingCodesStayUnsetOverGRPC(t *testing.T) {
	// The synthetic fixture has airlines without an IATA or an ICAO code.
	s := startWithAirlines(t, syntheticSeed)
	all, err := s.airline.ListAirlines(context.Background(), &flightv1.ListAirlinesRequest{})
	if err != nil || len(all.GetAirlines()) == 0 {
		t.Fatalf("list = %v %v", all, err)
	}
	var missing bool
	for _, a := range all.GetAirlines() {
		if a.IataCode == nil || a.IcaoCode == nil {
			missing = true
		}
		if a.IataCode != nil && a.GetIataCode() == "" || a.IcaoCode != nil && a.GetIcaoCode() == "" {
			t.Fatalf("an empty code was set instead of leaving it unset: %v", a)
		}
	}
	if !missing {
		t.Fatal("fixture no longer has an airline with a missing code; the test proves nothing")
	}
}

func TestBootstrapRefusesABadAirlineCatalog(t *testing.T) {
	good, err := os.ReadFile(pilotSeed)
	if err != nil {
		t.Fatal(err)
	}
	// A configured seed that breaks a rule stops the start: the airports are not served either.
	dup := strings.Replace(string(good), `"iata_code": "CA"`, `"iata_code": "CX"`, 1)
	for name, content := range map[string]string{"duplicate code": dup, "not json": "not json", "empty": ""} {
		path := filepath.Join(t.TempDir(), "airlines.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, _ := newConfig(t, pilotFixture)
		cfg.Airlines.Path = path
		h := app.New(cfg)
		if err := h.Bootstrap(context.Background()); err == nil {
			_ = h.Shutdown()
			t.Errorf("%s: Bootstrap succeeded", name)
		} else if name == "duplicate code" && !strings.Contains(err.Error(), "duplicate_iata_code") {
			t.Errorf("%s: error = %v", name, err)
		}
		if h.GRPCAddr() != "" {
			t.Errorf("%s: a listener is open", name)
		}
	}
	cfg, _ := newConfig(t, pilotFixture)
	cfg.Airlines.Path = filepath.Join(t.TempDir(), "missing.json")
	if err := app.New(cfg).Bootstrap(context.Background()); err == nil {
		t.Fatal("Bootstrap succeeded with a missing airline file")
	}
}

func TestConfiguredAirlineCatalogThatIsNotLoadedIsNotReady(t *testing.T) {
	cfg, _ := newConfig(t, pilotFixture)
	cfg.Airlines.Path = pilotSeed
	h := app.New(cfg)
	statuses := h.Check(context.Background())
	if len(statuses) != 2 || statuses[1].Name != app.AirlineProbe || statuses[1].Ready {
		t.Fatalf("statuses = %+v", statuses)
	}
}
