package integration

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/testutil"
)

const migrationsDir = "../../../migrations/billing"

func TestMigrationDirectoryChecksum(t *testing.T) {
	dir, err := migrate.NewLocalDir(migrationsDir)
	if err != nil {
		t.Fatal(err)
	}
	if err = migrate.Validate(dir); err != nil {
		t.Fatalf("atlas.sum does not match the files; regenerate with make billing-migration: %v", err)
	}
}

// The versioned files must produce exactly the schema Ent expects, and the database itself must
// refuse what would cost money: a second payment or refund for the same thing, and money on record
// without the Stripe payment it came from.
func TestVersionedMigrationsMatchEntAndEnforceInvariants(t *testing.T) {
	scoped := testutil.Schema(t)
	ctx := t.Context()
	files, err := filepath.Glob(filepath.Join(migrationsDir, "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("migrations missing: %v %v", files, err)
	}
	sort.Strings(files)
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = scoped.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", filepath.Base(f), err)
		}
	}
	reference, _ := testutil.DB(t)
	if got, want := pending(t, ctx, ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, scoped)))), pending(t, ctx, reference); got != want {
		t.Fatalf("migrations differ from the Ent schema.\nmigrated database wants:\n%s\nEnt-created database wants:\n%s", got, want)
	}

	exec := func(q string, args ...any) error { _, err := scoped.ExecContext(ctx, q, args...); return err }
	pay := func(id, reference, status, session, intent, paid string) error {
		return exec(`INSERT INTO payments (id, product, reference, amount_minor, currency, status, provider_session_id, provider_payment_id, livemode, expires_at, paid_at, created_at, updated_at)
			VALUES ($1,'mail',$2,100,'USD',$3,$4,$5,false,now(),`+paid+`,now(),now())`, id, reference, status, session, intent)
	}
	back := func(id, payment, status string) error {
		return exec(`INSERT INTO refunds (id, payment_id, amount_minor, reason_code, status, created_at, updated_at) VALUES ($1,$2,100,'admin',$3,now(),now())`, id, payment, status)
	}
	result := func(id, payment, kind string) error {
		return exec(`INSERT INTO settlements (id, payment_id, kind, created_at, updated_at) VALUES ($1,$2,$3,now(),now())`, id, payment, kind)
	}
	for what, err := range map[string]error{
		"a new payment":          pay("p1", "r1", "created", "", "", "NULL"),
		"another without a page": pay("p2", "r2", "created", "", "", "NULL"),
		"a paid payment":         pay("p3", "r3", "paid", "cs_3", "pi_3", "now()"),
	} {
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	for _, err := range []error{back("f1", "p3", "failed"), back("f2", "p3", "failed"), back("f3", "p3", "requested"), result("s1", "p3", "paid"), result("s2", "p3", "refunded")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for what, err := range map[string]error{
		"a second payment of one reference":       pay("p4", "r1", "created", "", "", "NULL"),
		"two payments on one page":                pay("p5", "r5", "open", "cs_3", "", "NULL"),
		"two payments with one Stripe payment":    pay("p6", "r6", "paid", "cs_6", "pi_3", "now()"),
		"a paid payment without a Stripe payment": pay("p7", "r7", "paid", "cs_7", "", "now()"),
		"a paid payment without a time":           pay("p8", "r8", "paid", "cs_8", "pi_8", "NULL"),
		"an open payment without a page":          pay("p9", "r9", "open", "", "", "NULL"),
		"an amount of zero":                       exec(`UPDATE payments SET amount_minor = 0`),
		"more refunded than paid":                 exec(`UPDATE payments SET refunded_minor = 101`),
		"a second refund that has not failed":     back("f4", "p3", "succeeded"),
		"the same result twice":                   result("s3", "p3", "paid"),
	} {
		if err == nil {
			t.Errorf("the database accepted %s", what)
		}
	}
}

func pending(t *testing.T, ctx context.Context, c *ent.Client) string {
	t.Helper()
	var b bytes.Buffer
	if err := c.Schema.WriteTo(ctx, &b); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(b.String())
}
