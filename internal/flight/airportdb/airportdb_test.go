package airportdb_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kongken/mono/internal/flight/airportdb"
	"github.com/kongken/mono/internal/flight/airportdbimport"
	"github.com/kongken/mono/internal/flight/airportdbtest"
	"github.com/kongken/mono/internal/flight/airportdir"
	"github.com/kongken/mono/internal/flight/airportdir/airportdirtest"
)

func bg(t testing.TB) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return c
}

// env is one version, in memory (the default snapshot backend) and published in the database.
type env struct {
	s      *airportdbtest.Schema
	store  *airportdbimport.Store
	reader *airportdb.Reader
	mem    *airportdir.Directory
	view   *airportdb.View
	snap   string
}

func openReader(t testing.TB, s *airportdbtest.Schema) *airportdb.Reader {
	t.Helper()
	r, err := airportdb.Open(airportdb.Config{DSN: s.ReaderDSN})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func setup(t *testing.T, airports []airportdirtest.Airport) *env {
	t.Helper()
	s := airportdbtest.NewSchema(t)
	store, err := airportdbimport.Open(s.ImporterDSN)
	if err != nil {
		t.Fatal(err)
	}
	dir := airportdirtest.Write(t, airports)
	rep, err := store.Import(bg(t), dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Publish(bg(t), rep.SnapshotID, "test"); err != nil {
		t.Fatal(err)
	}
	mem, err := airportdir.Load(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{s: s, store: store, reader: openReader(t, s), mem: mem, snap: rep.SnapshotID}
	if e.view, err = e.reader.Acquire(bg(t)); err != nil {
		t.Fatal(err)
	}
	return e
}

func plain(m airportdir.Match) airportdir.Match {
	a := *m.Airport
	m.Airport = &a
	return m
}

func sameResult(t *testing.T, what string, want, got airportdir.Result) {
	t.Helper()
	if want.Total != got.Total || want.More != got.More || len(want.Matches) != len(got.Matches) || (len(want.Matches) > 0 && want.NextAfter != got.NextAfter) {
		t.Fatalf("%s: memory total=%d more=%v next=%d n=%d, database total=%d more=%v next=%d n=%d", what,
			want.Total, want.More, want.NextAfter, len(want.Matches), got.Total, got.More, got.NextAfter, len(got.Matches))
	}
	for i := range want.Matches {
		if w, g := plain(want.Matches[i]), plain(got.Matches[i]); !reflect.DeepEqual(w, g) {
			t.Fatalf("%s: record %d differs:\nmemory   %+v %+v\ndatabase %+v %+v", what, i, w, *w.Airport, g, *g.Airport)
		}
	}
}

// walk compares every page of a listing, and the tokens that continue it.
func (e *env) walk(t *testing.T, q airportdir.Query, pageSize int) int {
	t.Helper()
	after, pages, seen := -1, 0, 0
	for {
		what := fmt.Sprintf("%+v page size %d after %d", q, pageSize, after)
		want := e.mem.Search(q, after, pageSize)
		got, err := e.view.Search(bg(t), q, after, pageSize)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		sameResult(t, what, want, got)
		seen += len(got.Matches)
		pages++
		if !got.More {
			break
		}
		wt, gt := e.mem.PageToken(q, want.NextAfter), e.view.PageToken(q, got.NextAfter)
		if wt != gt {
			t.Fatalf("%s: tokens differ: %s vs %s", what, wt, gt)
		}
		next, err := e.view.ParsePageToken(q, gt)
		if err != nil || next != got.NextAfter {
			t.Fatalf("%s: token does not continue: %d %v", what, next, err)
		}
		after = next
		if pages > 5000 {
			t.Fatal("paging does not end")
		}
	}
	if seen != e.mem.Search(q, -1, 1).Total {
		t.Fatalf("%+v: pages hold %d records, the total says %d", q, seen, e.mem.Search(q, -1, 1).Total)
	}
	return pages
}

func TestInfoAndCountsMatchTheSnapshot(t *testing.T) {
	e := setup(t, airportdirtest.Standard())
	if !reflect.DeepEqual(e.view.Info(), e.mem.Info()) {
		t.Fatalf("info differs:\nmemory   %+v\ndatabase %+v", e.mem.Info(), e.view.Info())
	}
	if e.view.Len() != e.mem.Len() || e.view.DefaultScopeLen() != e.mem.DefaultScopeLen() {
		t.Fatalf("counts differ: %d/%d vs %d/%d", e.view.Len(), e.view.DefaultScopeLen(), e.mem.Len(), e.mem.DefaultScopeLen())
	}
	if e.view.Info().SnapshotID != e.snap {
		t.Fatal("the snapshot id is the manifest digest")
	}
}

func TestStandardFixtureQueriesAndPagingMatchTheSnapshot(t *testing.T) {
	e := setup(t, airportdirtest.Standard())
	all := airportdir.ScopeAll
	queries := []airportdir.Query{
		{}, {Scope: all},
		// the default scope of ordinary scheduled airports, and the explicit full scope
		{Text: "alpha"}, {Text: "  BETA   regional "}, {Text: "ville"}, {Text: "zürich"}, {Text: "zürich", Scope: all},
		{Text: "tie"}, {Text: "bulk 00", Scope: all}, {Text: "zzzz nothing", Scope: all},
		// combined filters
		{Country: "yy", Region: "YY-1"}, {Country: "ZZ", Types: []string{"medium_airport", "heliport"}, Scope: all},
		{Country: "ZZ", Types: []string{"heliport"}}, {Country: "ZZ", Types: []string{"heliport"}, Scope: all},
		{Region: "ZZ-1", Text: "a", Scope: all}, {Country: "QQ", Scope: all}, {Country: "XX", Scope: all},
		{Types: []string{"seaplane_base", "closed"}, Scope: all}, {Types: []string{"small_airport"}},
		// codes: candidates for one code, GPS and local codes never stand in for ICAO
		{Code: "DUP"}, {Code: "dup", CodeField: airportdir.CodeIATA}, {Code: "ZAAA"}, {Code: "ZAAA", CodeField: airportdir.CodeICAO},
		{Code: "ZAAA", CodeField: airportdir.CodeGPS, Scope: all}, {Code: "zaaa", Scope: all}, {Code: "ZH04", Scope: all},
		{Code: "ZH04", CodeField: airportdir.CodeGPS, Scope: all}, {Code: "H4", CodeField: airportdir.CodeLocal, Scope: all},
		{Code: "EP1", Scope: all}, {Code: "EP1", CodeField: airportdir.CodeLocal, Scope: all},
		{Code: "ZZ-0008", CodeField: airportdir.CodeIdent, Scope: all}, {Code: "HHH", Scope: all}, {Code: "HHH"},
		{Code: "AAA", Country: "ZZ", Text: "alpha"}, {Code: "DUP", Country: "ZZ"}, {Code: "DUP", Country: "YY", Region: "YY-1"},
		{Code: "NOPE"},
	}
	for _, q := range queries {
		for _, size := range []int{1, 4, 100} {
			e.walk(t, q, size)
		}
	}
	// Same-code candidates are all returned, not one.
	got, err := e.view.Search(bg(t), airportdir.Query{Code: "DUP"}, -1, 10)
	if err != nil || len(got.Matches) != 2 || got.Total != 2 {
		t.Fatalf("DUP = %+v %v", got, err)
	}
}

func TestDetailByIDMatchesTheSnapshot(t *testing.T) {
	e := setup(t, airportdirtest.Standard())
	for _, a := range airportdirtest.Standard() {
		want, ok := e.mem.ByID(a.ID)
		got, found, err := e.view.ByID(bg(t), a.ID)
		if err != nil || !ok || !found {
			t.Fatalf("id %s: %v %v %v", a.ID, ok, found, err)
		}
		if !reflect.DeepEqual(plain(want), plain(got)) {
			t.Fatalf("id %s differs:\nmemory   %+v\ndatabase %+v", a.ID, *want.Airport, *got.Airport)
		}
	}
	for _, id := range []string{"0", "9999", "01", "+1", "-1", "abc", "", " 1", "1 ", "18446744073709551615", "9223372036854775808", "9223372036854775807"} {
		if _, found, err := e.view.ByID(bg(t), id); err != nil || found {
			t.Fatalf("id %q: found=%v err=%v", id, found, err)
		}
	}
	// The ambiguous country (two reference rows) stays unnamed in both backends.
	if m, _, _ := e.view.ByID(bg(t), "10"); m.CountryName != "" || m.RegionName != "" {
		t.Fatalf("ambiguous country resolved: %+v", m)
	}
	if m, _, _ := e.view.ByID(bg(t), "1"); m.CountryName != "Zedland" || m.RegionName != "Zed North" {
		t.Fatalf("names = %q %q", m.CountryName, m.RegionName)
	}
}

func TestTokensAreBoundToTheVersionAndTheQuery(t *testing.T) {
	e := setup(t, airportdirtest.Standard())
	q := airportdir.Query{Text: "bulk"}
	res, _ := e.view.Search(bg(t), q, -1, 10)
	tok := e.view.PageToken(q, res.NextAfter)
	if after, err := e.view.ParsePageToken(q, tok); err != nil || after != res.NextAfter {
		t.Fatalf("own token: %d %v", after, err)
	}
	// A token minted by the in-memory directory of the same snapshot works on the database, and back.
	if after, err := e.view.ParsePageToken(q, e.mem.PageToken(q, 7)); err != nil || after != 7 {
		t.Fatalf("memory token on the database: %d %v", after, err)
	}
	if _, err := e.mem.ParsePageToken(q, tok); err != nil {
		t.Fatalf("database token on memory: %v", err)
	}
	if _, err := e.view.ParsePageToken(airportdir.Query{Text: "other"}, tok); !errors.Is(err, airportdir.ErrStaleToken) {
		t.Fatalf("another query: %v", err)
	}
	if _, err := e.view.ParsePageToken(q, e.view.PageToken(q, e.view.Len())); !errors.Is(err, airportdir.ErrBadToken) {
		t.Fatalf("position beyond the version: %v", err)
	}
	for _, bad := range []string{"", "!!!", "e30"} {
		if _, err := e.view.ParsePageToken(q, bad); !errors.Is(err, airportdir.ErrBadToken) {
			t.Fatalf("token %q: %v", bad, err)
		}
	}
}

func TestSwitchingTheVersionLeavesRunningViewsConsistent(t *testing.T) {
	e := setup(t, airportdirtest.Standard())
	q := airportdir.Query{Text: "bulk"}
	res, _ := e.view.Search(bg(t), q, -1, 10)
	tok := e.view.PageToken(q, res.NextAfter)

	other := append(airportdirtest.Standard(), airportdirtest.Airport{ID: "500", Ident: "ZNEW", Type: "large_airport",
		Name: "Bulk Newest", Scheduled: "yes", IATA: "NEW", Country: "ZZ", Region: "ZZ-1"})
	rep, err := e.store.Import(bg(t), airportdirtest.Write(t, other), 0)
	if err != nil {
		t.Fatal(err)
	}
	// Importing does not change what readers see.
	v, err := e.reader.Acquire(bg(t))
	if err != nil || v.Info().SnapshotID != e.snap {
		t.Fatalf("after the import the published version is %v %v", v, err)
	}
	if _, err := e.store.Publish(bg(t), rep.SnapshotID, "test"); err != nil {
		t.Fatal(err)
	}
	// The view acquired before the switch still answers from the old version, completely.
	old, err := e.view.Search(bg(t), q, -1, 1000)
	if err != nil || old.Total != e.mem.Search(q, -1, 1).Total {
		t.Fatalf("old view after the switch: %+v %v", old, err)
	}
	// A new request sees the new version, and the old token no longer applies to it.
	nv, err := e.reader.Acquire(bg(t))
	if err != nil || nv.Info().SnapshotID != rep.SnapshotID || nv.Len() != e.view.Len()+1 {
		t.Fatalf("new view: %v %v", nv, err)
	}
	if _, err := nv.ParsePageToken(q, tok); !errors.Is(err, airportdir.ErrStaleToken) {
		t.Fatalf("a token of the previous version: %v", err)
	}
	if m, found, _ := nv.ByID(bg(t), "500"); !found || m.Name != "Bulk Newest" {
		t.Fatalf("new version detail = %+v %v", m, found)
	}
	// Rolling back switches readers back, with the first version's own tokens valid again.
	if _, err := e.store.Rollback(bg(t), "test"); err != nil {
		t.Fatal(err)
	}
	back, err := e.reader.Acquire(bg(t))
	if err != nil || back.Info().SnapshotID != e.snap {
		t.Fatalf("after the rollback: %v %v", back, err)
	}
	if _, err := back.ParsePageToken(q, tok); err != nil {
		t.Fatalf("the token of the restored version: %v", err)
	}
}

func TestNothingPublishedIsAnErrorNotAnEmptyAnswer(t *testing.T) {
	s := airportdbtest.NewSchema(t)
	r := openReader(t, s)
	if _, err := r.Acquire(bg(t)); !errors.Is(err, airportdb.ErrNoActiveVersion) {
		t.Fatalf("err = %v", err)
	}
	// An imported but unpublished version is not served either.
	store, _ := airportdbimport.Open(s.ImporterDSN)
	if _, err := store.Import(bg(t), airportdirtest.Write(t, airportdirtest.Standard()), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Acquire(bg(t)); !errors.Is(err, airportdb.ErrNoActiveVersion) {
		t.Fatalf("err = %v", err)
	}
}

func TestADatabaseThatIsDownFailsTheRequestAndRecovers(t *testing.T) {
	// A port nobody listens on: opening never fails, each request fails fast, nothing panics.
	r, err := airportdb.Open(airportdb.Config{DSN: "postgres://flight_directory_reader@127.0.0.1:1/flight?sslmode=disable&connect_timeout=1", QueryTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	start := time.Now()
	for i := 0; i < 3; i++ {
		if _, err := r.Acquire(bg(t)); err == nil || errors.Is(err, airportdb.ErrNoActiveVersion) {
			t.Fatalf("err = %v", err)
		}
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Fatalf("three failed requests took %s", took)
	}
}

func TestASlowDatabaseIsCutOffAtTheQueryTimeout(t *testing.T) {
	e := setup(t, airportdirtest.Standard())
	r, err := airportdb.Open(airportdb.Config{DSN: e.s.ReaderDSN, QueryTimeout: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// Hold an exclusive lock on the pointer table: reads of it block, like a stuck database would.
	locker, err := pgxConn(t, e.s.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Close(context.Background())
	if _, err := locker.Exec(bg(t), `BEGIN; LOCK TABLE flight_directory_active IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	defer locker.Exec(context.Background(), `ROLLBACK`)
	start := time.Now()
	_, err = r.Acquire(bg(t))
	took := time.Since(start)
	if err == nil || errors.Is(err, airportdb.ErrNoActiveVersion) {
		t.Fatalf("err = %v", err)
	}
	if took < 250*time.Millisecond || took > 3*time.Second {
		t.Fatalf("the request was cut off after %s, want about 300ms", took)
	}
	// A view acquired earlier is bound by the same limit on its own queries.
	slow, _ := airportdb.Open(airportdb.Config{DSN: e.s.ReaderDSN, QueryTimeout: 300 * time.Millisecond})
	defer slow.Close()
	if _, err := locker.Exec(bg(t), `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	view, err := slow.Acquire(bg(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := locker.Exec(bg(t), `BEGIN; LOCK TABLE flight_directory_airports IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	if _, err := view.Search(bg(t), airportdir.Query{}, -1, 10); err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("search under a lock: %v after %s", err, time.Since(start))
	}
}

func TestTheReaderConnectionCannotWriteEvenWithAWriterLogin(t *testing.T) {
	// The reader asks for read-only transactions itself: pointed at a login that could write, it still cannot.
	e := setup(t, airportdirtest.Standard())
	r, err := airportdb.Open(airportdb.Config{DSN: e.s.AdminDSN})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := airportdb.ExecForTest(r, `UPDATE flight_directory_airports SET name = 'changed'`); err == nil || !strings.Contains(err.Error(), "read-only transaction") {
		t.Fatalf("a write through the reader pool = %v", err)
	}
}

// A seeded pile of awkward records: repeated and mixed-case codes, empty fields, non-ASCII and
// oddly spaced names, every type, scheduled or not.
func randomAirports(seed int64, n int) []airportdirtest.Airport {
	rng := rand.New(rand.NewSource(seed))
	pick := func(xs ...string) string { return xs[rng.Intn(len(xs))] }
	types := []string{"large_airport", "medium_airport", "small_airport", "heliport", "seaplane_base", "closed", "balloonport"}
	names := []string{"Alpha", "  Beta   Field ", "Straße", "İstanbul New", "ÉCOLE Strip", "Zürich", "Port  of Spain", "Alpha", "North Alpha", "ĳ Test", "O'Hare", "Nǎo"}
	towns := []string{"", "Alphaville", "Paris", "Zürich", "ST. LOUIS", "köln", "Alpha"}
	codes := func(prefix string) string {
		if rng.Intn(3) == 0 {
			return ""
		}
		s := fmt.Sprintf("%s%02d", prefix, rng.Intn(25))
		if rng.Intn(5) == 0 {
			s = strings.ToLower(s)
		}
		return s
	}
	var out []airportdirtest.Airport
	ids := rng.Perm(n * 3)
	for i := 0; i < n; i++ {
		country := pick("ZZ", "YY", "XX", "ZZ", "yy", "")
		region := ""
		if country != "" {
			region = country + "-" + pick("1", "2", "3")
		}
		out = append(out, airportdirtest.Airport{
			ID: fmt.Sprint(ids[i] + 1), Ident: fmt.Sprintf("I%03d", rng.Intn(n/2+1)), Type: pick(types...),
			Name: pick(names...) + pick("", " "+fmt.Sprint(rng.Intn(9))), Municipality: pick(towns...), Scheduled: pick("yes", "no", "yes", ""),
			ICAO: codes("K"), IATA: codes("Q"), GPS: codes("G"), Local: codes("L"), Country: strings.ToUpper(country), Region: region,
		})
	}
	return out
}

func TestRandomQueriesMatchTheSnapshot(t *testing.T) {
	e := setup(t, randomAirports(7, 400))
	rng := rand.New(rand.NewSource(11))
	pick := func(xs ...string) string { return xs[rng.Intn(len(xs))] }
	nonEmpty, multiPage := 0, 0
	for i := 0; i < 600; i++ {
		q := airportdir.Query{Scope: airportdir.Scope(rng.Intn(2))}
		if rng.Intn(2) == 0 {
			q.Text = pick("alpha", "a", "ZÜRICH", "paris", "straße", "stanbul", "  field", "port of", "nǎo", "o'h", "köln", "st. l", "x", "alpha 1", "ĳ")
		}
		if rng.Intn(3) == 0 {
			q.Country = pick("ZZ", "yy", "XX", "QQ")
		}
		if rng.Intn(4) == 0 {
			q.Region = pick("ZZ-1", "YY-2", "xx-3", "ZZ-9")
		}
		if rng.Intn(3) == 0 {
			q.Types = []string{pick("large_airport", "small_airport", "heliport", "closed", "nothing"), pick("medium_airport", "seaplane_base")}[:1+rng.Intn(2)]
		}
		if rng.Intn(2) == 0 {
			q.Code = pick("Q01", "q02", "K03", "I004", "G05", "L06", "Q24", "i010", "ZZZ")
			q.CodeField = airportdir.CodeField(rng.Intn(6))
		}
		pages := e.walk(t, q, pick2(rng, 1, 5, 17, 100))
		if e.mem.Search(q, -1, 1).Total > 0 {
			nonEmpty++
		}
		if pages > 1 {
			multiPage++
		}
	}
	// The comparison is only worth something if the queries find records and span pages.
	if nonEmpty < 200 || multiPage < 100 {
		t.Fatalf("the random queries are too weak: %d non-empty, %d multi-page of 600", nonEmpty, multiPage)
	}
	t.Logf("%d of 600 random queries found records, %d spanned several pages", nonEmpty, multiPage)
	// Every record by id, too.
	for _, a := range randomAirports(7, 400) {
		want, _ := e.mem.ByID(a.ID)
		got, found, err := e.view.ByID(bg(t), a.ID)
		if err != nil || !found || !reflect.DeepEqual(plain(want), plain(got)) {
			t.Fatalf("id %s: %v %v\nmemory   %+v\ndatabase %+v", a.ID, found, err, want, got)
		}
	}
}

func pick2(rng *rand.Rand, xs ...int) int { return xs[rng.Intn(len(xs))] }

func pgxConn(t testing.TB, dsn string) (*pgx.Conn, error) {
	t.Helper()
	return pgx.Connect(bg(t), dsn)
}
