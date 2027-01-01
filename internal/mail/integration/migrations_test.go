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
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/testutil"
)

const migrationsDir = "../../../migrations/mail"

func TestMigrationDirectoryChecksum(t *testing.T) {
	dir, err := migrate.NewLocalDir(migrationsDir)
	if err != nil {
		t.Fatal(err)
	}
	if err = migrate.Validate(dir); err != nil {
		t.Fatalf("atlas.sum does not match the files; regenerate with make mail-migration: %v", err)
	}
}

// The versioned files must produce exactly the schema Ent expects, and the database itself must
// refuse what would break the business: two unreleased mailboxes on one address, and an address
// freed before its account is gone.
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
	if err = exec(`INSERT INTO plans (id, kind, name, domain, currency, created_at, updated_at) VALUES ('p','mailbox','x','mail.example.test','CNY',now(),now())`); err != nil {
		t.Fatal(err)
	}
	if err = exec(`INSERT INTO orders (id, kind, price_minor, currency, starts_at, expires_at, created_at, updated_at, plan_id) VALUES ('o','mailbox',0,'CNY',now(),now()+interval '1 day',now(),now(),'p')`); err != nil {
		t.Fatal(err)
	}
	box := func(id, email, status, released string) error {
		return exec(`INSERT INTO mailboxes (id, email, domain, status, released_at, created_at, updated_at, order_id) VALUES ($1,$2,'mail.example.test',$3,`+released+`,now(),now(),'o')`, id, email, status)
	}
	for i, id := range []string{"gone1", "gone2"} {
		if err = box(id, "a@mail.example.test", "deleted", "now()"); err != nil {
			t.Fatalf("released address %d: %v", i, err)
		}
	}
	if err = box("live", "a@mail.example.test", "active", "NULL"); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"o1", "o2", "o3", "o4"} {
		if err = exec(`INSERT INTO orders (id, kind, price_minor, currency, starts_at, expires_at, created_at, updated_at, plan_id) VALUES ($1,'custom_domain',0,'CNY',now(),now()+interval '1 day',now(),now(),'p')`, id); err != nil {
			t.Fatalf("order %d: %v", i, err)
		}
	}
	dom := func(id, order, name, status, released string) error {
		return exec(`INSERT INTO domains (id, order_id, name, host_domain, status, released_at, created_at, updated_at) VALUES ($1,$2,$3,'mail.example.test',$4,`+released+`,now(),now())`, id, order, name, status)
	}
	if err = dom("dgone", "o1", "own.example.test", "deleted", "now()"); err != nil {
		t.Fatal(err)
	}
	if err = dom("dlive", "o2", "own.example.test", "pending_dns", "NULL"); err != nil {
		t.Fatal(err)
	}
	if err = exec(`INSERT INTO plans (id, kind, name, domain, currency, price_minor, purchasable, created_at, updated_at) VALUES ('sold','mailbox','x','mail.example.test','USD',100,true,now(),now())`); err != nil {
		t.Fatal(err)
	}
	buy := func(id, user, local, kind, status, order string) error {
		return exec(`INSERT INTO purchases (id, user_id, kind, plan_id, order_id, local_part, domain, years, amount_minor, currency, status, reserved_until, created_at, updated_at)
			VALUES ($1,$2,$3,'sold',`+order+`,$4,'mail.example.test',1,100,'USD',$5,now(),now(),now())`, id, user, kind, local, status)
	}
	for _, err := range []error{buy("b1", "u1", "one", "new", "awaiting_payment", "NULL"), buy("b2", "u1", "one", "new", "closed", "NULL"),
		buy("b3", "u1", "two", "renew", "awaiting_payment", "'o1'"), buy("b4", "u1", "two", "renew", "closed", "'o1'")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for what, err := range map[string]error{
		"a second unpaid purchase of a user":         buy("c1", "u1", "three", "new", "awaiting_payment", "NULL"),
		"a second unpaid purchase of an address":     buy("c2", "u2", "one", "new", "awaiting_payment", "NULL"),
		"a second unpaid renewal of an order":        buy("c3", "u2", "two", "renew", "awaiting_payment", "'o1'"),
		"a renewal of nothing":                       buy("c4", "u2", "two", "renew", "awaiting_payment", "NULL"),
		"a delivered purchase without an order":      buy("c5", "u2", "four", "new", "fulfilled", "NULL"),
		"a free purchase":                            exec(`UPDATE purchases SET amount_minor = 0`),
		"a custom domain for sale":                   exec(`INSERT INTO plans (id, kind, name, domain, currency, price_minor, renewable, created_at, updated_at) VALUES ('d','custom_domain','x','mail.example.test','USD',100,true,now(),now())`),
		"a plan for sale without a price":            exec(`UPDATE plans SET price_minor = 0 WHERE id = 'sold'`),
		"a plan for sale in another currency":        exec(`UPDATE plans SET currency = 'CNY' WHERE id = 'sold'`),
		"a second unreleased domain of one name":     dom("ddup", "o3", "own.example.test", "failed", "NULL"),
		"a domain in use that was never verified":    dom("dact", "o4", "new.example.test", "active", "NULL"),
		"a released domain that is not deleted":      dom("drel", "o4", "new.example.test", "cancelled", "now()"),
		"two domains under one order":                dom("dtwo", "o2", "new.example.test", "failed", "NULL"),
		"a second unreleased mailbox on one address": box("dup", "a@mail.example.test", "cancelled", "NULL"),
		"an upper-case address":                      box("upper", "B@mail.example.test", "active", "NULL"),
		"a released mailbox that is not deleted":     box("early", "b@mail.example.test", "cancelled", "now()"),
		"a deleted mailbox that is not released":     box("late", "c@mail.example.test", "deleted", "NULL"),
		"a negative price":                           exec(`UPDATE plans SET price_minor = -1`),
		"an order that ends before it starts":        exec(`UPDATE orders SET expires_at = starts_at`),
		"a hosted domain without an administrator":   exec(`INSERT INTO hosted_domains (name, status, max_accounts, created_at) VALUES ('a.example.test','enabled',1,now())`),
		"a hosted domain without a limit":            exec(`INSERT INTO hosted_domains (name, status, admin_subject, created_at) VALUES ('a.example.test','disabled','a@example.test',now())`),
	} {
		if err == nil {
			t.Errorf("the database accepted %s", what)
		}
	}
}

