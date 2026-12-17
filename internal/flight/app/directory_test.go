package app_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/flight/airportdir/airportdirtest"
	"github.com/kongken/mono/internal/flight/app"
	"github.com/kongken/mono/internal/flight/config"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/platform/servicetoken"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
)

type dirStack struct {
	*stack
	dir flightv1.AirportDirectoryServiceClient
}

// startWithDirectory boots the service the way main does, with a global directory version at path
// (not configured when empty).
func startWithDirectory(t *testing.T, path string) *dirStack {
	t.Helper()
	return startWithDirectoryConfig(t, func(c *config.AppConfig) { c.AirportDirectory.Path = path })
}

// startWithDirectoryConfig is startWithDirectory for any airport_directory setting.
func startWithDirectoryConfig(t *testing.T, mutate func(*config.AppConfig)) *dirStack {
	t.Helper()
	cfg, keys := newConfig(t, pilotFixture)
	mutate(cfg)
	h := app.New(cfg)
	if err := h.Bootstrap(context.Background()); err != nil {
		t.Fatalf("a global directory problem must never fail the start: %v", err)
	}
	t.Cleanup(func() { _ = h.Shutdown() })
	signer := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: keys.Private}
	conn := dial(t, h.GRPCAddr(), grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(signer, "flight")))
	s := &stack{h: h, keys: keys, conn: conn, airport: flightv1.NewAirportServiceClient(conn), system: flightv1.NewSystemServiceClient(conn)}
	return &dirStack{stack: s, dir: flightv1.NewAirportDirectoryServiceClient(conn)}
}

func ids(as []*flightv1.DirectoryAirport) string {
	var out []string
	for _, a := range as {
		out = append(out, a.GetSourceId())
	}
	return strings.Join(out, ",")
}

// pilotStillWorks asserts the previous behaviour: pilot airports, readiness and the airline contract.
func (s *dirStack) pilotStillWorks(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	got, err := s.airport.GetAirport(ctx, iata("HKG"))
	if err != nil || got.GetAirport().GetIcaoCode() != "VHHH" {
		t.Fatalf("pilot GetAirport = %v %v", got, err)
	}
	list, err := s.airport.ListAirports(ctx, &flightv1.ListAirportsRequest{})
	if err != nil || list.GetTotalMatches() != 6 {
		t.Fatalf("pilot ListAirports = %v %v", list, err)
	}
	st, err := s.system.GetStatus(ctx, &flightv1.GetStatusRequest{})
	if err != nil || !st.GetReady() || len(st.GetDependencies()) != 1 || st.GetDependencies()[0].GetName() != app.CatalogProbe {
		t.Fatalf("status = %v %v", st, err)
	}
	r := gin.New()
	s.h.Routes(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "directory") {
		t.Fatalf("/readyz = %d %s", w.Code, w.Body)
	}
	if _, err := flightv1.NewAirlineServiceClient(s.conn).GetAirline(ctx, airlineIATA("CX")); code(err) != codes.FailedPrecondition {
		t.Fatalf("airline contract changed: %v", err)
	}
}

func TestWithoutADirectoryTheServiceBehavesAsBefore(t *testing.T) {
	s := startWithDirectory(t, "")
	ctx := context.Background()
	if _, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{}); code(err) != codes.FailedPrecondition {
		t.Fatalf("search = %v", err)
	}
	if _, err := s.dir.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: "1"}); code(err) != codes.FailedPrecondition {
		t.Fatalf("detail = %v", err)
	}
	info, err := s.dir.GetDirectoryInfo(ctx, &flightv1.GetDirectoryInfoRequest{})
	if err != nil || info.GetState() != flightv1.DirectoryState_DIRECTORY_STATE_NOT_CONFIGURED || info.GetInfo() != nil {
		t.Fatalf("info = %v %v", info, err)
	}
	// Malformed input is still the caller's mistake, configured or not.
	if _, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{PageSize: -1}); code(err) != codes.InvalidArgument {
		t.Fatalf("negative page size = %v", err)
	}
	s.pilotStillWorks(t)
}

