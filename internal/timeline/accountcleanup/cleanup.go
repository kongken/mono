package accountcleanup

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/kongken/mono/internal/timeline/ent"
	"github.com/kongken/mono/internal/timeline/ent/entry"
	"github.com/kongken/mono/internal/timeline/ent/mediaobject"
	"github.com/kongken/mono/internal/timeline/ent/receipt"
	"time"
)

const ReceiptRetention = 30 * 24 * time.Hour

// ExpireReceipts removes immutable mutation receipts beyond their replay window.
// Callers should run this from the timeline maintenance schedule.
func ExpireReceipts(ctx context.Context, db *ent.Client, now time.Time) (int, error) {
	if db == nil {
		return 0, errors.New("database unavailable")
	}
	return db.Receipt.Delete().Where(receipt.CreatedAtLT(now.UTC().Add(-ReceiptRetention))).Exec(ctx)
}

var ErrTombstoneNotFound = errors.New("media delete receipt not found")

type Store struct {
	DB *ent.Client
}

// ReplayMediaTombstone returns the immutable snapshot for a media delete
// mutation. It remains available after the media row and object are cleaned.
func ReplayMediaTombstone(ctx context.Context, db *ent.Client, userID, mutationID, mediaRef string) (map[string]any, error) {
	if db == nil || userID == "" || mutationID == "" || mediaRef == "" {
		return nil, ErrTombstoneNotFound
	}
	r, err := db.Receipt.Query().Where(receipt.UserIDEQ(userID), receipt.MutationIDEQ(mutationID), receipt.MediaRefEQ(mediaRef), receipt.OperationEQ("media_delete")).Only(ctx)
	if err != nil {
		return nil, ErrTombstoneNotFound
	}
	var snapshot map[string]any
	if err := json.Unmarshal(r.ResultSnapshot, &snapshot); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// Run removes all Timeline rows of the account. Attachment files are not Timeline's: filesrv removes them
// through its own DeleteAccountData step, so nothing is queued here. It is safe to retry.
func Run(ctx context.Context, st *Store, userID string) error {
	if userID == "" {
		return errors.New("user_id required")
	}
	if st == nil || st.DB == nil {
		return errors.New("store unavailable")
	}
	tx, err := st.DB.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.MediaObject.Delete().Where(mediaobject.UserID(userID)).Exec(ctx); err != nil {
		return err
	}
	if _, err = tx.Entry.Delete().Where(entry.UserID(userID)).Exec(ctx); err != nil {
		return err
	}
	if _, err = tx.Receipt.Delete().Where(receipt.UserIDEQ(userID)).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}