// Scenario 17: a database that already has plans is upgraded, and none of them is for sale.
func TestUpgradeSellsNothing(t *testing.T) {
	scoped := testutil.Schema(t)
	files, err := filepath.Glob(filepath.Join(migrationsDir, "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	upgraded := false
	for _, f := range files {
		if strings.HasSuffix(f, "_purchases.sql") {
			upgraded = true
			for _, currency := range []string{"USD", "CNY"} {
				if _, err = scoped.ExecContext(t.Context(), `INSERT INTO plans (id, kind, name, domain, price_minor, currency, created_at, updated_at) VALUES ($1,'mailbox','x','mail.example.test',4321,$1,now(),now())`, currency); err != nil {
					t.Fatal(err)
				}
			}
		}
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = scoped.ExecContext(t.Context(), string(body)); err != nil {
			t.Fatalf("%s: %v", filepath.Base(f), err)
		}
	}
	var plans, sold int
	if err = scoped.QueryRowContext(t.Context(), `SELECT count(*), count(*) FILTER (WHERE purchasable OR renewable) FROM plans`).Scan(&plans, &sold); err != nil || !upgraded || plans != 2 || sold != 0 {
		t.Fatalf("%d of %d plans are for sale after the upgrade (%v)", sold, plans, err)
	}
}

// The version before only keeps names in hosted_domains, to lock them. After the upgrade they are not
// hosted until the configuration is imported, and that version can still add a name while it runs.
func TestUpgradeOfHostedDomains(t *testing.T) {
	scoped := testutil.Schema(t)
	files, err := filepath.Glob(filepath.Join(migrationsDir, "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	exec := func(q string) {
		t.Helper()
		if _, err := scoped.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	lock := func(name string) {
		t.Helper()
		exec(`INSERT INTO hosted_domains (name, created_at) VALUES ('` + name + `', now()) ON CONFLICT (name) DO UPDATE SET name = hosted_domains.name`)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_hosted_domains.sql") {
			lock("before.example.test")
			exec(`INSERT INTO audit_logs (id, actor_kind, action, result, created_at) VALUES ('old', 'system', 'mailbox.expire', 'ok', now())`)
		}
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(body))
	}
	lock("before.example.test")
	lock("after.example.test")
	var names, hosted int
	if err = scoped.QueryRowContext(t.Context(), `SELECT count(*), count(*) FILTER (WHERE status <> 'unmanaged' OR admin_subject <> '' OR max_accounts <> 0) FROM hosted_domains`).Scan(&names, &hosted); err != nil || names != 2 || hosted != 0 {
		t.Fatalf("%d of %d names are hosted after the upgrade (%v)", hosted, names, err)
	}
	db := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, scoped)))
	if old, err := db.AuditLog.Get(t.Context(), "old"); err != nil || old.Changes != nil {
		t.Fatalf("an audit record of the version before: %+v, %v", old, err)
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