func TestADamagedVersionIsNotServedAndDoesNotAffectTheService(t *testing.T) {
	files := airportdirtest.Files(t, airportdirtest.Standard())
	files["airports.ndjson"] = append(files["airports.ndjson"], []byte("{}\n")...) // digest no longer matches
	for name, path := range map[string]string{
		"digest mismatch":   airportdirtest.WriteFiles(t, files),
		"missing directory": filepath.Join(t.TempDir(), "absent"),
		"empty directory":   t.TempDir(),
	} {
		t.Run(name, func(t *testing.T) {
			s := startWithDirectory(t, path)
			ctx := context.Background()
			if _, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Query: "a"}); code(err) != codes.Unavailable {
				t.Fatalf("search = %v, want UNAVAILABLE (never an empty answer)", err)
			}
			if _, err := s.dir.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: "1"}); code(err) != codes.Unavailable {
				t.Fatalf("detail = %v", err)
			}
			info, err := s.dir.GetDirectoryInfo(ctx, &flightv1.GetDirectoryInfoRequest{})
			if err != nil || info.GetState() != flightv1.DirectoryState_DIRECTORY_STATE_UNAVAILABLE || info.GetInfo() != nil {
				t.Fatalf("info = %v %v", info, err)
			}
			s.pilotStillWorks(t)
		})
	}
}

func TestSearchOverTheWire(t *testing.T) {
	s := startWithDirectory(t, airportdirtest.Write(t, airportdirtest.Standard()))
	ctx := context.Background()
	s.pilotStillWorks(t)
	all, passenger := airportdirtest.StandardCounts()

	info, err := s.dir.GetDirectoryInfo(ctx, &flightv1.GetDirectoryInfoRequest{})
	if err != nil || info.GetState() != flightv1.DirectoryState_DIRECTORY_STATE_READY ||
		int(info.GetInfo().GetAirportCount()) != all || int(info.GetInfo().GetDefaultScopeAirportCount()) != passenger ||
		len(info.GetInfo().GetSnapshotId()) != 64 || len(info.GetInfo().GetSources()) != 3 {
		t.Fatalf("info = %v %v", info, err)
	}

	// Default scope: scheduled-service, not closed.
	def, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{PageSize: 100})
	if err != nil || int(def.GetTotalMatches()) != passenger || len(def.GetAirports()) != 100 || def.GetNextPageToken() == "" {
		t.Fatalf("default scope = total %d page %d err %v", def.GetTotalMatches(), len(def.GetAirports()), err)
	}
	if def.GetInfo().GetSnapshotId() != info.GetInfo().GetSnapshotId() {
		t.Fatal("answers must carry the snapshot identity")
	}

	// Explicit full scope reaches the closed airport, the heliport and the airport without codes.
	for _, tc := range []struct{ query, want string }{{"gamma", "3"}, {"delta", "4"}, {"epsilon", "5"}, {"hotel", "11"}, {"zürich", "9"}} {
		if r, _ := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Query: tc.query}); r.GetTotalMatches() != 0 {
			t.Errorf("%q leaked into the default scope", tc.query)
		}
		r, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Query: tc.query, Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL})
		if err != nil || ids(r.GetAirports()) != tc.want || r.GetAirports()[0].GetInDefaultScope() {
			t.Errorf("%q in full scope = %v %v", tc.query, ids(r.GetAirports()), err)
		}
	}

	// A combined filter is an intersection, not the shorter posting list alone.
	if r, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Code: "DUP", CountryCode: "XX"}); err != nil || r.GetTotalMatches() != 0 || len(r.GetAirports()) != 0 {
		t.Fatalf("DUP in XX = %v %v", ids(r.GetAirports()), err)
	}
	if r, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Code: "dup", CountryCode: "yy"}); err != nil || ids(r.GetAirports()) != "7" {
		t.Fatalf("DUP in YY = %v %v", ids(r.GetAirports()), err)
	}

	// One code on two airports: both candidates come back, in a stable order.
	dup, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Code: "dup", CodeField: flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IATA})
	if err != nil || ids(dup.GetAirports()) != "6,7" || dup.GetTotalMatches() != 2 || dup.GetNextPageToken() != "" {
		t.Fatalf("DUP = %v %v", ids(dup.GetAirports()), err)
	}
	if a := dup.GetAirports()[0]; a.GetCountryName() != "Zedland" || a.GetRegionName() != "Zed North" || !a.GetInDefaultScope() || a.GetScheduledService() != "yes" {
		t.Fatalf("record = %v", a)
	}
	// A GPS code that equals another airport's ICAO code is never reported as ICAO.
	icaoHit, _ := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Code: "ZAAA", Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL})
	if ids(icaoHit.GetAirports()) != "1" {
		t.Fatalf("ZAAA = %v", ids(icaoHit.GetAirports()))
	}
	gps, _ := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Code: "ZAAA", CodeField: flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_GPS, Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL})
	if ids(gps.GetAirports()) != "1,8" {
		t.Fatalf("ZAAA as GPS = %v", ids(gps.GetAirports()))
	}

	// No result is an empty page, not an error.
	none, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Query: "no such place"})
	if err != nil || len(none.GetAirports()) != 0 || none.GetTotalMatches() != 0 || none.GetNextPageToken() != "" {
		t.Fatalf("no result = %v %v", none, err)
	}

	// Detail by source id, in every scope.
	for id, want := range map[string]string{"3": "Gamma Closed", "5": "Epsilon Field", "1": "Alpha International"} {
		d, err := s.dir.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: id})
		if err != nil || d.GetAirport().GetName() != want || d.GetInfo().GetSnapshotId() != info.GetInfo().GetSnapshotId() {
			t.Errorf("detail %s = %v %v", id, d, err)
		}
	}
	if _, err := s.dir.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: "424242"}); code(err) != codes.NotFound {
		t.Errorf("unknown id = %v", err)
	}
	for _, bad := range []string{"", "0", "007", "x", "-1"} {
		if _, err := s.dir.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: bad}); code(err) != codes.InvalidArgument {
			t.Errorf("source_id %q = %v", bad, err)
		}
	}
}

