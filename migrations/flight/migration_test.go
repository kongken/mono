package flight_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"ariga.io/atlas/sql/migrate"
	"github.com/jackc/pgx/v5"
	"github.com/kongken/mono/internal/flight/airportdbtest"
)

func TestMigrationDirectoryChecksum(t *testing.T) {
	dir, err := migrate.NewLocalDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Validate(dir); err != nil {
		t.Fatalf("atlas.sum does not match the flight SQL: %v", err)
	}
}

// The role file is not a migration: it must stay outside atlas.sum, and a reader must never get more
// than SELECT.
func TestRoleFileIsNotAMigrationAndGrantsNoWriteToReaders(t *testing.T) {
	sum, err := os.ReadFile("atlas.sum")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sum), "roles") {
		t.Fatal("roles.sql.example must not be part of the migration checksum")
	}
	roles, err := os.ReadFile("roles.sql.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(roles), ";") {
		if strings.Contains(line, "TO flight_directory_reader") && !strings.HasPrefix(strings.TrimSpace(stripComments(line)), "GRANT SELECT ON") {
			t.Fatalf("the reader group may only be granted SELECT: %q", line)
		}
		if strings.Contains(line, "DELETE") || strings.Contains(line, "TRUNCATE") {
			t.Fatalf("no group may be granted DELETE or TRUNCATE: %q", line)
		}
	}
}

func stripComments(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "--") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func TestMigrationsApplyAndTheDatabaseEnforcesTheirRules(t *testing.T) {
	s := airportdbtest.NewSchema(t) // applies every migration; a failure here is a failed migration
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, s.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())

	manifest := `{"format":"ourairports_offline"}`
	digest := func(m string) string {
		var d string
		if err := conn.QueryRow(ctx, `SELECT encode(sha256(convert_to($1::text, 'UTF8')), 'hex')`, m).Scan(&d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	insertVersion := func(snapshot, m string) (int64, error) {
		var id int64
		err := conn.QueryRow(ctx, `INSERT INTO flight_directory_versions (snapshot_id, format, schema_version, data_dictionary, manifest, report, sources,
			airport_count, country_count, region_count, default_scope_count) VALUES ($1, 'ourairports_offline', 1, 'https://example.test', $2, '{}', '[]', 2, 1, 1, 1) RETURNING id`,
			snapshot, m).Scan(&id)
		return id, err
	}
	// The snapshot identity must be the SHA-256 of the stored manifest.
	if _, err := insertVersion(strings.Repeat("a", 64), manifest); err == nil || !strings.Contains(err.Error(), "snapshot_is_manifest_digest") {
		t.Fatalf("a snapshot id that is not the manifest digest was accepted: %v", err)
	}
	if _, err := insertVersion("NOT-HEX", manifest); err == nil {
		t.Fatal("a malformed snapshot id was accepted")
	}
	v, err := insertVersion(digest(manifest), manifest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := insertVersion(digest(manifest), manifest); err == nil || !strings.Contains(err.Error(), "snapshot_id_key") {
		t.Fatalf("the same snapshot was stored twice: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO flight_directory_versions (snapshot_id, format, schema_version, data_dictionary, manifest, report, sources,
		airport_count, country_count, region_count, default_scope_count) SELECT encode(sha256('x'), 'hex'), 'f', 1, 'd', 'x', '{}', '[]', 1, 1, 1, 5`); err == nil {
		t.Fatal("a default scope larger than the version was accepted")
	}

	airport := func(id int64, rank int, typ, scheduled string, def bool) error {
		_, err := conn.Exec(ctx, `INSERT INTO flight_directory_airports (version_id, id, rank, ident, type, name, latitude_deg, longitude_deg, elevation_ft, continent,
			iso_country, iso_region, municipality, scheduled_service, icao_code, iata_code, gps_code, local_code, home_link, wikipedia_link, keywords,
			in_default_scope, name_fold, city_fold) VALUES ($1, $2, $3, 'X', $4, 'n', '', '', '', '', '', '', '', $5, '', '', '', '', '', '', '', $6, 'n', '')`,
			v, id, rank, typ, scheduled, def)
		return err
	}
	if err := airport(1, 0, "large_airport", "yes", true); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"duplicate id":                          airport(1, 1, "small_airport", "no", false),
		"duplicate rank":                        airport(2, 0, "small_airport", "no", false),
		"negative rank":                         airport(3, -1, "small_airport", "no", false),
		"zero id":                               airport(0, 5, "small_airport", "no", false),
		"scope flag set on a heliport":          airport(4, 6, "heliport", "yes", true),
		"scope flag clear on a scheduled field": airport(5, 7, "small_airport", "yes", false),
	} {
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// A row of a version that does not exist is refused.
	if _, err := conn.Exec(ctx, `INSERT INTO flight_directory_countries (version_id, id, code, name, continent, wikipedia_link, keywords) VALUES (999999, 1, 'ZZ', 'n', '', '', '')`); err == nil {
		t.Fatal("a country of an unknown version was accepted")
	}
	// The pointer is a single row of an existing version.
	if _, err := conn.Exec(ctx, `INSERT INTO flight_directory_active (version_id) VALUES (999999)`); err == nil {
		t.Fatal("a pointer to an unknown version was accepted")
	}
	if _, err := conn.Exec(ctx, `INSERT INTO flight_directory_active (singleton, version_id) VALUES (false, $1)`, v); err == nil {
		t.Fatal("a second pointer row was accepted")
	}
	if _, err := conn.Exec(ctx, `INSERT INTO flight_directory_active (version_id) VALUES ($1)`, v); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO flight_directory_active (version_id) VALUES ($1)`, v); err == nil {
		t.Fatal("two pointer rows were accepted")
	}
	// A published version cannot be removed from under the readers.
	if _, err := conn.Exec(ctx, `DELETE FROM flight_directory_versions WHERE id = $1`, v); err == nil {
		t.Fatal("the published version was deleted")
	}
	if _, err := conn.Exec(ctx, `INSERT INTO flight_directory_publications (version_id, action) VALUES ($1, 'sideways')`, v); err == nil {
		t.Fatal("an unknown publication action was accepted")
	}
}
