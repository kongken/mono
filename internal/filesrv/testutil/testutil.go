// Package testutil provides an isolated PostgreSQL schema for filesrv tests.
// Tests are skipped unless FILESRV_TEST_POSTGRES_DSN (or the shared
// TRIPMAP_TEST_POSTGRES_DSN of make test-integration) is set. Each test gets a
// throwaway schema, so no development data is touched.
package testutil

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kongken/mono/internal/filesrv/ent"
)

// DSN returns the test PostgreSQL DSN or skips the test.
func DSN(t testing.TB) string {
	t.Helper()
	for _, name := range []string{"FILESRV_TEST_POSTGRES_DSN", "TRIPMAP_TEST_POSTGRES_DSN"} {
		if dsn := os.Getenv(name); dsn != "" {
			return dsn
		}
	}
	t.Skip("set FILESRV_TEST_POSTGRES_DSN (or TRIPMAP_TEST_POSTGRES_DSN, see make test-integration)")
	return ""
}

// Schema creates a throwaway schema and returns a database handle whose
// search_path is that schema. Everything is removed on cleanup.
func Schema(t testing.TB) (*sql.DB, string) {
	t.Helper()
	dsn := DSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	schema := "filesrv_test_" + uuid.NewString()[:8]
	if _, err = admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`) })
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = schema
	scoped := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = scoped.Close() })
	return scoped, schema
}

// DB returns an Ent client bound to a throwaway schema with the tables created.
func DB(t testing.TB) *ent.Client {
	t.Helper()
	scoped, _ := Schema(t)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, scoped)))
	t.Cleanup(func() { _ = client.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := client.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	return client
}
