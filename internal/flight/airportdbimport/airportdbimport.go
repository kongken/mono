// Package airportdbimport is the write side of the PostgreSQL airport directory
// (docs/flight/airport-directory-postgres.md): it imports a version written by the offline
// OurAirports importer as an independent, complete database version, and publishes or rolls back
// which version readers serve. It is an operator tool; the flight service never links it.
//
// Rules:
//   - The version directory is verified first, with the same strict loader the in-memory directory
//     uses (manifest, SHA-256 of every file, clean report, schema, canonical ids).
//   - One import is one transaction. A failed import leaves no rows, and no import changes which
//     version is published.
//   - Importing the same snapshot again changes nothing; concurrent imports of one snapshot end with
//     one set of rows.
//   - Only a complete version can be published; publishing and rolling back replace the active
//     pointer and write the audit row in one transaction.
package airportdbimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/kongken/mono/internal/flight/airportdb"
	"github.com/kongken/mono/internal/flight/airportdir"
)

// publishLockKey serialises publish and rollback (a transaction-scoped advisory lock).
const publishLockKey int64 = 0x666c6967_68746469 // "flightdi"

// Errors callers can act on.
var (
	// ErrNotImported means the requested snapshot has no complete version in the database.
	ErrNotImported = errors.New("airportdbimport: that snapshot is not imported")
	// ErrNothingPublished means there is no published version to roll back from.
	ErrNothingPublished = errors.New("airportdbimport: no version is published")
	// ErrNoPrevious means the published version has no earlier version to roll back to.
	ErrNoPrevious = errors.New("airportdbimport: the published version has no earlier version to roll back to")
	// ErrIncomplete means a stored version does not hold the rows its record promises. It is never
	// published; an import that finishes this way rolls back instead.
	ErrIncomplete = errors.New("airportdbimport: the stored version is incomplete")
)

// Store runs the write operations against one database with an importer login.
type Store struct {
	cfg *pgx.ConnConfig
}

// Open prepares a Store. It does not connect.
func Open(dsn string) (*Store, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("airportdbimport: invalid DSN: %w", err) // pgx redacts the password
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	if _, ok := cfg.RuntimeParams["application_name"]; !ok {
		cfg.RuntimeParams["application_name"] = "flight-airport-directory-import"
	}
	return &Store{cfg: cfg}, nil
}

func (s *Store) connect(ctx context.Context) (*pgx.Conn, error) {
	conn, _, err := s.connectWithNotices(ctx)
	return conn, err
}

// connectWithNotices also collects the server's notices and warnings of the connection.
func (s *Store) connectWithNotices(ctx context.Context) (*pgx.Conn, *[]string, error) {
	notices := &[]string{}
	cfg := s.cfg.Copy()
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { *notices = append(*notices, n.Message) }
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("airportdbimport: connect: %w", err)
	}
	return conn, notices, nil
}

// ImportReport describes one import.
type ImportReport struct {
	SnapshotID string `json:"snapshot_id"`
	VersionID  int64  `json:"version_id"`
	// Created is false when the snapshot had already been imported completely: nothing was written.
	Created          bool   `json:"created"`
	Airports         int    `json:"airports"`
	Countries        int    `json:"countries"`
	Regions          int    `json:"regions"`
	DefaultScope     int    `json:"default_scope_airports"`
	LoadVerifyMillis int64  `json:"load_verify_ms"`
	InsertMillis     int64  `json:"insert_ms"`
	AnalyzeNote      string `json:"analyze,omitempty"`
	TableBytes       int64  `json:"airports_table_bytes,omitempty"`
	IndexBytes       int64  `json:"airports_index_bytes,omitempty"`
}