func TestPagingOverTheWire(t *testing.T) {
	s := startWithDirectory(t, airportdirtest.Write(t, airportdirtest.Standard()))
	ctx := context.Background()
	all, _ := airportdirtest.StandardCounts()
	req := &flightv1.SearchDirectoryAirportsRequest{Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, PageSize: 9}
	seen := map[string]bool{}
	pages, snapshot := 0, ""
	for {
		r, err := s.dir.SearchDirectoryAirports(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.GetAirports()) > 9 || int(r.GetTotalMatches()) != all {
			t.Fatalf("page %d: %d airports, total %d", pages, len(r.GetAirports()), r.GetTotalMatches())
		}
		if snapshot != "" && snapshot != r.GetInfo().GetSnapshotId() {
			t.Fatal("snapshot changed between pages")
		}
		snapshot = r.GetInfo().GetSnapshotId()
		for _, a := range r.GetAirports() {
			if seen[a.GetSourceId()] {
				t.Fatalf("%s repeated", a.GetSourceId())
			}
			seen[a.GetSourceId()] = true
		}
		pages++
		if r.GetNextPageToken() == "" {
			break
		}
		req.PageToken = r.GetNextPageToken()
	}
	if len(seen) != all || pages != (all+8)/9 {
		t.Fatalf("saw %d of %d airports in %d pages", len(seen), all, pages)
	}

	// A token continues only the query it came from.
	first, _ := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Query: "bulk", PageSize: 3})
	token := first.GetNextPageToken()
	if token == "" {
		t.Fatal("expected a continuation")
	}
	for name, change := range map[string]func(*flightv1.SearchDirectoryAirportsRequest){
		"other text":    func(r *flightv1.SearchDirectoryAirportsRequest) { r.Query = "tie" },
		"other country": func(r *flightv1.SearchDirectoryAirportsRequest) { r.CountryCode = "YY" },
		"other scope": func(r *flightv1.SearchDirectoryAirportsRequest) {
			r.Scope = flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL
		},
	} {
		r := &flightv1.SearchDirectoryAirportsRequest{Query: "bulk", PageSize: 3, PageToken: token}
		change(r)
		if _, err := s.dir.SearchDirectoryAirports(ctx, r); code(err) != codes.FailedPrecondition {
			t.Errorf("%s: token reuse = %v", name, err)
		}
	}
	// The page size is free to change between pages.
	if r, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Query: "bulk", PageSize: 10, PageToken: token}); err != nil || len(r.GetAirports()) != 10 {
		t.Fatalf("resized page = %v %v", r, err)
	}
	if _, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Query: "bulk", PageToken: "garbage!"}); code(err) != codes.InvalidArgument {
		t.Errorf("garbage token = %v", err)
	}
	if _, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Query: "bulk", PageToken: strings.Repeat("a", 300)}); code(err) != codes.InvalidArgument {
		t.Errorf("oversized token = %v", err)
	}
}

