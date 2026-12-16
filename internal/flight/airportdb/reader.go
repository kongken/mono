package airportdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kongken/mono/internal/flight/airportdir"
)

// Defaults of Config.
const (
	DefaultMaxConns     = 4
	DefaultQueryTimeout = 5 * time.Second
)

// Config opens a Reader.
type Config struct {
	// DSN connects with a read-only login (the flight_directory_reader group).
	DSN string
	// MaxConns bounds the pool (default 4): a slow database queues requests for at most
	// QueryTimeout, it never opens unbounded connections.
	MaxConns int
	// QueryTimeout bounds each database operation of one request (default 5s), the time spent
	// waiting for a pooled connection included.
	QueryTimeout time.Duration
}

// Reader reads the published version of the directory. It is safe for concurrent use.
type Reader struct {
	db      *sql.DB
	timeout time.Duration

	logMu   sync.Mutex
	lastLog time.Time
}

// Open prepares a Reader. It does not connect: a database that is down at start only fails the
// requests that need it, and the Reader recovers by itself when it comes back.
func Open(cfg Config) (*Reader, error) {
	pc, err := pgx.ParseConfig(cfg.DSN)
	if err != nil {
		// pgx redacts the password in its parse errors.
		return nil, fmt.Errorf("airportdb: invalid DSN: %w", err)
	}
	if pc.RuntimeParams == nil {
		pc.RuntimeParams = map[string]string{}
	}
	// Defence in depth next to the role's privileges: this connection cannot write even if the
	// login had been granted more than it should have.
	pc.RuntimeParams["default_transaction_read_only"] = "on"
	timeout := cfg.QueryTimeout
	if timeout <= 0 {
		timeout = DefaultQueryTimeout
	}
	pc.RuntimeParams["statement_timeout"] = strconv.FormatInt(timeout.Milliseconds(), 10)
	if _, ok := pc.RuntimeParams["application_name"]; !ok {
		pc.RuntimeParams["application_name"] = "flight-airport-directory"
	}
	db := stdlib.OpenDB(*pc)
	maxConns := cfg.MaxConns
	if maxConns <= 0 {
		maxConns = DefaultMaxConns
	}
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(maxConns)
	db.SetConnMaxLifetime(30 * time.Minute)
	return &Reader{db: db, timeout: timeout}, nil
}

// Close releases the pool.
func (r *Reader) Close() error { return r.db.Close() }

// logFailure reports a database failure at most every 10 seconds, so an outage is visible in the
// log without one line per request.
func (r *Reader) logFailure(op string, err error) {
	r.logMu.Lock()
	defer r.logMu.Unlock()
	if time.Since(r.lastLog) < 10*time.Second {
		return
	}
	r.lastLog = time.Now()
	slog.Warn("flight airport directory database unavailable; the pilot catalog is unaffected", "op", op, "error", err)
}

func (r *Reader) fail(op string, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	r.logFailure(op, err)
	return fmt.Errorf("airportdb: %s: %w", op, err)
}

// View is the directory as one published version: every query of a View, and so every page of one
// listing, reads that version only, even when another version is published meanwhile.
type View struct {
	r        *Reader
	id       int64
	info     airportdir.Info
	airports int
	defaultN int
}

// Acquire resolves the version that is published now. It is ErrNoActiveVersion when none is.
func (r *Reader) Acquire(ctx context.Context) (*View, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var (
		v        View
		format   string
		schema   int
		snapshot string
		dict     string
		sources  []byte
	)
	err := r.db.QueryRowContext(ctx, `SELECT v.id, v.format, v.schema_version, v.snapshot_id, v.data_dictionary, v.sources,
		v.airport_count, v.default_scope_count
		FROM flight_directory_active a JOIN flight_directory_versions v ON v.id = a.version_id`).
		Scan(&v.id, &format, &schema, &snapshot, &dict, &sources, &v.airports, &v.defaultN)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, ErrNoActiveVersion
	case err != nil:
		return nil, r.fail("resolve the published version", err)
	}
	if v.info, err = infoFrom(format, schema, snapshot, dict, sources); err != nil {
		return nil, r.fail("read the published version", err)
	}
	v.r = r
	return &v, nil
}

// Info describes the version; Len and DefaultScopeLen are its record counts.
func (v *View) Info() airportdir.Info { return v.info }
func (v *View) Len() int              { return v.airports }
func (v *View) DefaultScopeLen() int  { return v.defaultN }

// PageToken and ParsePageToken bind a token to this version and the query, exactly like the
// in-memory directory.
func (v *View) PageToken(q airportdir.Query, after int) string {
	return airportdir.NewPageToken(v.info.SnapshotID, q, after)
}

func (v *View) ParsePageToken(q airportdir.Query, token string) (int, error) {
	return airportdir.ParseToken(v.info.SnapshotID, v.airports, q, token)
}

const airportColumns = `a.id, a.ident, a.type, a.name, a.latitude_deg, a.longitude_deg, a.elevation_ft, a.continent,
	a.iso_country, a.iso_region, a.municipality, a.scheduled_service, a.icao_code, a.iata_code, a.gps_code,
	a.local_code, a.home_link, a.wikipedia_link, a.keywords, a.in_default_scope, a.rank,
	COALESCE((SELECT min(c.name) FROM flight_directory_countries c
		WHERE c.version_id = a.version_id AND c.code = a.iso_country HAVING count(*) = 1), ''),
	COALESCE((SELECT min(g.name) FROM flight_directory_regions g
		WHERE g.version_id = a.version_id AND g.code = a.iso_region HAVING count(*) = 1), '')`

type scanner interface{ Scan(dest ...any) error }