// Import verifies the version directory dir and stores it as an independent database version.
// maxBytes bounds the bytes read from dir (0 means the loader's default). The published version is
// never touched.
func (s *Store) Import(ctx context.Context, dir string, maxBytes int64) (ImportReport, error) {
	start := time.Now()
	d, err := airportdir.Load(dir, maxBytes)
	if err != nil {
		return ImportReport{}, fmt.Errorf("airportdbimport: the version directory does not verify: %w", err)
	}
	rep := ImportReport{
		SnapshotID: d.Info().SnapshotID, Airports: d.Len(), Countries: len(d.Countries()), Regions: len(d.Regions()),
		DefaultScope: d.DefaultScopeLen(), LoadVerifyMillis: time.Since(start).Milliseconds(),
	}
	rows, err := airportRows(d)
	if err != nil {
		return ImportReport{}, err
	}
	sources, err := json.Marshal(airportdb.SourcesFrom(d.Info()))
	if err != nil {
		return ImportReport{}, err
	}

	conn, notices, err := s.connectWithNotices(ctx)
	if err != nil {
		return ImportReport{}, err
	}
	defer conn.Close(context.Background())
	insertStart := time.Now()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return ImportReport{}, fmt.Errorf("airportdbimport: begin: %w", err)
	}
	// Any early return rolls the whole import back: a half-written version never becomes visible.
	defer func() { _ = tx.Rollback(context.Background()) }()

	info := d.Info()
	// A concurrent import of the same snapshot waits here for the other transaction's outcome.
	err = tx.QueryRow(ctx, `INSERT INTO flight_directory_versions
		(snapshot_id, format, schema_version, data_dictionary, manifest, report, sources,
		 airport_count, country_count, region_count, default_scope_count)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		ON CONFLICT (snapshot_id) DO NOTHING RETURNING id`,
		info.SnapshotID, info.Format, info.SchemaVersion, info.DataDictionary, string(d.ManifestJSON()), string(d.ReportJSON()),
		sources, rep.Airports, rep.Countries, rep.Regions, rep.DefaultScope).Scan(&rep.VersionID)
	if errors.Is(err, pgx.ErrNoRows) {
		// Already imported by an earlier or a concurrent run: idempotent, after proving it is complete.
		_ = tx.Rollback(ctx)
		return s.alreadyImported(ctx, conn, rep)
	}
	if err != nil {
		return ImportReport{}, fmt.Errorf("airportdbimport: record the version: %w", err)
	}
	if err := copyReference(ctx, tx, rep.VersionID, d); err != nil {
		return ImportReport{}, err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"flight_directory_airports"}, airportColumnNames,
		pgx.CopyFromSlice(len(rows), func(i int) ([]any, error) { return rows[i].values(rep.VersionID), nil })); err != nil {
		return ImportReport{}, fmt.Errorf("airportdbimport: copy airports: %w", err)
	}
	if err := verifyVersion(ctx, tx, rep.VersionID); err != nil {
		return ImportReport{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ImportReport{}, fmt.Errorf("airportdbimport: commit: %w", err)
	}
	rep.Created = true
	rep.InsertMillis = time.Since(insertStart).Milliseconds()
	s.analyze(ctx, conn, notices, &rep)
	return rep, nil
}

func (s *Store) alreadyImported(ctx context.Context, conn *pgx.Conn, rep ImportReport) (ImportReport, error) {
	if err := conn.QueryRow(ctx, `SELECT id FROM flight_directory_versions WHERE snapshot_id = $1`, rep.SnapshotID).Scan(&rep.VersionID); err != nil {
		return ImportReport{}, fmt.Errorf("airportdbimport: read the existing version: %w", err)
	}
	if err := verifyVersion(ctx, conn, rep.VersionID); err != nil {
		return ImportReport{}, err
	}
	return rep, nil
}

// analyze refreshes the planner statistics of the new version and reports the size it takes. Without
// fresh statistics the planner guesses a few rows for a new version and picks poor plans until
// autovacuum catches up, so an operator should see the note before publishing. It goes through the
// owner's flight_directory_analyze() (the import login does not own the tables); a login that does own
// them may ANALYZE itself. Failing to analyze never fails the import.
func (s *Store) analyze(ctx context.Context, conn *pgx.Conn, notices *[]string, rep *ImportReport) {
	_, err := conn.Exec(ctx, `SELECT flight_directory_analyze()`)
	if err != nil {
		*notices = (*notices)[:0]
		_, err2 := conn.Exec(ctx, `ANALYZE flight_directory_airports, flight_directory_countries, flight_directory_regions`)
		switch {
		case err2 != nil:
			rep.AnalyzeNote = "skipped (autovacuum will analyze shortly): " + err.Error()
		case len(*notices) > 0:
			rep.AnalyzeNote = "skipped (autovacuum will analyze shortly): " + strings.Join(*notices, "; ")
		default:
			rep.AnalyzeNote = "done"
		}
	} else {
		rep.AnalyzeNote = "done"
	}
	_ = conn.QueryRow(ctx, `SELECT pg_table_size('flight_directory_airports'), pg_indexes_size('flight_directory_airports')`).
		Scan(&rep.TableBytes, &rep.IndexBytes)
}

type queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// verifyVersion proves a stored version holds exactly what its record promises: the three row
// counts, the default-scope count and a gapless rank sequence (the primary key of pagination).
func verifyVersion(ctx context.Context, q queryer, versionID int64) error {
	var (
		wantA, wantC, wantR, wantD int
		gotA, gotC, gotR, gotD     int
		minRank, maxRank           *int32
	)
	err := q.QueryRow(ctx, `SELECT v.airport_count, v.country_count, v.region_count, v.default_scope_count,
		(SELECT count(*) FROM flight_directory_airports WHERE version_id = v.id),
		(SELECT count(*) FROM flight_directory_countries WHERE version_id = v.id),
		(SELECT count(*) FROM flight_directory_regions WHERE version_id = v.id),
		(SELECT count(*) FROM flight_directory_airports WHERE version_id = v.id AND in_default_scope),
		(SELECT min(rank) FROM flight_directory_airports WHERE version_id = v.id),
		(SELECT max(rank) FROM flight_directory_airports WHERE version_id = v.id)
		FROM flight_directory_versions v WHERE v.id = $1`, versionID).
		Scan(&wantA, &wantC, &wantR, &wantD, &gotA, &gotC, &gotR, &gotD, &minRank, &maxRank)
	if err != nil {
		return fmt.Errorf("airportdbimport: verify the version: %w", err)
	}
	if gotA != wantA || gotC != wantC || gotR != wantR || gotD != wantD ||
		minRank == nil || maxRank == nil || *minRank != 0 || int(*maxRank) != wantA-1 {
		return fmt.Errorf("%w: airports %d/%d, countries %d/%d, regions %d/%d, default scope %d/%d (stored/recorded)",
			ErrIncomplete, gotA, wantA, gotC, wantC, gotR, wantR, gotD, wantD)
	}
	return nil
}

var airportColumnNames = strings.Fields(`version_id id rank ident type name latitude_deg longitude_deg elevation_ft continent
	iso_country iso_region municipality scheduled_service icao_code iata_code gps_code local_code home_link
	wikipedia_link keywords in_default_scope name_fold city_fold country_key region_key iata_key icao_key
	ident_key gps_key local_key`)

type airportRow struct {
	id   int64
	rank int32
	a    *airportdir.Airport
	def  bool
}

// key is the upper-cased code, or nil when the source has none.
func key(v string) any {
	if v == "" {
		return nil
	}
	return strings.ToUpper(v)
}

func (r airportRow) values(version int64) []any {
	a := r.a
	return []any{version, r.id, r.rank, a.Ident, a.Type, a.Name, a.LatitudeDeg, a.LongitudeDeg, a.ElevationFt, a.Continent,
		a.ISOCountry, a.ISORegion, a.Municipality, a.ScheduledService, a.ICAOCode, a.IATACode, a.GPSCode, a.LocalCode,
		a.HomeLink, a.WikipediaLink, a.Keywords, r.def, airportdir.Fold(a.Name), airportdir.Fold(a.Municipality),
		key(a.ISOCountry), key(a.ISORegion), key(a.IATACode), key(a.ICAOCode), key(a.Ident), key(a.GPSCode), key(a.LocalCode)}
}

// airportRows converts the verified airports, refusing what PostgreSQL could not store faithfully.
func airportRows(d *airportdir.Directory) ([]airportRow, error) {
	rows := make([]airportRow, 0, d.Len())
	for m := range d.Airports() {
		id, err := strconv.ParseUint(m.ID, 10, 64)
		if err != nil || id > math.MaxInt64 {
			return nil, fmt.Errorf("airportdbimport: airport id %s does not fit a PostgreSQL bigint", m.ID)
		}
		if m.Rank > math.MaxInt32 {
			return nil, errors.New("airportdbimport: too many airports for a 32-bit rank")
		}
		if err := noNUL("airports", m.ID, m.Airport.Fields()); err != nil {
			return nil, err
		}
		rows = append(rows, airportRow{id: int64(id), rank: int32(m.Rank), a: m.Airport, def: m.InDefaultScope})
	}
	return rows, nil
}

