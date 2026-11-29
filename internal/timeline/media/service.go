// Package media is Timeline's business side of attachments: which entry an attachment belongs to, who may
// see it and what its receipts say. It holds no object storage. The file itself (bytes, signing, processing,
// physical deletion) is filesrv's; this package keeps the opaque file_ref and decides, per call, whether the
// caller may use it. The BFF orchestrates both services.
package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql/sqlgraph"
	"github.com/kongken/mono/internal/timeline/ent"
	"github.com/kongken/mono/internal/timeline/ent/entry"
	"github.com/kongken/mono/internal/timeline/ent/mediaobject"
	"github.com/kongken/mono/internal/timeline/ent/receipt"
	"github.com/kongken/mono/internal/timeline/refs"
)

var (
	ErrNotFound = errors.New("media not found")
	ErrInvalid  = errors.New("invalid media request")
	// ErrConflict reports a mutation_id that was already used for a different request.
	ErrConflict = errors.New("mutation_id was already used for a different request")
	// ErrQuota reports an entry that already holds the maximum number of attachments.
	ErrQuota = errors.New("attachment limit reached for this entry")
)

// MaxPerEntry is how many attachments an entry may hold (ready ones plus uploads still in flight).
const MaxPerEntry = 20

// PendingRetention is how long an unconfirmed reservation is kept after its upload window closed, so a
// confirmation that is still being retried can find its row.
const PendingRetention = time.Hour

// Consumer is the name Timeline claims files under at filesrv.
const Consumer = "timeline"

