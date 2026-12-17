package app_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/kongken/mono/internal/flight/airportdbimport"
	"github.com/kongken/mono/internal/flight/airportdbtest"
	"github.com/kongken/mono/internal/flight/airportdir/airportdirtest"
	"github.com/kongken/mono/internal/flight/config"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"
)

func startWithPostgres(t *testing.T, dsn string) *dirStack {
	t.Helper()
	return startWithDirectoryConfig(t, func(c *config.AppConfig) {
		c.AirportDirectory.Backend = config.DirectoryPostgres
		c.AirportDirectory.Postgres = config.DirectoryPostgresConfig{DSN: dsn, QueryTimeout: 2 * time.Second}
	})
}

// published imports and publishes the airports into the schema and returns the version directory.
func published(t *testing.T, s *airportdbtest.Schema, airports []airportdirtest.Airport) (dir, snapshot string) {
	t.Helper()
	store, err := airportdbimport.Open(s.ImporterDSN)
	if err != nil {
		t.Fatal(err)
	}
	dir = airportdirtest.Write(t, airports)
	rep, err := store.Import(context.Background(), dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Publish(context.Background(), rep.SnapshotID, "test"); err != nil {
		t.Fatal(err)
	}
	return dir, rep.SnapshotID
}

// The database backend answers exactly what the default snapshot backend answers for the same version:
// the same messages, field for field.
func TestPostgresBackendAnswersLikeTheSnapshotBackend(t *testing.T) {
	schema := airportdbtest.NewSchema(t)
	dir, snapshot := published(t, schema, airportdirtest.Standard())
	mem := startWithDirectory(t, dir)
	db := startWithPostgres(t, schema.ReaderDSN)
	ctx := context.Background()
	all := flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL

	for name, req := range map[string]*flightv1.SearchDirectoryAirportsRequest{
		"default scope":      {PageSize: 100},
		"full scope":         {Scope: all, PageSize: 100},
		"text":               {Query: "alpha"},
		"closed in full":     {Query: "gamma", Scope: all},
		"combined":           {Code: "dup", CountryCode: "yy"},
		"candidates":         {Code: "dup", CodeField: flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IATA},
		"gps is not icao":    {Code: "ZAAA", CodeField: flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_GPS, Scope: all},
		"region and types":   {RegionCode: "ZZ-1", AirportTypes: []string{"heliport", "closed"}, Scope: all},
		"no result":          {Query: "no such place"},
		"first small page":   {Scope: all, PageSize: 3},
		"default page size":  {Scope: all},
		"oversized pagesize": {Scope: all, PageSize: 100000},
	} {
		want, werr := mem.dir.SearchDirectoryAirports(ctx, req)
		got, gerr := db.dir.SearchDirectoryAirports(ctx, req)
		if werr != nil || gerr != nil || !proto.Equal(want, got) {
			t.Errorf("%s: memory %v %v\ndatabase %v %v", name, want, werr, got, gerr)
		}
	}
	for _, id := range []string{"1", "3", "5", "10", "11", "424242", "0", "007"} {
		want, werr := mem.dir.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: id})
		got, gerr := db.dir.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: id})
		if code(werr) != code(gerr) || (werr == nil && !proto.Equal(want, got)) {
			t.Errorf("detail %s: memory %v %v\ndatabase %v %v", id, want, werr, got, gerr)
		}
	}
	info, err := db.dir.GetDirectoryInfo(ctx, &flightv1.GetDirectoryInfoRequest{})
	if err != nil || info.GetState() != flightv1.DirectoryState_DIRECTORY_STATE_READY || info.GetInfo().GetSnapshotId() != snapshot {
		t.Fatalf("info = %v %v", info, err)
	}
	wantInfo, _ := mem.dir.GetDirectoryInfo(ctx, &flightv1.GetDirectoryInfoRequest{})
	if !proto.Equal(info, wantInfo) {
		t.Fatalf("info differs:\nmemory   %v\ndatabase %v", wantInfo, info)
	}

	// Whole listings page by page, and the validation, are the same too.
	walk := func(s *dirStack) []string {
		req := &flightv1.SearchDirectoryAirportsRequest{Scope: all, PageSize: 9}
		var pages []string
		for {
			r, err := s.dir.SearchDirectoryAirports(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			pages = append(pages, ids(r.GetAirports())+"|"+r.GetNextPageToken())
			if r.GetNextPageToken() == "" {
				return pages
			}
			req.PageToken = r.GetNextPageToken()
		}
	}
	w, g := walk(mem), walk(db)
	if len(w) != len(g) {
		t.Fatalf("%d pages vs %d", len(w), len(g))
	}
	for i := range w {
		if w[i] != g[i] {
			t.Fatalf("page %d: memory %s, database %s", i, w[i], g[i])
		}
	}
	for _, req := range []*flightv1.SearchDirectoryAirportsRequest{{PageSize: -1}, {CountryCode: "ZZZ"}, {Scope: 99}, {PageToken: "garbage!"}} {
		if _, err := db.dir.SearchDirectoryAirports(ctx, req); code(err) != codes.InvalidArgument {
			t.Errorf("%v = %v", req, err)
		}
	}
	db.pilotStillWorks(t)
}