func noNUL(table, id string, fields []string) error {
	for _, f := range fields {
		if strings.ContainsRune(f, 0) {
			return fmt.Errorf("airportdbimport: %s row %s contains a NUL character, which PostgreSQL text cannot hold", table, id)
		}
	}
	return nil
}

func copyReference(ctx context.Context, tx pgx.Tx, version int64, d *airportdir.Directory) error {
	countries, regions := d.Countries(), d.Regions()
	for _, c := range countries {
		if err := noNUL("countries", c.ID, []string{c.Code, c.Name, c.Continent, c.WikipediaLink, c.Keywords}); err != nil {
			return err
		}
	}
	for _, r := range regions {
		if err := noNUL("regions", r.ID, []string{r.Code, r.LocalCode, r.Name, r.Continent, r.ISOCountry, r.WikipediaLink, r.Keywords}); err != nil {
			return err
		}
	}
	id := func(s string) (int64, error) {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil || n > math.MaxInt64 {
			return 0, fmt.Errorf("airportdbimport: id %s does not fit a PostgreSQL bigint", s)
		}
		return int64(n), nil
	}
	var firstErr error
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"flight_directory_countries"},
		strings.Fields("version_id id code name continent wikipedia_link keywords"),
		pgx.CopyFromSlice(len(countries), func(i int) ([]any, error) {
			c := countries[i]
			n, err := id(c.ID)
			if err != nil {
				firstErr = err
				return nil, err
			}
			return []any{version, n, c.Code, c.Name, c.Continent, c.WikipediaLink, c.Keywords}, nil
		}))
	if firstErr != nil {
		return firstErr
	}
	if err != nil {
		return fmt.Errorf("airportdbimport: copy countries: %w", err)
	}
	_, err = tx.CopyFrom(ctx, pgx.Identifier{"flight_directory_regions"},
		strings.Fields("version_id id code local_code name continent iso_country wikipedia_link keywords"),
		pgx.CopyFromSlice(len(regions), func(i int) ([]any, error) {
			r := regions[i]
			n, err := id(r.ID)
			if err != nil {
				firstErr = err
				return nil, err
			}
			return []any{version, n, r.Code, r.LocalCode, r.Name, r.Continent, r.ISOCountry, r.WikipediaLink, r.Keywords}, nil
		}))
	if firstErr != nil {
		return firstErr
	}
	if err != nil {
		return fmt.Errorf("airportdbimport: copy regions: %w", err)
	}
	return nil
}

// PublishReport describes a publish or a rollback.
type PublishReport struct {
	Action            string `json:"action"` // publish, rollback or noop (the version was already published)
	SnapshotID        string `json:"snapshot_id"`
	VersionID         int64  `json:"version_id"`
	PreviousSnapshot  string `json:"previous_snapshot_id,omitempty"`
	PreviousVersionID int64  `json:"previous_version_id,omitempty"`
}

// Publish makes the complete version of snapshotID the one readers serve. Publishing the version
// that is already published changes nothing. The version is re-verified inside the transaction.
func (s *Store) Publish(ctx context.Context, snapshotID, actor string) (PublishReport, error) {
	return s.switchVersion(ctx, actor, func(ctx context.Context, tx pgx.Tx, cur *versionRef) (*versionRef, string, error) {
		var target versionRef
		err := tx.QueryRow(ctx, `SELECT id, snapshot_id FROM flight_directory_versions WHERE snapshot_id = $1`, snapshotID).
			Scan(&target.id, &target.snapshot)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", ErrNotImported
		}
		if err != nil {
			return nil, "", err
		}
		return &target, "publish", nil
	})
}

// Rollback publishes the version that was published before the current one. A second rollback
// returns to the version it came from.
func (s *Store) Rollback(ctx context.Context, actor string) (PublishReport, error) {
	return s.switchVersion(ctx, actor, func(ctx context.Context, tx pgx.Tx, cur *versionRef) (*versionRef, string, error) {
		if cur == nil {
			return nil, "", ErrNothingPublished
		}
		var prev versionRef
		var prevID *int64
		// The newest publication row of the current version names where it came from.
		err := tx.QueryRow(ctx, `SELECT previous_version_id FROM flight_directory_publications
			WHERE version_id = $1 ORDER BY id DESC LIMIT 1`, cur.id).Scan(&prevID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && prevID == nil) {
			return nil, "", ErrNoPrevious
		}
		if err != nil {
			return nil, "", err
		}
		prev.id = *prevID
		if err := tx.QueryRow(ctx, `SELECT snapshot_id FROM flight_directory_versions WHERE id = $1`, prev.id).Scan(&prev.snapshot); err != nil {
			return nil, "", err
		}
		return &prev, "rollback", nil
	})
}