func TestATokenFromAnotherSnapshotNeedsARestart(t *testing.T) {
	a := startWithDirectory(t, airportdirtest.Write(t, airportdirtest.Standard()))
	changed := append(airportdirtest.Standard(), airportdirtest.Airport{ID: "999", Ident: "NEW", Type: "small_airport", Name: "Bulk Newcomer", Scheduled: "yes", Country: "YY", Region: "YY-1"})
	b := startWithDirectory(t, airportdirtest.Write(t, changed))
	req := &flightv1.SearchDirectoryAirportsRequest{Query: "bulk", PageSize: 3}
	r, err := a.dir.SearchDirectoryAirports(context.Background(), req)
	if err != nil || r.GetNextPageToken() == "" {
		t.Fatal(r, err)
	}
	req.PageToken = r.GetNextPageToken()
	if _, err := b.dir.SearchDirectoryAirports(context.Background(), req); code(err) != codes.FailedPrecondition {
		t.Fatalf("token from the previous snapshot = %v", err)
	}
	req.PageToken = ""
	if r, err := b.dir.SearchDirectoryAirports(context.Background(), req); err != nil || r.GetNextPageToken() == "" {
		t.Fatalf("restarting on the new snapshot = %v %v", r, err)
	}
}

func TestSearchValidatesInput(t *testing.T) {
	s := startWithDirectory(t, airportdirtest.Write(t, airportdirtest.Standard()))
	ctx := context.Background()
	for name, req := range map[string]*flightv1.SearchDirectoryAirportsRequest{
		"negative page size": {PageSize: -1},
		"long query":         {Query: strings.Repeat("x", 101)},
		"bad country":        {CountryCode: "ZZZ"},
		"bad region":         {RegionCode: "no spaces"},
		"too many types":     {AirportTypes: strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",")},
		"bad type":           {AirportTypes: []string{"x y"}},
		"long code":          {Code: strings.Repeat("A", 21)},
		"bad code":           {Code: "A B"},
		"field without code": {CodeField: flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IATA},
		"unknown scope":      {Scope: 99},
		"unknown code field": {Code: "AAA", CodeField: 99},
	} {
		if _, err := s.dir.SearchDirectoryAirports(ctx, req); code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The page size is bounded: asking for more than the maximum returns at most the maximum.
	r, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, PageSize: 100000})
	if err != nil || len(r.GetAirports()) != 100 || r.GetNextPageToken() == "" {
		t.Fatalf("oversized page size = %d airports %v", len(r.GetAirports()), err)
	}
	if r, _ := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{}); len(r.GetAirports()) != 50 {
		t.Fatalf("default page size = %d", len(r.GetAirports()))
	}
	if r, _ := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{AirportTypes: []string{"seaplane_base"}, Query: "zürich"}); len(r.GetAirports()) != 0 {
		t.Fatalf("a seaplane base in the default scope: %v", ids(r.GetAirports()))
	}
	if r, _ := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{AirportTypes: []string{"seaplane_base"}, Query: "zürich", Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL}); ids(r.GetAirports()) != "9" {
		t.Fatalf("type filter = %v", ids(r.GetAirports()))
	}
}