func TestPublishingAndRollingBackSwitchesTheRunningServiceWithoutARestart(t *testing.T) {
	schema := airportdbtest.NewSchema(t)
	_, first := published(t, schema, airportdirtest.Standard())
	db := startWithPostgres(t, schema.ReaderDSN)
	ctx := context.Background()
	req := &flightv1.SearchDirectoryAirportsRequest{Query: "bulk", PageSize: 3}
	r1, err := db.dir.SearchDirectoryAirports(ctx, req)
	if err != nil || r1.GetNextPageToken() == "" || r1.GetInfo().GetSnapshotId() != first {
		t.Fatalf("first version = %v %v", r1, err)
	}

	store, _ := airportdbimport.Open(schema.ImporterDSN)
	changed := append(airportdirtest.Standard(), airportdirtest.Airport{ID: "999", Ident: "NEW", Type: "small_airport",
		Name: "Bulk Newcomer", Scheduled: "yes", Country: "YY", Region: "YY-1"})
	rep, err := store.Import(ctx, airportdirtest.Write(t, changed), 0)
	if err != nil {
		t.Fatal(err)
	}
	// Importing alone changes nothing a reader sees.
	if r, err := db.dir.SearchDirectoryAirports(ctx, req); err != nil || r.GetInfo().GetSnapshotId() != first || r.GetTotalMatches() != r1.GetTotalMatches() {
		t.Fatalf("after the import = %v %v", r, err)
	}
	if _, err := store.Publish(ctx, rep.SnapshotID, "test"); err != nil {
		t.Fatal(err)
	}
	r2, err := db.dir.SearchDirectoryAirports(ctx, req)
	if err != nil || r2.GetInfo().GetSnapshotId() != rep.SnapshotID || r2.GetTotalMatches() != r1.GetTotalMatches()+1 {
		t.Fatalf("after the publish = %v %v", r2, err)
	}
	// A token of the previous version needs a fresh start; the new version's own token works.
	cont := &flightv1.SearchDirectoryAirportsRequest{Query: "bulk", PageSize: 3, PageToken: r1.GetNextPageToken()}
	if _, err := db.dir.SearchDirectoryAirports(ctx, cont); code(err) != codes.FailedPrecondition {
		t.Fatalf("token of the previous version = %v", err)
	}
	cont.PageToken = r2.GetNextPageToken()
	if r, err := db.dir.SearchDirectoryAirports(ctx, cont); err != nil || r.GetInfo().GetSnapshotId() != rep.SnapshotID {
		t.Fatalf("token of the current version = %v %v", r, err)
	}
	if d, err := db.dir.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: "999"}); err != nil || d.GetAirport().GetName() != "Bulk Newcomer" {
		t.Fatalf("detail of the new airport = %v %v", d, err)
	}

	if _, err := store.Rollback(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	r3, err := db.dir.SearchDirectoryAirports(ctx, req)
	if err != nil || !proto.Equal(r3, r1) {
		t.Fatalf("after the rollback = %v %v, want the first answer again %v", r3, err, r1)
	}
	if _, err := db.dir.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: "999"}); code(err) != codes.NotFound {
		t.Fatalf("the rolled-back airport = %v", err)
	}
}

