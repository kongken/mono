package integration

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kongken/mono/internal/tripmap/ent"
	"github.com/redis/go-redis/v9"
)

func TestPostgresSchema(t *testing.T) {
	dsn := os.Getenv("TRIPMAP_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TRIPMAP_TEST_POSTGRES_DSN for live PostgreSQL checks")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := "tripmap_test_" + uuid.New().String()[:8]
	if _, err = db.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = db.ExecContext(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`) }()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = schema
	scoped := stdlib.OpenDB(*cfg)
	defer scoped.Close()
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, scoped)))
	if err = client.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	user, err := client.User.Create().SetDisplayName("integration test").Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	visit := func() *ent.CityVisitCreate {
		return client.CityVisit.Create().SetUserID(user.ID).SetRegionCode("330100").SetRegionName("杭州市").SetProvinceCode("330000").SetColor("#4b937d").SetTravelDate("2026-10-12").SetNote("西湖")
	}
	if _, err = visit().Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = visit().Save(ctx); !ent.IsConstraintError(err) {
		t.Fatalf("duplicate city accepted: %v", err)
	}
	if _, err = client.ProvinceMark.Create().SetUserID(user.ID).SetProvinceCode("330000").SetColor("#719fc6").Save(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = visit().SetRegionCode("330200").SetColor("invalid").Save(ctx); err == nil {
		t.Fatal("invalid color accepted")
	}
	if _, err = visit().SetRegionCode("330200").SetTravelDate("2026-02-30").Save(ctx); err == nil {
		t.Fatal("invalid calendar date accepted")
	}
	if _, err = visit().SetRegionCode("330200").SetNote(strings.Repeat("🌊", 501)).Save(ctx); err == nil {
		t.Fatal("note exceeding frontend UTF-16 limit accepted")
	}
	if _, err = client.CityVisit.Delete().Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if count, err := client.ProvinceMark.Query().Count(ctx); err != nil || count != 1 {
		t.Fatalf("city deletion affected province: %d %v", count, err)
	}
	if err = client.User.DeleteOneID(user.ID).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if count, err := client.ProvinceMark.Query().Count(ctx); err != nil || count != 0 {
		t.Fatalf("owner cascade failed: %d %v", count, err)
	}
}
func TestRedisRoundTrip(t *testing.T) {
	address := os.Getenv("TRIPMAP_TEST_REDIS_ADDR")
	if address == "" {
		t.Skip("set TRIPMAP_TEST_REDIS_ADDR for live Redis checks")
	}
	client := redis.NewClient(&redis.Options{Addr: address, Password: os.Getenv("TRIPMAP_TEST_REDIS_PASSWORD")})
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	key := "tripmap:test:" + uuid.NewString()
	defer client.Del(context.Background(), key)
	if err := client.Set(ctx, key, "roundtrip", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if value, err := client.Get(ctx, key).Result(); err != nil || value != "roundtrip" {
		t.Fatalf("redis roundtrip: %q %v", value, err)
	}
}