func TestDirectoryCallsNeedAValidBFFCredential(t *testing.T) {
	s := startWithDirectory(t, airportdirtest.Write(t, airportdirtest.Standard()))
	bare := flightv1.NewAirportDirectoryServiceClient(dial(t, s.h.GRPCAddr()))
	ctx := context.Background()
	if _, err := bare.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("unsigned search = %v", err)
	}
	if _, err := bare.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: "1"}); code(err) != codes.Unauthenticated {
		t.Fatalf("unsigned detail = %v", err)
	}
	if _, err := bare.GetDirectoryInfo(ctx, &flightv1.GetDirectoryInfoRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("unsigned info = %v", err)
	}
	signer := &servicetoken.Signer{Issuer: "tripmap-bff", KID: "k1", Key: s.keys.Private}
	wrong := flightv1.NewAirportDirectoryServiceClient(dial(t, s.h.GRPCAddr(), grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(signer, "filesrv"))))
	if _, err := wrong.SearchDirectoryAirports(as("u1"), &flightv1.SearchDirectoryAirportsRequest{}); code(err) != codes.Unauthenticated {
		t.Fatalf("token for another audience = %v", err)
	}
	// A signed credential without a subject is enough, like the other anonymous methods.
	if _, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{}); err != nil {
		t.Fatalf("signed anonymous search = %v", err)
	}
}

func TestDirectoryHasNoHTTPSurface(t *testing.T) {
	s := startWithDirectory(t, airportdirtest.Write(t, airportdirtest.Standard()))
	gin.SetMode(gin.TestMode)
	r := gin.New()
	s.h.Routes(r)
	for _, path := range []string{"/airports", "/directory", "/flight.v1.AirportDirectoryService/SearchDirectoryAirports"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, w.Code)
		}
	}
	if n := len(r.Routes()); n != 2 {
		t.Fatalf("%d HTTP routes, want only /ping and /readyz", n)
	}
}

// TestOfficialSampleOverTheWire is the manual scale smoke over gRPC against a version imported from
// the three official OurAirports tables (docs/flight/airport-directory.md). It is skipped unless
// AIRPORTDIR_VERSION names that directory, so CI never needs the data.
func TestOfficialSampleOverTheWire(t *testing.T) {
	path := os.Getenv("AIRPORTDIR_VERSION")
	if path == "" {
		t.Skip("AIRPORTDIR_VERSION is not set; skipping the official-size check")
	}
	s := startWithDirectory(t, path)
	ctx := context.Background()
	info, err := s.dir.GetDirectoryInfo(ctx, &flightv1.GetDirectoryInfoRequest{})
	if err != nil || info.GetState() != flightv1.DirectoryState_DIRECTORY_STATE_READY {
		t.Fatalf("info = %v %v", info, err)
	}
	t.Logf("snapshot %s: %d airports, %d in the default scope", info.GetInfo().GetSnapshotId(), info.GetInfo().GetAirportCount(), info.GetInfo().GetDefaultScopeAirportCount())
	hkg, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Code: "HKG"})
	if err != nil || len(hkg.GetAirports()) != 1 || hkg.GetAirports()[0].GetIcaoCode() != "VHHH" {
		t.Fatalf("HKG = %v %v", hkg, err)
	}
	// Exhaust the full scope in maximum pages: every record exactly once.
	req := &flightv1.SearchDirectoryAirportsRequest{Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, PageSize: 100}
	seen, pages := map[string]bool{}, 0
	for {
		r, err := s.dir.SearchDirectoryAirports(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range r.GetAirports() {
			if seen[a.GetSourceId()] {
				t.Fatalf("%s repeated", a.GetSourceId())
			}
			seen[a.GetSourceId()] = true
		}
		pages++
		if r.GetNextPageToken() == "" {
			break
		}
		req.PageToken = r.GetNextPageToken()
	}
	if int32(len(seen)) != info.GetInfo().GetAirportCount() {
		t.Fatalf("paged %d of %d records", len(seen), info.GetInfo().GetAirportCount())
	}
	t.Logf("full scope exhausted in %d pages of 100: %d unique records", pages, len(seen))
}

