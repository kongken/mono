package airportdbimport_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kongken/mono/internal/flight/airportdbimport"
	"github.com/kongken/mono/internal/flight/airportdbtest"
	"github.com/kongken/mono/internal/flight/airportdir/airportdirtest"
)

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return c
}

func open(t *testing.T, s *airportdbtest.Schema) *airportdbimport.Store {
	t.Helper()
	st, err := airportdbimport.Open(s.ImporterDSN)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// versionA is the shared fixture; versionB is the same data with one more airport, so it is another
// snapshot.
func versionA(t *testing.T) string { return airportdirtest.Write(t, airportdirtest.Standard()) }
func versionB(t *testing.T) string {
	as := append(airportdirtest.Standard(), airportdirtest.Airport{ID: "500", Ident: "ZNEW", Type: "large_airport",
		Name: "Newer Field", Scheduled: "yes", IATA: "NEW", ICAO: "ZNEW", Country: "ZZ", Region: "ZZ-1"})
	return airportdirtest.Write(t, as)
}

func activeSnapshot(t *testing.T, s *airportdbtest.Schema) string {
	t.Helper()
	c, err := pgx.Connect(ctx(t), s.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	var id string
	err = c.QueryRow(ctx(t), `SELECT v.snapshot_id FROM flight_directory_active a JOIN flight_directory_versions v ON v.id = a.version_id`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestImportStoresAnIndependentVersionAndPublishesNothing(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	st := open(t, s)
	rep, err := st.Import(ctx(t), versionA(t), 0)
	if err != nil {
		t.Fatal(err)
	}
	all, passenger := airportdirtest.StandardCounts()
	if !rep.Created || rep.Airports != all || rep.DefaultScope != passenger || rep.Countries != 4 || rep.Regions != 3 {
		t.Fatalf("report = %+v", rep)
	}
	if got := s.Count(t, `SELECT count(*) FROM flight_directory_airports WHERE version_id = $1`, rep.VersionID); got != all {
		t.Fatalf("stored airports = %d, want %d", got, all)
	}
	if got := s.Count(t, `SELECT count(*) FROM flight_directory_airports WHERE version_id = $1 AND in_default_scope`, rep.VersionID); got != passenger {
		t.Fatalf("stored default scope = %d, want %d", got, passenger)
	}
	if got := s.Count(t, `SELECT count(*) FROM flight_directory_countries WHERE version_id = $1`, rep.VersionID); got != 4 {
		t.Fatalf("countries = %d", got)
	}
	// The import login does not own the tables, yet the planner statistics are refreshed (through the owner's function).
	if rep.AnalyzeNote != "done" || rep.TableBytes == 0 || rep.IndexBytes == 0 ||
		s.Count(t, `SELECT reltuples::int FROM pg_class WHERE relname = 'flight_directory_airports' AND relnamespace = current_schema()::regnamespace`) != all {
		t.Fatalf("statistics after the import: %q, %d table bytes", rep.AnalyzeNote, rep.TableBytes)
	}
	// Importing never publishes: nothing is served until an operator publishes.
	if s.Count(t, `SELECT count(*) FROM flight_directory_active`) != 0 || s.Count(t, `SELECT count(*) FROM flight_directory_publications`) != 0 {
		t.Fatal("an import changed what is published")
	}
	// Records the source, the version and the closed and code-less records the source has.
	if got := s.Count(t, `SELECT count(*) FROM flight_directory_airports WHERE version_id = $1 AND type = 'closed'`, rep.VersionID); got != 1 {
		t.Fatalf("closed airports kept = %d", got)
	}
	if got := s.Count(t, `SELECT count(*) FROM flight_directory_airports WHERE version_id = $1 AND iata_code = '' AND icao_code = ''`, rep.VersionID); got == 0 {
		t.Fatal("airports without codes must be kept")
	}
	if got := s.Count(t, `SELECT count(*) FROM flight_directory_airports WHERE version_id = $1 AND iata_key IS NULL`, rep.VersionID); got == 0 {
		t.Fatal("a missing code must be NULL in its key column")
	}
	if got := s.Count(t, `SELECT count(*) FROM flight_directory_versions WHERE sources @> '[{"table":"airports","license":"Public Domain","retrieved_at":"2026-12-14"}]'`); got != 1 {
		t.Fatal("the source, license and download date must be stored with the version")
	}
}

// The statistics function is the one thing the import group may run as the owner: the read-only group may not.
func TestOnlyTheImportGroupMayRefreshStatistics(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	for name, dsn := range map[string]string{"reader": s.ReaderDSN, "importer": s.ImporterDSN} {
		c, err := pgx.Connect(ctx(t), dsn)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Exec(ctx(t), `SELECT flight_directory_analyze()`)
		c.Close(context.Background())
		if (name == "importer") != (err == nil) {
			t.Errorf("%s: SELECT flight_directory_analyze() = %v", name, err)
		}
	}
}

func TestImportingAgainIsIdempotent(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	st := open(t, s)
	dir := versionA(t)
	first, err := st.Import(ctx(t), dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.Import(ctx(t), dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if second.Created || second.VersionID != first.VersionID || second.SnapshotID != first.SnapshotID {
		t.Fatalf("second import = %+v, first %+v", second, first)
	}
	if s.Count(t, `SELECT count(*) FROM flight_directory_versions`) != 1 ||
		s.Count(t, `SELECT count(*) FROM flight_directory_airports`) != first.Airports {
		t.Fatal("a repeated import must not write again")
	}
	// Another snapshot is another version next to it.
	other, err := st.Import(ctx(t), versionB(t), 0)
	if err != nil || !other.Created || other.VersionID == first.VersionID {
		t.Fatalf("other = %+v %v", other, err)
	}
	if s.Count(t, `SELECT count(*) FROM flight_directory_versions`) != 2 {
		t.Fatal("two snapshots, two versions")
	}
}

func TestAVersionThatDoesNotVerifyIsNotImported(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	st := open(t, s)
	files := airportdirtest.Files(t, airportdirtest.Standard())
	files["airports.ndjson"] = append(files["airports.ndjson"], '\n') // the digest in the manifest no longer matches
	if _, err := st.Import(ctx(t), airportdirtest.WriteFiles(t, files), 0); err == nil || !strings.Contains(err.Error(), "does not verify") {
		t.Fatalf("err = %v", err)
	}
	if _, err := st.Import(ctx(t), filepath.Join(t.TempDir(), "absent"), 0); err == nil {
		t.Fatal("a missing directory must fail")
	}
	if s.Count(t, `SELECT count(*) FROM flight_directory_versions`) != 0 {
		t.Fatal("a version that does not verify left rows behind")
	}
}

// A failure in the middle of the bulk load leaves nothing visible and does not change the published version.
func TestFailedImportLeavesNoVersionAndKeepsThePublishedOne(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	st := open(t, s)
	a, err := st.Import(ctx(t), versionA(t), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Publish(ctx(t), a.SnapshotID, "test"); err != nil {
		t.Fatal(err)
	}
	// A trigger makes the database refuse one row halfway through the copy.
	s.Exec(t, `CREATE FUNCTION flight_test_refuse() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.id = 500 THEN RAISE EXCEPTION 'refused by the test'; END IF; RETURN NEW; END $$`)
	s.Exec(t, `CREATE TRIGGER flight_test_refuse BEFORE INSERT ON flight_directory_airports FOR EACH ROW EXECUTE FUNCTION flight_test_refuse()`)
	dirB := versionB(t)
	if _, err := st.Import(ctx(t), dirB, 0); err == nil || !strings.Contains(err.Error(), "refused by the test") {
		t.Fatalf("err = %v", err)
	}
	if s.Count(t, `SELECT count(*) FROM flight_directory_versions`) != 1 ||
		s.Count(t, `SELECT count(*) FROM flight_directory_airports`) != a.Airports ||
		s.Count(t, `SELECT count(*) FROM flight_directory_countries`) != a.Countries {
		t.Fatal("a failed import left a half-written version")
	}
	if got := activeSnapshot(t, s); got != a.SnapshotID {
		t.Fatalf("published = %s, a failed import must not change it", got)
	}
	// The same import succeeds once the cause is gone.
	s.Exec(t, `DROP TRIGGER flight_test_refuse ON flight_directory_airports`)
	b, err := st.Import(ctx(t), dirB, 0)
	if err != nil || !b.Created {
		t.Fatalf("retry = %+v %v", b, err)
	}
}

func TestConcurrentImportsOfOneSnapshotWriteItOnce(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	dir := versionA(t)
	const n = 6
	reports := make([]airportdbimport.ImportReport, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := open(t, s)
			<-start
			reports[i], errs[i] = st.Import(ctx(t), dir, 0)
		}()
	}
	close(start)
	wg.Wait()
	created := 0
	for i := range reports {
		if errs[i] != nil {
			t.Fatalf("import %d: %v", i, errs[i])
		}
		if reports[i].Created {
			created++
		}
		if reports[i].VersionID != reports[0].VersionID {
			t.Fatalf("imports disagree on the version: %+v", reports)
		}
	}
	if created != 1 {
		t.Fatalf("%d imports wrote the version, want exactly one", created)
	}
	if s.Count(t, `SELECT count(*) FROM flight_directory_versions`) != 1 ||
		s.Count(t, `SELECT count(*) FROM flight_directory_airports`) != reports[0].Airports {
		t.Fatal("concurrent imports duplicated rows")
	}
}

func TestConcurrentImportsOfDifferentSnapshotsStayIndependent(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	dirs := []string{versionA(t), versionB(t)}
	var wg sync.WaitGroup
	for _, d := range dirs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := open(t, s).Import(ctx(t), d, 0); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	all, _ := airportdirtest.StandardCounts()
	if s.Count(t, `SELECT count(*) FROM flight_directory_versions`) != 2 ||
		s.Count(t, `SELECT count(*) FROM flight_directory_airports`) != 2*all+1 {
		t.Fatal("each snapshot must hold exactly its own rows")
	}
	if s.Count(t, `SELECT count(*) FROM flight_directory_airports a WHERE rank >= (SELECT airport_count FROM flight_directory_versions v WHERE v.id = a.version_id)`) != 0 {
		t.Fatal("ranks must stay within their own version")
	}
}

func TestPublishAndRollback(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	st := open(t, s)
	a, err := st.Import(ctx(t), versionA(t), 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.Import(ctx(t), versionB(t), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Rollback(ctx(t), "test"); !errors.Is(err, airportdbimport.ErrNothingPublished) {
		t.Fatalf("rollback with nothing published = %v", err)
	}
	if _, err := st.Publish(ctx(t), strings.Repeat("0", 64), "test"); !errors.Is(err, airportdbimport.ErrNotImported) {
		t.Fatalf("publish of an unknown snapshot = %v", err)
	}
	if activeSnapshot(t, s) != "" {
		t.Fatal("a refused publish must not publish anything")
	}

	r, err := st.Publish(ctx(t), a.SnapshotID, "alice")
	if err != nil || r.Action != "publish" || r.PreviousSnapshot != "" || activeSnapshot(t, s) != a.SnapshotID {
		t.Fatalf("first publish = %+v %v", r, err)
	}
	if _, err := st.Rollback(ctx(t), "test"); !errors.Is(err, airportdbimport.ErrNoPrevious) {
		t.Fatalf("rollback of the first version = %v", err)
	}
	if r, err := st.Publish(ctx(t), a.SnapshotID, "alice"); err != nil || r.Action != "noop" {
		t.Fatalf("publishing the published version = %+v %v", r, err)
	}
	if s.Count(t, `SELECT count(*) FROM flight_directory_publications`) != 1 {
		t.Fatal("a no-op publish must not be logged as a change")
	}
	r, err = st.Publish(ctx(t), b.SnapshotID, "alice")
	if err != nil || r.Action != "publish" || r.PreviousSnapshot != a.SnapshotID || activeSnapshot(t, s) != b.SnapshotID {
		t.Fatalf("switch to B = %+v %v", r, err)
	}
	r, err = st.Rollback(ctx(t), "bob")
	if err != nil || r.Action != "rollback" || r.SnapshotID != a.SnapshotID || activeSnapshot(t, s) != a.SnapshotID {
		t.Fatalf("rollback = %+v %v", r, err)
	}
	// Rolling back again returns to where it came from.
	r, err = st.Rollback(ctx(t), "bob")
	if err != nil || r.SnapshotID != b.SnapshotID || activeSnapshot(t, s) != b.SnapshotID {
		t.Fatalf("second rollback = %+v %v", r, err)
	}
	if s.Count(t, `SELECT count(*) FROM flight_directory_publications WHERE actor = 'bob' AND action = 'rollback'`) != 2 {
		t.Fatal("rollbacks must be logged with their actor")
	}
	status, err := st.Status(ctx(t))
	if err != nil || len(status) != 2 || !status[0].Published || status[1].Published || status[0].SnapshotID != b.SnapshotID {
		t.Fatalf("status = %+v %v", status, err)
	}
}

func TestAnIncompleteVersionIsNeverPublished(t *testing.T) {
	for name, damage := range map[string]string{
		"missing airport":       `DELETE FROM flight_directory_airports WHERE version_id = $1 AND id = 1`,
		"missing region":        `DELETE FROM flight_directory_regions WHERE version_id = $1`,
		"missing country":       `DELETE FROM flight_directory_countries WHERE version_id = $1 AND code = 'ZZ'`,
		"gap in the ranks":      `UPDATE flight_directory_airports SET rank = rank + 1000 WHERE version_id = $1 AND id = 500`,
		"default scope changed": `UPDATE flight_directory_airports SET scheduled_service = 'no', in_default_scope = false WHERE version_id = $1 AND id = 1`,
	} {
		t.Run(name, func(t *testing.T) {
			s := airportdbtest.NewSchema(t)
			st := open(t, s)
			a, err := st.Import(ctx(t), versionA(t), 0)
			if err != nil {
				t.Fatal(err)
			}
			b, err := st.Import(ctx(t), versionB(t), 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.Publish(ctx(t), a.SnapshotID, "test"); err != nil {
				t.Fatal(err)
			}
			s.Exec(t, damage, b.VersionID)
			if _, err := st.Publish(ctx(t), b.SnapshotID, "test"); !errors.Is(err, airportdbimport.ErrIncomplete) {
				t.Fatalf("publishing the damaged version = %v", err)
			}
			if got := activeSnapshot(t, s); got != a.SnapshotID {
				t.Fatalf("published = %s, a refused publish must not change it", got)
			}
			if s.Count(t, `SELECT count(*) FROM flight_directory_publications`) != 1 {
				t.Fatal("a refused publish must not be logged as a change")
			}
			// Re-importing does not paper over it either: the stored version is proven complete or refused.
			if _, err := st.Import(ctx(t), versionB(t), 0); !errors.Is(err, airportdbimport.ErrIncomplete) {
				t.Fatalf("importing over the damaged version = %v", err)
			}
		})
	}
}

func TestConcurrentPublishesKeepAConsistentHistory(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	st := open(t, s)
	a, _ := st.Import(ctx(t), versionA(t), 0)
	b, _ := st.Import(ctx(t), versionB(t), 0)
	if _, err := st.Publish(ctx(t), a.SnapshotID, "seed"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			snap := a.SnapshotID
			if i%2 == 0 {
				snap = b.SnapshotID
			}
			if _, err := open(t, s).Publish(ctx(t), snap, fmt.Sprint("w", i)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	// Every change names the version it replaced, so the log is one unbroken chain ending at the published version.
	c, err := pgx.Connect(ctx(t), s.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	rows, err := c.Query(ctx(t), `SELECT version_id, previous_version_id FROM flight_directory_publications ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var prev *int64
	n := 0
	for rows.Next() {
		var v int64
		var p *int64
		if err := rows.Scan(&v, &p); err != nil {
			t.Fatal(err)
		}
		if (prev == nil) != (p == nil) || (prev != nil && *prev != *p) {
			t.Fatalf("publication %d replaces %v, but the version before it was %v", n, p, prev)
		}
		if p != nil && *p == v {
			t.Fatal("a publication that replaces a version with itself must be a no-op, not a row")
		}
		prev = &v
		n++
	}
	rows.Close()
	var active int64
	if err := c.QueryRow(ctx(t), `SELECT version_id FROM flight_directory_active`).Scan(&active); err != nil || prev == nil || *prev != active {
		t.Fatalf("the log ends at %v but %d is published (%v)", prev, active, err)
	}
	if n < 2 || n > 13 {
		t.Fatalf("%d publications", n)
	}
}

func TestLoginsKeepImportAndReadSeparate(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	st := open(t, s)
	a, err := st.Import(ctx(t), versionA(t), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Publish(ctx(t), a.SnapshotID, "test"); err != nil {
		t.Fatal(err)
	}
	try := func(dsn, sql string) error {
		c, err := pgx.Connect(ctx(t), dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close(context.Background())
		_, err = c.Exec(ctx(t), sql)
		return err
	}
	// The read-only login reads and nothing else.
	if err := try(s.ReaderDSN, `SELECT count(*) FROM flight_directory_airports`); err != nil {
		t.Fatalf("reader cannot read: %v", err)
	}
	for _, sql := range []string{
		`INSERT INTO flight_directory_active (singleton, version_id) VALUES (true, 1) ON CONFLICT DO NOTHING`,
		`UPDATE flight_directory_active SET version_id = version_id`,
		`UPDATE flight_directory_airports SET name = 'x'`,
		`DELETE FROM flight_directory_airports`,
		`TRUNCATE flight_directory_airports`,
		`SELECT count(*) FROM flight_directory_publications`,
		`CREATE TABLE flight_directory_evil (id int)`,
	} {
		if err := try(s.ReaderDSN, sql); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("reader must be refused %q, got %v", sql, err)
		}
	}
	// The import login writes new versions and moves the pointer; it deletes and truncates nothing.
	for _, sql := range []string{
		`DELETE FROM flight_directory_airports`,
		`DELETE FROM flight_directory_versions`,
		`DELETE FROM flight_directory_active`,
		`TRUNCATE flight_directory_airports`,
		`UPDATE flight_directory_airports SET name = 'x'`,
		`UPDATE flight_directory_versions SET airport_count = 1`,
		`DROP TABLE flight_directory_airports`,
	} {
		if err := try(s.ImporterDSN, sql); err == nil || !strings.Contains(err.Error(), "permission denied") && !strings.Contains(err.Error(), "must be owner") {
			t.Errorf("importer must be refused %q, got %v", sql, err)
		}
	}
}

func TestVersionDirectoryFromAFileLayoutOtherThanTheImporterIsRefused(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	st := open(t, s)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Import(ctx(t), dir, 0); err == nil {
		t.Fatal("a directory without the artifact files must be refused")
	}
}

func TestIDsBeyondBigintAreRefusedBeforeAnyWrite(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	st := open(t, s)
	as := append(airportdirtest.Standard(), airportdirtest.Airport{ID: "9223372036854775808", Ident: "ZBIG", Type: "small_airport",
		Name: "Too Big", Scheduled: "no", Country: "ZZ", Region: "ZZ-1"})
	if _, err := st.Import(ctx(t), airportdirtest.Write(t, as), 0); err == nil || !strings.Contains(err.Error(), "bigint") {
		t.Fatalf("err = %v", err)
	}
	if s.Count(t, `SELECT count(*) FROM flight_directory_versions`) != 0 {
		t.Fatal("rows were written for a refused version")
	}
}

func TestOpenRefusesAnUnparsableDSNWithoutEchoingTheSecret(t *testing.T) {
	_, err := airportdbimport.Open("postgres://user:s3cret-pw@host:notaport/db")
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "s3cret-pw") {
		t.Fatalf("the error leaks the password: %v", err)
	}
}