// Readers walking a listing while an operator keeps switching versions never see a mixed page: each
// page is complete for the version it names, a walk either finishes on one version or is told to restart.
func TestWalkingWhileVersionsSwitchNeverMixesVersions(t *testing.T) {
	schema := airportdbtest.NewSchema(t)
	_, a := published(t, schema, airportdirtest.Standard())
	changed := append(airportdirtest.Standard(), airportdirtest.Airport{ID: "999", Ident: "NEW", Type: "small_airport",
		Name: "Bulk Newcomer", Scheduled: "yes", Country: "YY", Region: "YY-1"})
	store, _ := airportdbimport.Open(schema.ImporterDSN)
	repB, err := store.Import(context.Background(), airportdirtest.Write(t, changed), 0)
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[string]int{a: len(airportdirtest.Standard()), repB.SnapshotID: len(airportdirtest.Standard()) + 1}
	db := startWithPostgres(t, schema.ReaderDSN)

	stop := make(chan struct{})
	var pub sync.WaitGroup
	pub.Add(1)
	go func() {
		defer pub.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			snap := a
			if i%2 == 0 {
				snap = repB.SnapshotID
			}
			if _, err := store.Publish(context.Background(), snap, "switcher"); err != nil {
				t.Error(err)
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
	}()
	var wg sync.WaitGroup
	completed, restarted := 0, 0
	var mu sync.Mutex
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for round := 0; round < 25; round++ {
				req := &flightv1.SearchDirectoryAirportsRequest{Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, PageSize: 30}
				seen, snapshot := map[string]bool{}, ""
				for {
					r, err := db.dir.SearchDirectoryAirports(context.Background(), req)
					if code(err) == codes.FailedPrecondition {
						mu.Lock()
						restarted++
						mu.Unlock()
						break // told to restart: the version changed under the walk
					}
					if err != nil {
						t.Error(err)
						return
					}
					if snapshot == "" {
						snapshot = r.GetInfo().GetSnapshotId()
					}
					if r.GetInfo().GetSnapshotId() != snapshot || int(r.GetTotalMatches()) != sizes[snapshot] {
						t.Errorf("page of %s says snapshot %s total %d", snapshot, r.GetInfo().GetSnapshotId(), r.GetTotalMatches())
						return
					}
					for _, a := range r.GetAirports() {
						if seen[a.GetSourceId()] {
							t.Errorf("%s repeated", a.GetSourceId())
							return
						}
						seen[a.GetSourceId()] = true
					}
					if r.GetNextPageToken() == "" {
						if len(seen) != sizes[snapshot] {
							t.Errorf("walk of %s saw %d of %d", snapshot, len(seen), sizes[snapshot])
						}
						mu.Lock()
						completed++
						mu.Unlock()
						break
					}
					req.PageToken = r.GetNextPageToken()
				}
			}
		}()
	}
	wg.Wait()
	close(stop)
	pub.Wait()
	if completed == 0 {
		t.Fatal("no walk finished")
	}
	t.Logf("%d complete walks and %d restarts while the version switched", completed, restarted)
}

func TestDatabaseTroublesNeverTouchThePilotServiceOrReadiness(t *testing.T) {
	ctx := context.Background()
	check := func(t *testing.T, s *dirStack) {
		t.Helper()
		start := time.Now()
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
		if _, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{PageSize: -1}); code(err) != codes.InvalidArgument {
			t.Fatalf("bad input is still the caller's mistake: %v", err)
		}
		if took := time.Since(start); took > 15*time.Second {
			t.Fatalf("failing requests took %s", took)
		}
		s.pilotStillWorks(t)
	}
	t.Run("database down", func(t *testing.T) {
		check(t, startWithPostgres(t, "postgres://flight_directory_reader@127.0.0.1:1/flight?sslmode=disable&connect_timeout=1"))
	})
	t.Run("nothing published yet", func(t *testing.T) {
		check(t, startWithPostgres(t, airportdbtest.NewSchema(t).ReaderDSN))
	})
	t.Run("schema not migrated", func(t *testing.T) {
		s := airportdbtest.NewSchema(t)
		s.Exec(t, `CREATE SCHEMA flight_empty; GRANT USAGE ON SCHEMA flight_empty TO PUBLIC`)
		defer s.Exec(t, `DROP SCHEMA flight_empty CASCADE`)
		check(t, startWithPostgres(t, s.ReaderDSNWithSearchPath("flight_empty")))
	})
	t.Run("DSN file missing", func(t *testing.T) {
		check(t, startWithDirectoryConfig(t, func(c *config.AppConfig) {
			c.AirportDirectory.Backend = config.DirectoryPostgres
			c.AirportDirectory.Postgres.DSNFile = filepath.Join(t.TempDir(), "absent")
		}))
	})
	t.Run("DSN unusable", func(t *testing.T) {
		check(t, startWithPostgres(t, "postgres://user@host:notaport/db"))
	})
}

func TestPostgresBackendReadsItsDSNFromAFile(t *testing.T) {
	schema := airportdbtest.NewSchema(t)
	published(t, schema, airportdirtest.Standard())
	file := filepath.Join(t.TempDir(), "dsn")
	if err := os.WriteFile(file, []byte(schema.ReaderDSN+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := startWithDirectoryConfig(t, func(c *config.AppConfig) {
		c.AirportDirectory.Backend = config.DirectoryPostgres
		c.AirportDirectory.Postgres.DSNFile = file
	})
	r, err := s.dir.SearchDirectoryAirports(context.Background(), &flightv1.SearchDirectoryAirportsRequest{Code: "AAA"})
	if err != nil || ids(r.GetAirports()) != "1" {
		t.Fatalf("search = %v %v", r, err)
	}
}

// A database that comes back is used again without a restart.
func TestPostgresBackendRecoversWhenTheDatabaseComesBack(t *testing.T) {
	schema := airportdbtest.NewSchema(t)
	s := startWithPostgres(t, schema.ReaderDSN)
	ctx := context.Background()
	if _, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{}); code(err) != codes.Unavailable {
		t.Fatalf("before anything is published: %v", err)
	}
	published(t, schema, airportdirtest.Standard())
	if r, err := s.dir.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{Code: "AAA"}); err != nil || ids(r.GetAirports()) != "1" {
		t.Fatalf("after the publish: %v %v", r, err)
	}
}
