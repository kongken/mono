// Package airportdbtest gives tests a throwaway PostgreSQL schema with the real flight migrations
// applied (migrations/flight/*.sql) and the two privilege groups of migrations/flight/roles.sql.example,
// plus one login per group. It is test support and is never linked by a service.
//
// The tests need a PostgreSQL they may create schemas and roles in. Point FLIGHT_TEST_POSTGRES_DSN at an
// isolated development database (never a production DSN); without it the tests skip, which is not a
// pass: CI sets it and checks that none was skipped.
package airportdbtest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Schema is one isolated schema with the migrations applied.
type Schema struct {
	Name string
	// AdminDSN connects as the test database user, with search_path set to the schema.
	AdminDSN string
	// ReaderDSN and ImporterDSN connect as logins that are members of flight_directory_reader and
	// flight_directory_importer only.
	ReaderDSN   string
	ImporterDSN string

	admin string
}

func adminDSN(t testing.TB) string {
	t.Helper()
	dsn := os.Getenv("FLIGHT_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set FLIGHT_TEST_POSTGRES_DSN to an isolated development PostgreSQL to run the airport directory database tests")
	}
	return dsn
}

func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

// MigrationFiles lists migrations/flight/*.sql in version order.
func MigrationFiles() ([]string, error) {
	files, err := filepath.Glob(filepath.Join(repoRoot(), "migrations", "flight", "*.sql"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func withParams(dsn, user, password string, params map[string]string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		panic(err)
	}
	if user != "" {
		u.User = url.UserPassword(user, password)
	}
	q := u.Query()
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// NewSchema creates the schema, applies the migrations and the role groups, and drops everything
// when the test ends.
func NewSchema(t testing.TB) *Schema {
	t.Helper()
	admin := adminDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("connect to FLIGHT_TEST_POSTGRES_DSN: %v", err)
	}
	defer conn.Close(context.Background())

	name := "flight_t_" + strings.ReplaceAll(uuid.NewString()[:13], "-", "")
	s := &Schema{Name: name, admin: admin}
	if _, err := conn.Exec(ctx, `CREATE SCHEMA `+name); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	reader, importer := name+"_r", name+"_i"
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		c, err := pgx.Connect(ctx, admin)
		if err != nil {
			t.Errorf("clean up: %v", err)
			return
		}
		defer c.Close(context.Background())
		for _, role := range []string{reader, importer} {
			_, _ = c.Exec(ctx, `REVOKE ALL ON SCHEMA `+name+` FROM `+role)
			_, _ = c.Exec(ctx, `DROP ROLE IF EXISTS `+role)
		}
		if _, err := c.Exec(ctx, `DROP SCHEMA `+name+` CASCADE`); err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})
	s.AdminDSN = withParams(admin, "", "", map[string]string{"search_path": name})

	sc, err := pgx.Connect(ctx, s.AdminDSN)
	if err != nil {
		t.Fatalf("connect to the schema: %v", err)
	}
	defer sc.Close(context.Background())
	files, err := MigrationFiles()
	if err != nil || len(files) == 0 {
		t.Fatalf("migrations/flight: %v", err)
	}
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sc.Exec(ctx, string(body)); err != nil {
			t.Fatalf("apply %s: %v", filepath.Base(f), err)
		}
	}
	roles, err := os.ReadFile(filepath.Join(repoRoot(), "migrations", "flight", "roles.sql.example"))
	if err != nil {
		t.Fatal(err)
	}
	// Roles are cluster-wide: two tests creating them together must not race, so the check-and-create
	// of the groups runs under one advisory lock.
	if _, err := sc.Exec(ctx, `SELECT pg_advisory_lock(4242001)`); err != nil {
		t.Fatal(err)
	}
	_, err = sc.Exec(ctx, string(roles))
	_, _ = sc.Exec(ctx, `SELECT pg_advisory_unlock(4242001)`)
	if err != nil {
		t.Fatalf("apply roles.sql.example (the test user needs CREATEROLE): %v", err)
	}
	const pw = "flight-test-pw"
	for _, g := range []struct{ login, group string }{{reader, "flight_directory_reader"}, {importer, "flight_directory_importer"}} {
		if _, err := sc.Exec(ctx, fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' IN ROLE %s`, g.login, pw, g.group)); err != nil {
			t.Fatalf("create login %s: %v", g.login, err)
		}
		if _, err := sc.Exec(ctx, fmt.Sprintf(`GRANT USAGE ON SCHEMA %s TO %s`, name, g.login)); err != nil {
			t.Fatal(err)
		}
	}
	s.ReaderDSN = withParams(admin, reader, pw, map[string]string{"search_path": name})
	s.ImporterDSN = withParams(admin, importer, pw, map[string]string{"search_path": name})
	return s
}

// Exec runs statements as the test database user inside the schema.
func (s *Schema) Exec(t testing.TB, sql string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c, err := pgx.Connect(ctx, s.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	if _, err := c.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Count returns the single integer a query yields.
func (s *Schema) Count(t testing.TB, sql string, args ...any) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c, err := pgx.Connect(ctx, s.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	var n int
	if err := c.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// ReaderDSNWithSearchPath is ReaderDSN looking at another schema (for example an empty one).
func (s *Schema) ReaderDSNWithSearchPath(path string) string {
	u, err := url.Parse(s.ReaderDSN)
	if err != nil {
		panic(err)
	}
	q := u.Query()
	q.Set("search_path", path)
	u.RawQuery = q.Encode()
	return u.String()
}