type Store struct {
	DB  *ent.Client
	Now func() time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Reservation is a pending attachment for an entry. FileRef is the reservation the BFF obtained at filesrv.
type Reservation struct {
	EntryRef, Filename, ContentType string
	SizeBytes                       int64
	MutationID, FileRef             string
	ExpiresAt                       time.Time
}

// Media is an attachment as the API shows it. It never carries the file_ref.
type Media struct {
	Ref, EntryRef, Filename, ContentType, Status string
	SizeBytes                                    int64
	Revision                                     int
	CreatedAt                                    time.Time
}

// Ready is the canonical file filesrv produced for a confirmed upload.
type Ready struct {
	FileRef, ContentType string
	SizeBytes            int64
	Width, Height        int
}

func validFileRef(ref string) bool { return strings.HasPrefix(ref, "fil_") && len(ref) > len("fil_") }

func toMedia(m *ent.MediaObject) *Media {
	return &Media{Ref: m.PublicRef, EntryRef: m.EntryPublicRef, Filename: m.Filename, ContentType: m.ContentType, SizeBytes: m.SizeBytes, Status: m.State.String(), Revision: m.Revision, CreatedAt: m.CreatedAt}
}

func (s *Store) ready() bool { return s != nil && s.DB != nil }

// Reserve records the pending attachment. The same mutation_id with the same request returns the same row
// (and extends its upload window); a different request under that id is a conflict.
func Reserve(ctx context.Context, st *Store, userID string, r Reservation) (*Media, error) {
	filename := strings.TrimSpace(r.Filename)
	if !st.ready() || userID == "" || !refs.Valid(r.EntryRef, "ent_") || filename == "" || r.ContentType == "" || r.SizeBytes <= 0 || r.MutationID == "" || !validFileRef(r.FileRef) || r.ExpiresAt.IsZero() {
		return nil, ErrInvalid
	}
	for attempt := 0; attempt < 2; attempt++ {
		m, err := reserveOnce(ctx, st, userID, r, filename)
		if err == nil || !sqlgraph.IsConstraintError(err) {
			return m, err
		}
		// A concurrent retry created the row first; the second pass finds it and replays.
	}
	return nil, ErrInvalid
}

func reserveOnce(ctx context.Context, st *Store, userID string, r Reservation, filename string) (*Media, error) {
	tx, err := st.DB.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	e, err := tx.Entry.Query().Where(entry.UserID(userID), entry.PublicRefEQ(r.EntryRef), entry.DeletedAtIsNil()).Only(ctx)
	if err != nil {
		return nil, ErrNotFound
	}
	if existing, qerr := tx.MediaObject.Query().Where(mediaobject.UserID(userID), mediaobject.MutationIDEQ(r.MutationID)).Only(ctx); qerr == nil {
		if existing.EntryID != e.ID || existing.Filename != filename || existing.ContentType != r.ContentType || existing.SizeBytes != r.SizeBytes || existing.FileRef != r.FileRef {
			return nil, ErrConflict
		}
		if existing.State == mediaobject.StatePending {
			if existing, err = existing.Update().SetUploadExpiresAt(r.ExpiresAt).Save(ctx); err != nil {
				return nil, err
			}
		}
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return toMedia(existing), nil
	} else if !ent.IsNotFound(qerr) {
		return nil, qerr
	}
	// Ready attachments and uploads still inside their window count; an abandoned reservation does not.
	n, err := tx.MediaObject.Query().Where(mediaobject.UserID(userID), mediaobject.EntryID(e.ID), mediaobject.Or(
		mediaobject.StateEQ(mediaobject.StateReady),
		mediaobject.And(mediaobject.StateEQ(mediaobject.StatePending), mediaobject.UploadExpiresAtGT(st.now())),
	)).Count(ctx)
	if err != nil {
		return nil, err
	}
	if n >= MaxPerEntry {
		return nil, ErrQuota
	}
	m, err := tx.MediaObject.Create().SetPublicRef(refs.New("med_")).SetUserID(userID).SetEntryID(e.ID).SetEntryPublicRef(e.PublicRef).
		SetMutationID(r.MutationID).SetFilename(filename).SetContentType(r.ContentType).SetSizeBytes(r.SizeBytes).SetFileRef(r.FileRef).
		SetState(mediaobject.StatePending).SetUploadExpiresAt(r.ExpiresAt).Save(ctx)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return toMedia(m), nil
}

// ForComplete returns the attachment the BFF is about to confirm and the file it points at. A deleted,
// foreign or unknown attachment, or one on a trashed entry, is NOT_FOUND so nothing gets claimed for it.
func ForComplete(ctx context.Context, st *Store, userID, mediaRef, mutationID string) (*Media, string, error) {
	if !st.ready() || userID == "" || !refs.Valid(mediaRef, "med_") || mutationID == "" {
		return nil, "", ErrInvalid
	}
	m, err := st.DB.MediaObject.Query().Where(mediaobject.UserID(userID), mediaobject.PublicRefEQ(mediaRef),
		mediaobject.StateNEQ(mediaobject.StateDeleting), mediaobject.HasEntryWith(entry.DeletedAtIsNil())).Only(ctx)
	if err != nil {
		return nil, "", ErrNotFound
	}
	if m.MutationID != mutationID {
		return nil, "", ErrConflict
	}
	return toMedia(m), m.FileRef, nil
}

// Confirm marks the attachment ready with the metadata filesrv produced. It is idempotent: a ready
// attachment is returned unchanged. A trashed entry rejects confirmation until restored.
func Confirm(ctx context.Context, st *Store, userID, mediaRef, mutationID string, f Ready) (*Media, error) {
	if !st.ready() || userID == "" || !refs.Valid(mediaRef, "med_") || mutationID == "" || !validFileRef(f.FileRef) || f.SizeBytes <= 0 || f.ContentType == "" {
		return nil, ErrInvalid
	}
	tx, err := st.DB.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	m, err := tx.MediaObject.Query().Where(mediaobject.UserID(userID), mediaobject.PublicRefEQ(mediaRef),
		mediaobject.HasEntryWith(entry.DeletedAtIsNil())).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if m.MutationID != mutationID || m.FileRef != f.FileRef {
		return nil, ErrConflict
	}
	switch m.State {
	case mediaobject.StateReady:
		if err = tx.Commit(); err != nil {
			return nil, err
		}
		return toMedia(m), nil
	case mediaobject.StateDeleting:
		return nil, ErrNotFound
	}
	u := m.Update().SetState(mediaobject.StateReady).SetRevision(m.Revision + 1).SetContentType(f.ContentType).SetSizeBytes(f.SizeBytes)
	if f.Width > 0 && f.Height > 0 {
		u = u.SetWidth(f.Width).SetHeight(f.Height)
	}
	if m, err = u.Save(ctx); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return toMedia(m), nil
}

// List returns the ready attachments of an entry the caller owns; a trashed entry has none.
func List(ctx context.Context, st *Store, userID, entryRef string) ([]*Media, error) {
	if !st.ready() || userID == "" || !refs.Valid(entryRef, "ent_") {
		return nil, ErrInvalid
	}
	rows, err := st.DB.MediaObject.Query().Where(mediaobject.UserID(userID), mediaobject.EntryPublicRefEQ(entryRef), mediaobject.StateEQ(mediaobject.StateReady), mediaobject.HasEntryWith(entry.DeletedAtIsNil())).
		Order(ent.Asc(mediaobject.FieldCreatedAt), ent.Asc(mediaobject.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*Media, 0, len(rows))
	for _, row := range rows {
		out = append(out, toMedia(row))
	}
	return out, nil
}

// Readable is what a read of one attachment may be signed for.
type Readable struct{ FileRef, Filename, ContentType string }

// AuthorizeRead re-checks ownership, the ready state and the entry on every call: a deleted attachment or a
// trashed entry stops issuing addresses even while the object still exists.
func AuthorizeRead(ctx context.Context, st *Store, userID, mediaRef string) (*Readable, error) {
	if !st.ready() || userID == "" || !refs.Valid(mediaRef, "med_") {
		return nil, ErrInvalid
	}
	m, err := st.DB.MediaObject.Query().Where(mediaobject.UserID(userID), mediaobject.PublicRefEQ(mediaRef), mediaobject.StateEQ(mediaobject.StateReady), mediaobject.HasEntryWith(entry.DeletedAtIsNil())).Only(ctx)
	if err != nil {
		return nil, ErrNotFound
	}
	return &Readable{FileRef: m.FileRef, Filename: m.Filename, ContentType: m.ContentType}, nil
}

// IsReady reports whether the attachment is ready. It identifies no account.
func IsReady(ctx context.Context, st *Store, mediaRef string) (bool, error) {
	if !st.ready() || !refs.Valid(mediaRef, "med_") {
		return false, ErrInvalid
	}
	return st.DB.MediaObject.Query().Where(mediaobject.PublicRefEQ(mediaRef), mediaobject.StateEQ(mediaobject.StateReady)).Exist(ctx)
}

func HasClaim(ctx context.Context, st *Store, mediaRef, fileRef string) (bool, error) {
	if !st.ready() || !refs.Valid(mediaRef, "med_") || !validFileRef(fileRef) {
		return false, ErrInvalid
	}
	return st.DB.MediaObject.Query().Where(mediaobject.PublicRefEQ(mediaRef), mediaobject.FileRefEQ(fileRef),
		mediaobject.StateNEQ(mediaobject.StateDeleting)).Exist(ctx)
}

// Deleted is the outcome of closing an attachment: the immutable receipt and the file whose claim the
// BFF has to release.
type Deleted struct {
	Receipt *ent.Receipt
	FileRef string
}

type deleteSnapshot struct {
	MediaRef string `json:"media_ref"`
	EntryRef string `json:"entry_ref"`
	FileRef  string `json:"file_ref"`
}

// Delete closes the attachment in one transaction: state deleting, revision + 1 and the receipt. A replay
// with the same mutation_id returns the first receipt and the same file, so a BFF that crashed before
// releasing the claim can do it on retry.
func Delete(ctx context.Context, st *Store, userID, mediaRef, mutationID string, expectedRevision int) (*Deleted, error) {
	if !st.ready() || userID == "" || !refs.Valid(mediaRef, "med_") || mutationID == "" || expectedRevision <= 0 {
		return nil, ErrInvalid
	}
	tx, err := st.DB.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	h := sha256.Sum256([]byte(fmt.Sprintf("media_delete:%s:%d", mediaRef, expectedRevision)))
	hash := hex.EncodeToString(h[:])
	if old, qerr := tx.Receipt.Query().Where(receipt.UserIDEQ(userID), receipt.MutationIDEQ(mutationID)).Only(ctx); qerr == nil {
		if old.Operation != "media_delete" || old.RequestHash != hash || old.MediaRef == nil || *old.MediaRef != mediaRef {
			return nil, ErrConflict
		}
		var snap deleteSnapshot
		_ = json.Unmarshal(old.ResultSnapshot, &snap)
		return &Deleted{Receipt: old, FileRef: snap.FileRef}, nil
	}
	m, err := tx.MediaObject.Query().Where(mediaobject.UserID(userID), mediaobject.PublicRefEQ(mediaRef)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, ErrNotFound
	}
	if m.Revision != expectedRevision {
		return nil, ErrInvalid
	}
	m, err = m.Update().SetState(mediaobject.StateDeleting).SetRevision(m.Revision + 1).Save(ctx)
	if err != nil {
		return nil, err
	}
	snapshot, err := json.Marshal(deleteSnapshot{MediaRef: m.PublicRef, EntryRef: m.EntryPublicRef, FileRef: m.FileRef})
	if err != nil {
		return nil, err
	}
	r, err := tx.Receipt.Create().SetUserID(userID).SetMutationID(mutationID).SetTargetKind("media").SetOperation("media_delete").SetRequestHash(hash).SetEntryRef(m.EntryPublicRef).SetMediaRef(m.PublicRef).SetResultRevision(m.Revision).SetResultState("deleting").SetResultSnapshot(snapshot).Save(ctx)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &Deleted{Receipt: r, FileRef: m.FileRef}, nil
}

// ReapPending removes reservations that were never confirmed and whose upload window closed long ago.
// They hold no file claim, so nothing has to be released; filesrv reclaims its own reservation.
func ReapPending(ctx context.Context, st *Store) (int, error) {
	if !st.ready() {
		return 0, ErrInvalid
	}
	return st.DB.MediaObject.Delete().Where(mediaobject.StateEQ(mediaobject.StatePending),
		mediaobject.UploadExpiresAtLT(st.now().Add(-PendingRetention))).Exec(ctx)
}
