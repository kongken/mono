package application

import (
	"context"
	"time"

	"github.com/kongken/mono/internal/tripmap/ent/mediaobject"
	"github.com/kongken/mono/internal/tripmap/ent/timelinemutation"
)

// RunMediaMaintenance is idempotent across replicas. It only touches Tripmap's own rows: expired mutation
// receipts and attachments whose upload never completed. The file behind such a reservation is filesrv's
// to reap (an unfinished upload expires there); Tripmap holds no objects and no cleanup queue.
func RunMediaMaintenance(ctx context.Context, st *Store, now time.Time) error {
	if _, err := st.DB.TimelineMutation.Delete().Where(timelinemutation.ExpiresAtLTE(now.UTC())).Exec(ctx); err != nil {
		return err
	}
	_, err := st.DB.MediaObject.Delete().Where(mediaobject.Or(
		mediaobject.StatusEQ(mediaobject.StatusDeleting),
		mediaobject.And(mediaobject.StatusEQ(mediaobject.StatusPending), mediaobject.CreatedAtLTE(now.Add(-24*time.Hour))),
	)).Exec(ctx)
	return err
}