func scanMatch(s scanner) (airportdir.Match, error) {
	var (
		a    airportdir.Airport
		id   int64
		rank int32
		m    airportdir.Match
	)
	if err := s.Scan(&id, &a.Ident, &a.Type, &a.Name, &a.LatitudeDeg, &a.LongitudeDeg, &a.ElevationFt, &a.Continent,
		&a.ISOCountry, &a.ISORegion, &a.Municipality, &a.ScheduledService, &a.ICAOCode, &a.IATACode, &a.GPSCode,
		&a.LocalCode, &a.HomeLink, &a.WikipediaLink, &a.Keywords, &m.InDefaultScope, &rank, &m.CountryName, &m.RegionName); err != nil {
		return airportdir.Match{}, err
	}
	a.ID = strconv.FormatInt(id, 10)
	m.Airport, m.Rank = &a, int(rank)
	return m, nil
}

// ByID finds an airport by its OurAirports id, regardless of scope. id must be the canonical
// decimal string.
func (v *View) ByID(ctx context.Context, id string) (airportdir.Match, bool, error) {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || strconv.FormatUint(n, 10) != id || n > math.MaxInt64 {
		return airportdir.Match{}, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, v.r.timeout)
	defer cancel()
	m, err := scanMatch(v.r.db.QueryRowContext(ctx,
		`SELECT `+airportColumns+` FROM flight_directory_airports a WHERE a.version_id = $1 AND a.id = $2`, v.id, int64(n)))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return airportdir.Match{}, false, nil
	case err != nil:
		return airportdir.Match{}, false, v.r.fail("read an airport", err)
	}
	return m, true, nil
}

// filter builds the WHERE conditions of q on the table alias a. Every condition is an exact or
// bounded match, and the code columns are the upper-cased source codes the importer stored, so the
// answer equals the in-memory directory's for the same version.
func (v *View) filter(q airportdir.Query) (string, []any) {
	args := []any{v.id}
	conds := []string{"a.version_id = $1"}
	arg := func(val any) int {
		args = append(args, val)
		return len(args)
	}
	if q.Scope == airportdir.ScopePassenger {
		conds = append(conds, "a.in_default_scope")
	}
	if q.Country != "" {
		conds = append(conds, fmt.Sprintf("a.country_key = $%d", arg(q.Country)))
	}
	if q.Region != "" {
		conds = append(conds, fmt.Sprintf("a.region_key = $%d", arg(q.Region)))
	}
	if len(q.Types) > 0 {
		conds = append(conds, fmt.Sprintf("a.type = ANY($%d)", arg(q.Types)))
	}
	if q.Code != "" {
		n := arg(q.Code)
		switch q.CodeField {
		case airportdir.CodeIATA:
			conds = append(conds, fmt.Sprintf("a.iata_key = $%d", n))
		case airportdir.CodeICAO:
			conds = append(conds, fmt.Sprintf("a.icao_key = $%d", n))
		case airportdir.CodeIdent:
			conds = append(conds, fmt.Sprintf("a.ident_key = $%d", n))
		case airportdir.CodeGPS:
			conds = append(conds, fmt.Sprintf("a.gps_key = $%d", n))
		case airportdir.CodeLocal:
			conds = append(conds, fmt.Sprintf("a.local_key = $%d", n))
		default: // the three identifying codes; GPS and local codes are never compared implicitly
			conds = append(conds, fmt.Sprintf("(a.iata_key = $%[1]d OR a.icao_key = $%[1]d OR a.ident_key = $%[1]d)", n))
		}
	}
	if q.Text != "" {
		n := arg(q.Text)
		conds = append(conds, fmt.Sprintf("(strpos(a.name_fold, $%[1]d) > 0 OR strpos(a.city_fold, $%[1]d) > 0)", n))
	}
	return strings.Join(conds, " AND "), args
}

// Search returns the matches of q after rank `after` (-1 for the first page), at most limit of them
// (limit must be positive), in rank order; Total counts every match of q, not only this page's.
func (v *View) Search(ctx context.Context, q airportdir.Query, after, limit int) (airportdir.Result, error) {
	q = q.Normalize()
	ctx, cancel := context.WithTimeout(ctx, v.r.timeout)
	defer cancel()
	where, args := v.filter(q)

	var res airportdir.Result
	if q.Text == "" && q.Country == "" && q.Region == "" && len(q.Types) == 0 && q.Code == "" {
		// A bare scope: the version's own, verified counts are the total; no scan is needed.
		res.Total = v.airports
		if q.Scope == airportdir.ScopePassenger {
			res.Total = v.defaultN
		}
	} else if err := v.r.db.QueryRowContext(ctx, `SELECT count(*) FROM flight_directory_airports a WHERE `+where, args...).Scan(&res.Total); err != nil {
		return airportdir.Result{}, v.r.fail("count the matches", err)
	}
	if res.Total == 0 {
		return res, nil
	}
	args = append(args, int32(after), int32(limit+1))
	rows, err := v.r.db.QueryContext(ctx, fmt.Sprintf(`SELECT %s FROM flight_directory_airports a WHERE %s AND a.rank > $%d
		ORDER BY a.rank LIMIT $%d`, airportColumns, where, len(args)-1, len(args)), args...)
	if err != nil {
		return airportdir.Result{}, v.r.fail("read a page", err)
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanMatch(rows)
		if err != nil {
			return airportdir.Result{}, v.r.fail("read a page", err)
		}
		if len(res.Matches) == limit {
			res.More = true
			break
		}
		res.Matches = append(res.Matches, m)
		res.NextAfter = m.Rank
	}
	if err := rows.Err(); err != nil {
		return airportdir.Result{}, v.r.fail("read a page", err)
	}
	return res, nil
}