// bootstrapBounded starts the service and fails (instead of hanging) when the start does not
// finish: a directory problem must never block the synchronous start of the old service.
func startWithDirectoryBounded(t *testing.T, path string) *dirStack {
	t.Helper()
	done := make(chan *dirStack, 1)
	go func() { done <- startWithDirectory(t, path) }()
	select {
	case s := <-done:
		return s
	case <-time.After(15 * time.Second):
		t.Fatal("the service start hangs on the directory")
		return nil
	}
}

func TestSpecialFilesInTheVersionNeverBlockOrReplaceTheOldService(t *testing.T) {
	// report.json replaced by a link to the original bytes kept elsewhere.
	linked := airportdirtest.Write(t, airportdirtest.Standard())
	original := filepath.Join(t.TempDir(), "report.json")
	if err := os.Rename(filepath.Join(linked, "report.json"), original); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(original, filepath.Join(linked, "report.json")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	cases := map[string]string{"symlinked report.json": linked}
	if fifo := fifoVersion(t); fifo != "" {
		cases["report.json is a FIFO without a writer"] = fifo
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			s := startWithDirectoryBounded(t, path)
			ctx := context.Background()
			info, err := s.dir.GetDirectoryInfo(ctx, &flightv1.GetDirectoryInfoRequest{})
			if err != nil || info.GetState() != flightv1.DirectoryState_DIRECTORY_STATE_UNAVAILABLE {
				t.Fatalf("info = %v %v", info, err)
			}
			if _, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{}); code(err) != codes.Unavailable {
				t.Fatalf("search = %v", err)
			}
			s.pilotStillWorks(t)
		})
	}
}

func TestPageTokenErrorsOverTheWire(t *testing.T) {
	big := startWithDirectory(t, airportdirtest.Write(t, airportdirtest.Standard()))
	tiny := startWithDirectory(t, airportdirtest.Write(t, airportdirtest.Standard()[:2]))
	ctx := context.Background()
	req := &flightv1.SearchDirectoryAirportsRequest{Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, PageSize: 13}
	r, err := big.dir.SearchDirectoryAirports(ctx, req)
	if err != nil || r.GetNextPageToken() == "" {
		t.Fatal(r, err)
	}
	// The token continues after rank 12, which a two-row snapshot does not have: still a stale
	// token (start again), not a malformed one.
	req.PageToken = r.GetNextPageToken()
	if _, err := tiny.dir.SearchDirectoryAirports(ctx, req); code(err) != codes.FailedPrecondition {
		t.Fatalf("token of another snapshot = %v, want FAILED_PRECONDITION", err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(r.GetNextPageToken())
	var parts map[string]any
	if err := json.Unmarshal(raw, &parts); err != nil {
		t.Fatal(err)
	}
	encode := func(mutate func(map[string]any)) string {
		m := map[string]any{}
		for k, v := range parts {
			m[k] = v
		}
		mutate(m)
		b, _ := json.Marshal(m)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	for name, tok := range map[string]string{
		"missing position": encode(func(m map[string]any) { delete(m, "a") }),
		"null position":    encode(func(m map[string]any) { m["a"] = nil }),
	} {
		req.PageToken = tok
		if _, err := big.dir.SearchDirectoryAirports(ctx, req); code(err) != codes.InvalidArgument {
			t.Errorf("%s = %v, want INVALID_ARGUMENT", name, err)
		}
		if _, err := tiny.dir.SearchDirectoryAirports(ctx, req); code(err) != codes.InvalidArgument {
			t.Errorf("%s on another snapshot = %v, want INVALID_ARGUMENT", name, err)
		}
	}
	// An explicit position 0 is legal: the page after the first record.
	req.PageToken = encode(func(m map[string]any) { m["a"] = 0 })
	zero, err := big.dir.SearchDirectoryAirports(ctx, req)
	if err != nil || len(zero.GetAirports()) != 13 {
		t.Fatalf("explicit 0 = %v %v", zero, err)
	}
	req.PageToken = ""
	first, _ := big.dir.SearchDirectoryAirports(ctx, req)
	if zero.GetAirports()[0].GetSourceId() != first.GetAirports()[1].GetSourceId() {
		t.Fatal("position 0 must continue after the first record")
	}
}
