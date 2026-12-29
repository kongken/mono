// Package testutil provides an isolated PostgreSQL schema and Redis key prefix for the mail
// tests. Tests are skipped unless TRIPMAP_TEST_POSTGRES_DSN and TRIPMAP_TEST_REDIS_ADDR are set
// (make test-integration); the mail tests share the development servers of the other products
// but never touch their data.
package testutil

import (
	"context"
	"database/sql"
	"os"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/redis/go-redis/v9"
)

// Schema returns a connection bound to an empty throwaway schema, removed on cleanup.
func Schema(t testing.TB) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TRIPMAP_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TRIPMAP_TEST_POSTGRES_DSN (make test-integration)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	schema := "mail_test_" + uuid.NewString()[:8]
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
	return scoped
}

// creating lets parallel tests create their tables one after the other.
var creating sync.Mutex

// DB returns an Ent client on a throwaway schema with the tables created, and its connection.
func DB(t testing.TB) (*ent.Client, *sql.DB) {
	t.Helper()
	scoped := Schema(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, scoped)))
	// Ent rewrites its package-level table definitions while it creates them.
	creating.Lock()
	defer creating.Unlock()
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	return db, scoped
}

// Redis returns a client and a key prefix nobody else uses.
func Redis(t testing.TB) (*redis.Client, string) {
	t.Helper()
	addr := os.Getenv("TRIPMAP_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set TRIPMAP_TEST_REDIS_ADDR (make test-integration)")
	}
	c := redis.NewClient(&redis.Options{Addr: addr, Password: os.Getenv("TRIPMAP_TEST_REDIS_PASSWORD")})
	t.Cleanup(func() { _ = c.Close() })
	return c, "mail_test_" + uuid.NewString()[:8] + ":"
}
