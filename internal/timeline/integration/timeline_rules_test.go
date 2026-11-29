package integration

import (
	"sync"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/timeline/application"
	"github.com/kongken/mono/internal/timeline/ent"
	"github.com/kongken/mono/internal/timeline/ent/category"
	timelinev1 "github.com/kongken/mono/pkg/proto/timeline/v1"
)

// newEntOnMigrationDB builds Ent on the throwaway schema from newMigrationDB so
// the application rules run against the real PostgreSQL dialect and indexes.
func newEntOnMigrationDB(t *testing.T, m *migrationDB) *ent.Client {
	t.Helper()
	db := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, m.DB)))
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Schema.Create(m.ctx); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	return db
}

// TestConcurrentFirstCategoryInitCreatesDefaultsOnce is the regression test for
// the idempotent per-user default-category initialization: the first concurrent
// requests must all succeed and leave exactly one default set.
func TestConcurrentFirstCategoryInitCreatesDefaultsOnce(t *testing.T) {
	m := newMigrationDB(t)
	db := newEntOnMigrationDB(t, m)
	svc := application.NewTimelineService(db)
	user := "timeline-category-race-" + uuid.NewString()[:8]
	ctx := rpcauth.WithCall(m.ctx, rpcauth.Call{UserID: user})

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.ListCategories(ctx, &timelinev1.ListCategoriesRequest{}); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent first init failed: %v", err)
	}

	rows, err := db.Category.Query().Where(category.UserIDEQ(user)).All(m.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 22 {
		t.Fatalf("categories=%d, want 22", len(rows))
	}
	others := 0
	for _, row := range rows {
		if row.IsOther {
			others++
		}
	}
	if others != 1 {
		t.Fatalf(`"其他" rows=%d, want 1`, others)
	}
}
