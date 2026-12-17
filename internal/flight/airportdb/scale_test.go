package airportdb_test

import (
	"os"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kongken/mono/internal/flight/airportdbimport"
	"github.com/kongken/mono/internal/flight/airportdbtest"
	"github.com/kongken/mono/internal/flight/airportdir"
)

// The scale check needs a real version directory written by cmd/flight-import-ourairports from the
// three official OurAirports tables (docs/flight/airport-directory-postgres.md), and a PostgreSQL. It
// is skipped when either is missing, so CI never needs the data:
//
//	AIRPORTDIR_VERSION=~/data/ourairports-versions/2026-12-14-v1 FLIGHT_TEST_POSTGRES_DSN=... \
//	  go test ./internal/flight/airportdb -run TestScaleReport -v
func TestScaleReport(t *testing.T) {
	dir := os.Getenv("AIRPORTDIR_VERSION")
	if dir == "" {
		t.Skip("AIRPORTDIR_VERSION is not set; skipping the official-size check")
	}
	s := airportdbtest.NewSchema(t)
	store, err := airportdbimport.Open(s.ImporterDSN)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	rep, err := store.Import(bg(t), dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("snapshot %s", rep.SnapshotID)
	t.Logf("records: airports %d (default scope %d), countries %d, regions %d", rep.Airports, rep.DefaultScope, rep.Countries, rep.Regions)
	t.Logf("import total %s (load+verify %d ms, convert+insert+verify %d ms), ANALYZE %s", time.Since(start).Round(time.Millisecond), rep.LoadVerifyMillis, rep.InsertMillis, rep.AnalyzeNote)
	t.Logf("airports table %.1f MiB, indexes %.1f MiB", float64(rep.TableBytes)/(1<<20), float64(rep.IndexBytes)/(1<<20))
	reimport := time.Now()
	if again, err := store.Import(bg(t), dir, 0); err != nil || again.Created {
		t.Fatalf("second import = %+v %v", again, err)
	}
	t.Logf("repeated import (verified, nothing written): %s", time.Since(reimport).Round(time.Millisecond))
	pub := time.Now()
	if _, err := store.Publish(bg(t), rep.SnapshotID, "scale"); err != nil {
		t.Fatal(err)
	}
	t.Logf("publish (re-verified in the transaction): %s", time.Since(pub).Round(time.Millisecond))

	c, err := pgx.Connect(bg(t), s.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(bg(t))
	rows, err := c.Query(bg(t), `SELECT c.relname, pg_relation_size(c.oid) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind IN ('r', 'i') AND c.relname LIKE 'flight_directory_%' ORDER BY 2 DESC`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		var size int64
		if err := rows.Scan(&name, &size); err != nil {
			t.Fatal(err)
		}
		if size >= 1<<20 {
			t.Logf("  %-48s %7.1f MiB", name, float64(size)/(1<<20))
		}
	}
	rows.Close()
	var total int64
	_ = c.QueryRow(bg(t), `SELECT sum(pg_total_relation_size(c.oid)) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind = 'r' AND c.relname LIKE 'flight_directory_%'`).Scan(&total)
	t.Logf("all directory tables with indexes: %.1f MiB", float64(total)/(1<<20))

	reader := openReader(t, s)
	view, err := reader.Acquire(bg(t))
	if err != nil {
		t.Fatal(err)
	}
	mem, err := airportdir.Load(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	all := airportdir.ScopeAll
	for _, tc := range []struct {
		name string
		q    airportdir.Query
	}{
		{"default scope, first page", airportdir.Query{}},
		{"full scope, first page", airportdir.Query{Scope: all}},
		{"IATA HKG", airportdir.Query{Code: "HKG"}},
		{"ICAO VHHH", airportdir.Query{Code: "VHHH", CodeField: airportdir.CodeICAO}},
		{"name/city 'tokyo'", airportdir.Query{Text: "tokyo"}},
		{"name/city 'tokyo', full scope", airportdir.Query{Text: "tokyo", Scope: all}},
		{"name/city 'international'", airportdir.Query{Text: "international"}},
		{"country JP", airportdir.Query{Country: "JP"}},
		{"country US, full scope", airportdir.Query{Country: "US", Scope: all}},
		{"region US-CA, full scope", airportdir.Query{Region: "US-CA", Scope: all}},
		{"US + type heliport, full scope", airportdir.Query{Country: "US", Types: []string{"heliport"}, Scope: all}},
		{"no result", airportdir.Query{Text: "zzzzzz nothing", Scope: all}},
	} {
		// The first run warms the plan; report the median of nine.
		var took []time.Duration
		var got airportdir.Result
		for i := 0; i < 9; i++ {
			begin := time.Now()
			got, err = view.Search(bg(t), tc.q, -1, 50)
			took = append(took, time.Since(begin))
			if err != nil {
				t.Fatal(err)
			}
		}
		sort.Slice(took, func(i, j int) bool { return took[i] < took[j] })
		sameResult(t, tc.name, mem.Search(tc.q, -1, 50), got)
		t.Logf("%-34s total %6d, median %8s (min %s, max %s) - equal to the snapshot", tc.name, got.Total, took[4].Round(10*time.Microsecond), took[0].Round(10*time.Microsecond), took[8].Round(10*time.Microsecond))
	}
	begin := time.Now()
	if _, found, err := view.ByID(bg(t), "3375"); err != nil || !found {
		t.Fatal(found, err)
	}
	t.Logf("detail by source id (first call) %s", time.Since(begin).Round(10*time.Microsecond))

	// Walk the whole default scope, and the whole table, comparing every page with the snapshot.
	for _, tc := range []struct {
		name string
		q    airportdir.Query
		size int
	}{{"default scope", airportdir.Query{}, 100}, {"full scope", airportdir.Query{Scope: all}, 100}} {
		begin := time.Now()
		pages := (&env{mem: mem, view: view}).walk(t, tc.q, tc.size)
		t.Logf("walk %-13s %4d pages of %d, %s (%s per page), every page equal to the snapshot", tc.name, pages, tc.size,
			time.Since(begin).Round(time.Millisecond), (time.Since(begin) / time.Duration(pages)).Round(10*time.Microsecond))
	}
}
