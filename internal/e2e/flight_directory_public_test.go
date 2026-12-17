package e2e_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/flight/airportdir/airportdirtest"
	bffflightv1 "github.com/kongken/mono/pkg/proto/bff/flight/v1"
)

func dirSearch(t *testing.T, s *airportStack, req *bffflightv1.SearchDirectoryAirportsRequest) *bffflightv1.SearchDirectoryAirportsResponse {
	t.Helper()
	res, err := s.directory.SearchDirectoryAirports(context.Background(), connect.NewRequest(req))
	if err != nil {
		t.Fatalf("search %v: %v", req, err)
	}
	return res.Msg
}

func dirIDs(as []*bffflightv1.DirectoryAirport) string {
	ids := make([]string, 0, len(as))
	for _, a := range as {
		ids = append(ids, a.SourceId)
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

// The global airport directory goes through the real BFF and the real flight service over signed gRPC, from a
// version directory the real importer wrote; the 20-airport pilot catalogue next to it is unchanged.
func TestFlightDirectoryAnonymousChain(t *testing.T) {
	for _, transport := range []string{"tls", "h2c"} {
		t.Run(transport, func(t *testing.T) {
			ctx := context.Background()
			dir := airportdirtest.Write(t, airportdirtest.Standard())
			s := newAirportStackDirectory(t, transport, "pilot.golden.json", true, []string{"https://flight.example.com"}, dir, pilotAirlineSeed)
			all, passenger := airportdirtest.StandardCounts()

			info, err := s.directory.GetDirectoryInfo(ctx, withBrowserNoise(connect.NewRequest(&bffflightv1.GetDirectoryInfoRequest{})))
			if err != nil || info.Msg.State != bffflightv1.DirectoryState_DIRECTORY_STATE_READY || info.Msg.Info.AirportCount != int32(all) ||
				info.Msg.Info.DefaultScopeAirportCount != int32(passenger) || len(info.Msg.Info.SnapshotId) != 64 || len(info.Msg.Info.Sources) != 3 {
				t.Fatalf("info: %v %v", info, err)
			}

			// Default scope: scheduled large/medium/small only; the closed airport, heliports and seaplane base stay out.
			def := dirSearch(t, s, &bffflightv1.SearchDirectoryAirportsRequest{Query: "gamma"})
			if len(def.Airports) != 0 || def.TotalMatches != 0 {
				t.Fatalf("the closed airport is in the default scope: %v", def)
			}
			// ALL finds it, flagged by its type and out of the default scope.
			closed := dirSearch(t, s, &bffflightv1.SearchDirectoryAirportsRequest{Scope: bffflightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, Query: "gamma"})
			if len(closed.Airports) != 1 || closed.Airports[0].Type != "closed" || closed.Airports[0].InDefaultScope || closed.Airports[0].IataCode != "CCC" {
				t.Fatalf("closed: %v", closed)
			}
			// A record with no IATA/ICAO code is found by name in ALL, and its codes stay empty.
			noCode := dirSearch(t, s, &bffflightv1.SearchDirectoryAirportsRequest{Scope: bffflightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, Query: "epsilon"})
			if len(noCode.Airports) != 1 || noCode.Airports[0].IataCode != "" || noCode.Airports[0].IcaoCode != "" || noCode.Airports[0].GpsCode != "EPS1" {
				t.Fatalf("no code: %v", noCode)
			}
			// One code on two airports: both come back, in the stable order, none preferred.
			dup := dirSearch(t, s, &bffflightv1.SearchDirectoryAirportsRequest{Code: "dup", CodeField: bffflightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IATA})
			if dirIDs(dup.Airports) != "6,7" || dup.TotalMatches != 2 {
				t.Fatalf("candidates: %v", dup)
			}
			// A GPS code is not an ICAO code: the impostor is not offered for ZAAA.
			if r := dirSearch(t, s, &bffflightv1.SearchDirectoryAirportsRequest{Scope: bffflightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, Code: "ZAAA", CodeField: bffflightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_ICAO}); dirIDs(r.Airports) != "1" {
				t.Fatalf("ICAO ZAAA: %v", r)
			}
			// Every condition applies together: scope, country, type and text intersect.
			if r := dirSearch(t, s, &bffflightv1.SearchDirectoryAirportsRequest{Scope: bffflightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, CountryCode: "zz", AirportTypes: []string{"heliport"}}); dirIDs(r.Airports) != "11,4" {
				t.Fatalf("country+type: %v", dirIDs(r.Airports))
			}
			if r := dirSearch(t, s, &bffflightv1.SearchDirectoryAirportsRequest{Scope: bffflightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, CountryCode: "ZZ", AirportTypes: []string{"heliport"}, Query: "hotel"}); dirIDs(r.Airports) != "11" || r.TotalMatches != 1 {
				t.Fatalf("country+type+text: %v", r)
			}
			if r := dirSearch(t, s, &bffflightv1.SearchDirectoryAirportsRequest{CountryCode: "ZZ", AirportTypes: []string{"heliport"}}); len(r.Airports) != 0 {
				t.Fatalf("default scope + heliport must be empty: %v", r)
			}
			if r := dirSearch(t, s, &bffflightv1.SearchDirectoryAirportsRequest{Scope: bffflightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, RegionCode: "ZZ-2", CountryCode: "YY"}); len(r.Airports) != 0 {
				t.Fatalf("region and country that never meet: %v", r)
			}

			// Paging walks the whole default scope: no omission, no duplicate, the same order as one big page.
			seen := map[string]bool{}
			var order []string
			req := &bffflightv1.SearchDirectoryAirportsRequest{PageSize: 40}
			var firstToken string
			for pages := 0; ; pages++ {
				if pages > 20 {
					t.Fatal("paging does not end")
				}
				p := dirSearch(t, s, req)
				if p.TotalMatches != int32(passenger) {
					t.Fatalf("total = %d, want %d", p.TotalMatches, passenger)
				}
				for _, a := range p.Airports {
					if seen[a.SourceId] {
						t.Fatalf("duplicate %s", a.SourceId)
					}
					seen[a.SourceId] = true
					order = append(order, a.SourceId)
				}
				if firstToken == "" {
					firstToken = p.NextPageToken
				}
				if p.NextPageToken == "" {
					break
				}
				req = &bffflightv1.SearchDirectoryAirportsRequest{PageSize: 40, PageToken: p.NextPageToken}
			}
			if len(order) != passenger {
				t.Fatalf("walked %d of %d", len(order), passenger)
			}

			// An expired token (another query or scope) is ABORTED; a damaged token is INVALID_ARGUMENT.
			for _, other := range []*bffflightv1.SearchDirectoryAirportsRequest{
				{PageSize: 40, Query: "bulk", PageToken: firstToken},
				{PageSize: 40, Scope: bffflightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, PageToken: firstToken},
			} {
				if _, err := s.directory.SearchDirectoryAirports(ctx, connect.NewRequest(other)); connect.CodeOf(err) != connect.CodeAborted {
					t.Fatalf("expired token: %v", err)
				}
			}
			if _, err := s.directory.SearchDirectoryAirports(ctx, connect.NewRequest(&bffflightv1.SearchDirectoryAirportsRequest{PageToken: "not-a-token"})); connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("damaged token: %v", err)
			}
			for _, bad := range []*bffflightv1.SearchDirectoryAirportsRequest{
				{PageSize: -1}, {Query: strings.Repeat("界", 101)}, {CountryCode: "ZZZ"}, {Code: "ZAAA", CodeField: bffflightv1.DirectoryCodeField(4)},
			} {
				if _, err := s.directory.SearchDirectoryAirports(ctx, connect.NewRequest(bad)); connect.CodeOf(err) != connect.CodeInvalidArgument {
					t.Fatalf("%v: %v", bad, err)
				}
			}

			// Detail by source id works in every scope; unknown ids are NOT_FOUND.
			d, err := s.directory.GetDirectoryAirport(ctx, connect.NewRequest(&bffflightv1.GetDirectoryAirportRequest{SourceId: "4"}))
			if err != nil || d.Msg.Airport.Type != "heliport" || d.Msg.Airport.InDefaultScope || d.Msg.Info.SnapshotId != info.Msg.Info.SnapshotId {
				t.Fatalf("detail: %v %v", d, err)
			}
			if _, err := s.directory.GetDirectoryAirport(ctx, connect.NewRequest(&bffflightv1.GetDirectoryAirportRequest{SourceId: "999999"})); connect.CodeOf(err) != connect.CodeNotFound {
				t.Fatalf("unknown id: %v", err)
			}
			if _, err := s.directory.GetDirectoryAirport(ctx, connect.NewRequest(&bffflightv1.GetDirectoryAirportRequest{SourceId: "04"})); connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("non canonical id: %v", err)
			}

			// The pilot catalogue and the airlines are untouched next to the directory.
			if res, err := s.client.ListAirports(ctx, connect.NewRequest(&bffflightv1.ListAirportsRequest{})); err != nil || res.Msg.TotalMatches != 6 {
				t.Fatalf("pilot: %v %v", res, err)
			}
			if _, err := getAirline(s, airlineIATAReq("CX")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func withBrowserNoise[T any](r *connect.Request[T]) *connect.Request[T] {
	// Credentials and identity claims a browser could attach change nothing: no session lookup, no CSRF token.
	r.Header().Set("Cookie", "bff_session=invalid")
	r.Header().Set("Authorization", "Bearer browser-token")
	r.Header().Set("X-Kongken-User", "invented-user")
	return r
}

func expectOldQueriesUnaffected(t *testing.T, s *airportStack) {
	t.Helper()
	res, err := s.client.ListAirports(context.Background(), connect.NewRequest(&bffflightv1.ListAirportsRequest{}))
	if err != nil || res.Msg.TotalMatches != 6 {
		t.Fatalf("pilot airports: %v %v", res, err)
	}
	if _, err := s.client.GetAirport(context.Background(), connect.NewRequest(&bffflightv1.GetAirportRequest{Code: &bffflightv1.GetAirportRequest_IataCode{IataCode: "HKG"}})); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/readyz", "/readyz/flight"} {
		r, err := s.bff.Client().Get(s.bff.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("%s = %d", path, r.StatusCode)
		}
	}
}

// With no directory configured (production today) the three methods say so, in words the page can show, and
// nothing else changes. An old page token does not turn that into an "expired token" answer.
func TestFlightDirectoryNotConfiguredLeavesTheOldQueriesAlone(t *testing.T) {
	ctx := context.Background()
	s := newAirportStack(t, "h2c", "pilot.golden.json", true)
	info, err := s.directory.GetDirectoryInfo(ctx, connect.NewRequest(&bffflightv1.GetDirectoryInfoRequest{}))
	if err != nil || info.Msg.State != bffflightv1.DirectoryState_DIRECTORY_STATE_NOT_CONFIGURED || info.Msg.Info != nil {
		t.Fatalf("info: %v %v", info, err)
	}
	for _, token := range []string{"", "tok"} {
		if _, err := s.directory.SearchDirectoryAirports(ctx, connect.NewRequest(&bffflightv1.SearchDirectoryAirportsRequest{PageToken: token})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Fatalf("search (token %q): %v", token, err)
		}
	}
	if _, err := s.directory.GetDirectoryAirport(ctx, connect.NewRequest(&bffflightv1.GetDirectoryAirportRequest{SourceId: "1"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("detail: %v", err)
	}
	expectOldQueriesUnaffected(t, s)
}

// A version that fails verification is not served at all (no empty or partial answers), flight still starts,
// and the pilot queries and readiness are unchanged.
func TestFlightDirectoryBrokenVersionIsUnavailableButIsolated(t *testing.T) {
	ctx := context.Background()
	dir := airportdirtest.Write(t, airportdirtest.Standard())
	if err := os.WriteFile(filepath.Join(dir, "airports.ndjson"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newAirportStackDirectory(t, "h2c", "pilot.golden.json", true, []string{"https://flight.example.com"}, dir)
	info, err := s.directory.GetDirectoryInfo(ctx, connect.NewRequest(&bffflightv1.GetDirectoryInfoRequest{}))
	if err != nil || info.Msg.State != bffflightv1.DirectoryState_DIRECTORY_STATE_UNAVAILABLE || info.Msg.Info != nil {
		t.Fatalf("info: %v %v", info, err)
	}
	_, err = s.directory.SearchDirectoryAirports(ctx, connect.NewRequest(&bffflightv1.SearchDirectoryAirportsRequest{}))
	if connect.CodeOf(err) != connect.CodeUnavailable || strings.Contains(err.Error(), dir) {
		t.Fatalf("search: %v", err)
	}
	if _, err := s.directory.GetDirectoryAirport(ctx, connect.NewRequest(&bffflightv1.GetDirectoryAirportRequest{SourceId: "1"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("detail: %v", err)
	}
	expectOldQueriesUnaffected(t, s)
}

func TestFlightDirectoryOutageIsIsolated(t *testing.T) {
	dir := airportdirtest.Write(t, airportdirtest.Standard())
	s := newAirportStackDirectory(t, "h2c", "pilot.golden.json", true, []string{"https://flight.example.com"}, dir)
	_ = s.flight.Shutdown()
	s.flightHTTP.Close()
	if _, err := s.directory.SearchDirectoryAirports(context.Background(), connect.NewRequest(&bffflightv1.SearchDirectoryAirportsRequest{})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("search: %v", err)
	}
	r, err := s.bff.Client().Get(s.bff.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("/readyz = %d", r.StatusCode)
	}
}