type versionRef struct {
	id       int64
	snapshot string
}

func (s *Store) switchVersion(ctx context.Context, actor string,
	pick func(context.Context, pgx.Tx, *versionRef) (*versionRef, string, error)) (PublishReport, error) {
	conn, err := s.connect(ctx)
	if err != nil {
		return PublishReport{}, err
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(ctx)
	if err != nil {
		return PublishReport{}, fmt.Errorf("airportdbimport: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, publishLockKey); err != nil {
		return PublishReport{}, fmt.Errorf("airportdbimport: lock: %w", err)
	}
	var cur *versionRef
	var c versionRef
	err = tx.QueryRow(ctx, `SELECT v.id, v.snapshot_id FROM flight_directory_active a
		JOIN flight_directory_versions v ON v.id = a.version_id`).Scan(&c.id, &c.snapshot)
	switch {
	case err == nil:
		cur = &c
	case !errors.Is(err, pgx.ErrNoRows):
		return PublishReport{}, fmt.Errorf("airportdbimport: read the published version: %w", err)
	}
	target, action, err := pick(ctx, tx, cur)
	if err != nil {
		return PublishReport{}, err
	}
	rep := PublishReport{Action: action, SnapshotID: target.snapshot, VersionID: target.id}
	if cur != nil {
		rep.PreviousSnapshot, rep.PreviousVersionID = cur.snapshot, cur.id
	}
	if cur != nil && cur.id == target.id {
		rep.Action = "noop"
		return rep, nil
	}
	if err := verifyVersion(ctx, tx, target.id); err != nil {
		return PublishReport{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO flight_directory_active (singleton, version_id) VALUES (true, $1)
		ON CONFLICT (singleton) DO UPDATE SET version_id = EXCLUDED.version_id, activated_at = now()`, target.id); err != nil {
		return PublishReport{}, fmt.Errorf("airportdbimport: switch the published version: %w", err)
	}
	var prev *int64
	if cur != nil {
		prev = &cur.id
	}
	if _, err := tx.Exec(ctx, `INSERT INTO flight_directory_publications (version_id, previous_version_id, action, actor)
		VALUES ($1, $2, $3, $4)`, target.id, prev, action, actor); err != nil {
		return PublishReport{}, fmt.Errorf("airportdbimport: record the publication: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return PublishReport{}, fmt.Errorf("airportdbimport: commit: %w", err)
	}
	return rep, nil
}

// VersionStatus is one stored version.
type VersionStatus struct {
	VersionID    int64     `json:"version_id"`
	SnapshotID   string    `json:"snapshot_id"`
	Airports     int       `json:"airports"`
	Countries    int       `json:"countries"`
	Regions      int       `json:"regions"`
	DefaultScope int       `json:"default_scope_airports"`
	ImportedAt   time.Time `json:"imported_at"`
	Published    bool      `json:"published"`
}

// Status lists the stored versions, newest first, and marks the published one.
func (s *Store) Status(ctx context.Context) ([]VersionStatus, error) {
	conn, err := s.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close(context.Background())
	rows, err := conn.Query(ctx, `SELECT v.id, v.snapshot_id, v.airport_count, v.country_count, v.region_count,
		v.default_scope_count, v.imported_at, a.version_id IS NOT NULL
		FROM flight_directory_versions v LEFT JOIN flight_directory_active a ON a.version_id = v.id
		ORDER BY v.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("airportdbimport: list versions: %w", err)
	}
	defer rows.Close()
	var out []VersionStatus
	for rows.Next() {
		var v VersionStatus
		if err := rows.Scan(&v.VersionID, &v.SnapshotID, &v.Airports, &v.Countries, &v.Regions, &v.DefaultScope, &v.ImportedAt, &v.Published); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
