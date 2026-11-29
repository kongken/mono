package integration

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"ariga.io/atlas/sql/migrate"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/kongken/mono/internal/filesrv/ent"
	"github.com/kongken/mono/internal/filesrv/testutil"
)

const migrationsDir = "../../../migrations/filesrv"

func TestMigrationDirectoryChecksum(t *testing.T) {
	dir, err := migrate.NewLocalDir(migrationsDir)
	if err != nil {
		t.Fatal(err)
	}
	if err = migrate.Validate(dir); err != nil {
		t.Fatalf("atlas.sum does not match the files; regenerate with make filesrv-migration: %v", err)
	}
	files, _ := filepath.Glob(filepath.Join(migrationsDir, "*.sql"))
	for _, f := range files {
		body, _ := os.ReadFile(f)
		if up := strings.ToUpper(string(body)); strings.Contains(up, "DROP TABLE") || strings.Contains(up, "DROP COLUMN") || strings.Contains(up, "TRUNCATE") {
			t.Fatalf("%s: destructive statements belong in a manual, reviewed script, not in a startup migration", f)
		}
	}
}

// The versioned files, applied the way the deployment notes say, must produce
// exactly the schema Ent expects, and the database must enforce the invariants
// the service relies on: unique references and idempotency keys, one claim per
// (file, consumer, reference), and a cleanup queue without identity columns.
func TestVersionedMigrationsMatchEntAndEnforceInvariants(t *testing.T) {
	scoped, _ := testutil.Schema(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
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
		tx, err := scoped.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.ExecContext(ctx, string(body)); err != nil {
			_ = tx.Rollback()
			t.Fatalf("%s: %v", filepath.Base(f), err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, scoped)))
	reference := testutil.DB(t)
	if got, want := pending(t, ctx, client), pending(t, ctx, reference); got != want {
		t.Fatalf("migrations differ from the Ent schema.\nmigrated database wants:\n%s\nEnt-created database wants:\n%s", got, want)
	}

	exec := func(q string, args ...any) error {
		_, err := scoped.ExecContext(ctx, q, args...)
		return err
	}
	insertFile := func(id, ref, key string) error {
		return exec(`INSERT INTO files (id, file_ref, owner_id, namespace, idempotency_key, request_hash, state, upload_key, object_key, thumbnail_key, filename, content_type, size_bytes, upload_expires_at, created_at, updated_at)
			VALUES ($1::varchar,$2,'u1','tripmap',$3,'h','pending',$1::varchar||'-u',$1::varchar||'-o',$1::varchar||'-t','a.png','image/png',1,now(),now(),now())`, id, ref, key)
	}
	if err := insertFile("f1", "fil_aaaaaaaaaaaaaaaaaaaaaaaaaa", "key-one-0001"); err != nil {
		t.Fatal(err)
	}
	mustFail := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("the database accepted: %s", what)
		}
	}
	mustFail("a second file with the same file_ref", insertFile("f2", "fil_aaaaaaaaaaaaaaaaaaaaaaaaaa", "key-two-0002"))
	mustFail("a second file with the same idempotency key for one owner and namespace", insertFile("f3", "fil_bbbbbbbbbbbbbbbbbbbbbbbbbb", "key-one-0001"))
	if err := exec(`INSERT INTO file_claims (id, file_id, consumer, consumer_ref, created_at) VALUES ('c1','f1','tripmap','med_a',now())`); err != nil {
		t.Fatal(err)
	}
	mustFail("a duplicate claim", exec(`INSERT INTO file_claims (id, file_id, consumer, consumer_ref, created_at) VALUES ('c2','f1','tripmap','med_a',now())`))
	mustFail("a claim for a missing file", exec(`INSERT INTO file_claims (id, file_id, consumer, consumer_ref, created_at) VALUES ('c3','nope','tripmap','med_a',now())`))
	if err := exec(`DELETE FROM files WHERE id='f1'`); err != nil {
		t.Fatal(err)
	}
	var claims int
	if err := scoped.QueryRowContext(ctx, `SELECT count(*) FROM file_claims`).Scan(&claims); err != nil || claims != 0 {
		t.Fatalf("deleting a file must delete its claims: %d %v", claims, err)
	}
	rows, err := scoped.QueryContext(ctx, `SELECT column_name FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'file_cleanup_objects' ORDER BY column_name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err = rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	if got := strings.Join(cols, ","); got != "attempts,delete_after,id,object_key" {
		t.Fatalf("the cleanup queue must hold no owner, file name or business reference, columns: %s", got)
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
