package files

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/filesrv/ent"
	"github.com/kongken/mono/internal/filesrv/ent/file"
	"github.com/kongken/mono/internal/filesrv/ent/fileclaim"
	"github.com/kongken/mono/internal/filesrv/ent/filecleanupobject"
	"github.com/kongken/mono/internal/filesrv/imaging"
	"github.com/kongken/mono/internal/platform/blobstore"
)

// Errors map one-to-one to gRPC codes in the application layer.
var (
	ErrInvalid        = errors.New("invalid file request")
	ErrNotFound       = errors.New("file not found")
	ErrConflict       = errors.New("idempotency key already used for another file")
	ErrExpired        = errors.New("upload expired; start a new upload")
	ErrDeleted        = errors.New("file was deleted")
	ErrNotUploaded    = errors.New("upload missing; upload the file before completing")
	ErrRateLimited    = errors.New("upload limit reached")
	ErrBusy           = errors.New("file processing busy; retry")
	ErrUnavailable    = errors.New("object storage unavailable")
	ErrSigningMissing = errors.New("download signing unavailable")
)

// Variant selects which stored object a download refers to.
type Variant int

const (
	VariantOriginal Variant = iota
	VariantThumbnail
)

// Object key prefixes. The staging prefix is the one the bucket lifecycle rule
// expires (storage-init); keys are random and carry no personal data.
const (
	StagingPrefix   = "staging/"
	FilesPrefix     = "files/"
	ThumbnailPrefix = "thumbnails/"
)

// StagingCleanupDelay is how long after an account or upload is discarded a
// still-valid staging key is deleted again, covering replays of the signed PUT.
const StagingCleanupDelay = 24 * time.Hour

// DeletedRetention is how long a deleted file's row is kept, so a retried
// reservation with the same idempotency key is refused rather than recreated.
const DeletedRetention = 30 * 24 * time.Hour

// PendingGrace is how long after its upload window a never-confirmed reservation
// is kept before it is reclaimed.
const PendingGrace = time.Hour

var (
	filePattern     = regexp.MustCompile(`^fil_[0-9a-f]{26}$`)
	consumerPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)
)

// Config tunes the service.
type Config struct {
	Policies Policies
	// MaxConcurrent bounds simultaneous image decodes; CompleteTimeout bounds one
	// confirmation. Zero values use 2 and 60 seconds.
	MaxConcurrent   int
	CompleteTimeout time.Duration
}

// Store is the object-store surface filesrv needs.
type Store interface {
	blobstore.Store
	Check(context.Context) error
}

// Service implements the file platform on PostgreSQL (Ent) and an object store.
type Service struct {
	DB    *ent.Client
	Blobs Store
	cfg   Config
	sem   chan struct{}
	now   func() time.Time
}

// New builds a service. The clock is injectable for tests through SetClock.
func New(db *ent.Client, blobs Store, cfg Config) *Service {
	if cfg.Policies == nil {
		cfg.Policies = DefaultPolicies()
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 2
	}
	if cfg.CompleteTimeout <= 0 {
		cfg.CompleteTimeout = 60 * time.Second
	}
	return &Service{DB: db, Blobs: blobs, cfg: cfg, sem: make(chan struct{}, cfg.MaxConcurrent), now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; tests only.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Info is the public description of a file. It never carries object keys.
type Info struct {
	Ref, Namespace, Filename, ContentType, SHA256, State string
	SizeBytes                                            int64
	Width, Height                                        int
	HasThumbnail                                         bool
	CreatedAt                                            time.Time
}

func info(f *ent.File) *Info {
	return &Info{Ref: f.FileRef, Namespace: f.Namespace, Filename: f.Filename, ContentType: f.ContentType, SHA256: f.Sha256,
		State: f.State.String(), SizeBytes: f.SizeBytes, Width: f.Width, Height: f.Height, HasThumbnail: f.HasThumbnail, CreatedAt: f.CreatedAt}
}

// Upload is the answer to PrepareUpload.
type Upload struct {
	File      *Info
	URL       string
	Headers   map[string]string
	ExpiresAt time.Time
}

// UploadRequest are the PrepareUpload parameters.
type UploadRequest struct {
	Owner, Namespace, Filename, ContentType, IdempotencyKey string
	SizeBytes                                               int64
}

func newRef() string {
	var b [13]byte
	_, _ = rand.Read(b[:])
	return "fil_" + hex.EncodeToString(b[:])
}

// ValidRef reports whether ref has the file reference format.
func ValidRef(ref string) bool { return filePattern.MatchString(ref) }

func (s *Service) policy(ns string) (Policy, bool) {
	p, ok := s.cfg.Policies[ns]
	return p, ok
}

func validFilename(name string) bool {
	return name != "" && len(name) <= 180 && utf8.ValidString(name) && !strings.ContainsAny(name, "/\\\r\n\x00")
}

func validKey(k string) bool {
	if len(k) < 8 || len(k) > 128 {
		return false
	}
	for _, r := range k {
		if r < 0x21 || r > 0x7e {
			return false
		}
	}
	return true
}

func requestHash(r UploadRequest) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{r.Namespace, r.Filename, r.ContentType, fmt.Sprint(r.SizeBytes)}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// PrepareUpload reserves a file and returns the presigned PUT. A repeat with the
// same key and parameters returns the same file_ref; a different payload under the
// same key is ErrConflict.
func (s *Service) PrepareUpload(ctx context.Context, r UploadRequest) (*Upload, error) {
	p, ok := s.policy(r.Namespace)
	if !ok || r.Owner == "" || !validKey(r.IdempotencyKey) || !validFilename(r.Filename) {
		return nil, ErrInvalid
	}
	if !p.AllowedMIME[r.ContentType] || r.SizeBytes <= 0 || r.SizeBytes > p.MaxBytes {
		return nil, ErrInvalid
	}
	signer, ok := s.Blobs.(blobstore.UploadSigner)
	if !ok {
		return nil, ErrUnavailable
	}
	hash := requestHash(r)
	for attempt := 0; attempt < 2; attempt++ {
		up, retry, err := s.prepareOnce(ctx, p, signer, r, hash)
		if retry {
			continue
		}
		return up, err
	}
	return nil, ErrUnavailable
}

func (s *Service) prepareOnce(ctx context.Context, p Policy, signer blobstore.UploadSigner, r UploadRequest, hash string) (*Upload, bool, error) {
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now()
	existing, err := tx.File.Query().Where(file.OwnerID(r.Owner), file.Namespace(r.Namespace), file.IdempotencyKey(r.IdempotencyKey)).ForUpdate().Only(ctx)
	switch {
	case err == nil:
		if existing.RequestHash != hash {
			return nil, false, ErrConflict
		}
		switch existing.State {
		case file.StateDeleting:
			return nil, false, ErrDeleted
		case file.StateReady:
			return &Upload{File: info(existing)}, false, nil
		}
		remaining := existing.UploadExpiresAt.Sub(now)
		if remaining <= 0 {
			return nil, false, ErrExpired
		}
		url, headers, signErr := signer.SignUpload(ctx, existing.UploadKey, existing.SizeBytes, existing.ContentType, remaining)
		if signErr != nil {
			return nil, false, fmt.Errorf("%w: %v", ErrUnavailable, signErr)
		}
		return &Upload{File: info(existing), URL: url, Headers: headers, ExpiresAt: existing.UploadExpiresAt}, false, nil
	case !ent.IsNotFound(err):
		return nil, false, err
	}
	if p.IssueLimitPerHour > 0 {
		n, cerr := tx.File.Query().Where(file.OwnerID(r.Owner), file.Namespace(r.Namespace), file.CreatedAtGT(now.Add(-time.Hour))).Count(ctx)
		if cerr != nil {
			return nil, false, cerr
		}
		if n >= p.IssueLimitPerHour {
			return nil, false, ErrRateLimited
		}
	}
	expires := now.Add(p.UploadTTL)
	f, err := tx.File.Create().SetFileRef(newRef()).SetOwnerID(r.Owner).SetNamespace(r.Namespace).SetIdempotencyKey(r.IdempotencyKey).SetRequestHash(hash).
		SetUploadKey(StagingPrefix + uuid.NewString()).SetObjectKey(FilesPrefix + uuid.NewString()).SetThumbnailKey(ThumbnailPrefix + uuid.NewString()).
		SetFilename(r.Filename).SetContentType(r.ContentType).SetSizeBytes(r.SizeBytes).SetUploadExpiresAt(expires).Save(ctx)
	if err != nil {
		if ent.IsConstraintError(err) {
			return nil, true, nil // a concurrent identical request won; read its row
		}
		return nil, false, err
	}
	url, headers, err := signer.SignUpload(ctx, f.UploadKey, f.SizeBytes, f.ContentType, p.UploadTTL)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return &Upload{File: info(f), URL: url, Headers: headers, ExpiresAt: expires}, false, nil
}

// queue adds opaque object keys to the cleanup queue. Existing rows are left as
// they are, so queueing is idempotent and never moves a deadline later.
func queue(ctx context.Context, tx *ent.Tx, after time.Time, keys ...string) error {
	for _, key := range keys {
		if key == "" {
			continue
		}
		err := tx.FileCleanupObject.Create().SetObjectKey(key).SetDeleteAfter(after).
			OnConflictColumns(filecleanupobject.FieldObjectKey).DoNothing().Exec(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return nil
}

func (s *Service) queueFile(ctx context.Context, tx *ent.Tx, f *ent.File) error {
	now := s.now()
	stagingAfter := now
	if f.State == file.StatePending && f.UploadExpiresAt.After(now) {
		stagingAfter = now.Add(StagingCleanupDelay)
	}
	if err := queue(ctx, tx, now, f.ObjectKey, f.ThumbnailKey); err != nil {
		return err
	}
	return queue(ctx, tx, stagingAfter, f.UploadKey)
}

// AbortUpload discards a pending reservation of the owner. Anything else is left
// alone, so a late abort can never remove a file a business record already uses.
func (s *Service) AbortUpload(ctx context.Context, owner, ref string) error {
	if !ValidRef(ref) || owner == "" {
		return nil
	}
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	f, err := tx.File.Query().Where(file.FileRef(ref), file.OwnerID(owner)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if f.State != file.StatePending {
		return nil
	}
	if n, cerr := tx.FileClaim.Query().Where(fileclaim.FileID(f.ID)).Count(ctx); cerr != nil || n > 0 {
		return cerr
	}
	if err = s.queueFile(ctx, tx, f); err != nil {
		return err
	}
	if err = tx.File.DeleteOne(f).Exec(ctx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.deleteStagingNow(ctx, f)
	return nil
}

// deleteStagingNow removes a staging object right away, best effort; the queue
// row inserted by queueFile repeats the deletion later.
func (s *Service) deleteStagingNow(ctx context.Context, f *ent.File) {
	if f.State == file.StatePending {
		_ = s.Blobs.Delete(ctx, f.UploadKey)
	}
}

func (s *Service) acquire(ctx context.Context) error {
	select {
	case s.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ErrBusy
	}
}

func (s *Service) release() { <-s.sem }

func validConsumer(consumer, ref string) bool {
	return consumerPattern.MatchString(consumer) && ref != "" && len(ref) <= 128 && utf8.ValidString(ref) && !strings.ContainsAny(ref, "\x00\r\n")
}

// CompleteUpload validates the uploaded bytes, writes the canonical objects and
// records the consumer's claim and the ready state in one transaction, so a
// business record that becomes ready can never point at an unclaimed file. It is
// safe to repeat: a ready file only gains the (idempotent) claim.
func (s *Service) CompleteUpload(ctx context.Context, owner, ref, consumer, consumerRef string) (*Info, error) {
	if !ValidRef(ref) || owner == "" || !validConsumer(consumer, consumerRef) {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.CompleteTimeout)
	defer cancel()
	f, err := s.DB.File.Query().Where(file.FileRef(ref), file.OwnerID(owner)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	switch f.State {
	case file.StateDeleting:
		return nil, ErrNotFound
	case file.StateReady:
		return s.claimReady(ctx, owner, ref, consumer, consumerRef)
	}
	now := s.now()
	if !f.UploadExpiresAt.After(now) {
		return nil, ErrExpired
	}
	p, ok := s.policy(f.Namespace)
	if !ok {
		return nil, ErrInvalid
	}
	res, err := s.process(ctx, f, p)
	if err != nil {
		return nil, err
	}
	filename := f.Filename
	if res.Reencoded {
		filename = strings.TrimSuffix(filename, filepath.Ext(filename)) + ".jpg"
	}
	sum := sha256.Sum256(res.Full)
	// Canonical objects are written before the transaction: their keys are random
	// and unreachable by the upload URL, and every failure path below queues them.
	if err = s.Blobs.Put(ctx, f.ObjectKey, bytes.NewReader(res.Full), int64(len(res.Full)), res.ContentType); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if len(res.Thumb) > 0 {
		if err = s.Blobs.Put(ctx, f.ThumbnailKey, bytes.NewReader(res.Thumb), int64(len(res.Thumb)), "image/jpeg"); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
	}
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	locked, err := tx.File.Query().Where(file.ID(f.ID)).ForUpdate().Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return nil, err
	}
	if locked == nil || locked.State == file.StateDeleting {
		// Deleted while we processed: the delete queued these keys before they
		// existed, so queue them again after the fact.
		_ = tx.Rollback()
		s.requeueOrphans(ctx, f)
		return nil, ErrNotFound
	}
	if locked.State == file.StatePending {
		locked, err = locked.Update().SetState(file.StateReady).SetFilename(filename).SetContentType(res.ContentType).
			SetSizeBytes(int64(len(res.Full))).SetSha256(hex.EncodeToString(sum[:])).SetWidth(res.Width).SetHeight(res.Height).
			SetHasThumbnail(len(res.Thumb) > 0).Save(ctx)
		if err != nil {
			return nil, err
		}
		// The signed PUT may still be valid for a while: delete the staging key
		// after it expires so a replay cannot leave bytes behind.
		after := locked.UploadExpiresAt.Add(time.Minute)
		if after.Before(now) {
			after = now
		}
		if err = queue(ctx, tx, after, locked.UploadKey); err != nil {
			return nil, err
		}
	}
	if err = addClaim(ctx, tx, locked.ID, consumer, consumerRef); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return info(locked), nil
}

func (s *Service) requeueOrphans(ctx context.Context, f *ent.File) {
	tx, err := s.DB.Tx(context.WithoutCancel(ctx))
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()
	if queue(ctx, tx, s.now(), f.ObjectKey, f.ThumbnailKey) == nil {
		_ = tx.Commit()
	}
}

func addClaim(ctx context.Context, tx *ent.Tx, fileID, consumer, consumerRef string) error {
	err := tx.FileClaim.Create().SetFileID(fileID).SetConsumer(consumer).SetConsumerRef(consumerRef).
		OnConflictColumns(fileclaim.FieldFileID, fileclaim.FieldConsumer, fileclaim.FieldConsumerRef).DoNothing().Exec(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func (s *Service) claimReady(ctx context.Context, owner, ref, consumer, consumerRef string) (*Info, error) {
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	f, err := tx.File.Query().Where(file.FileRef(ref), file.OwnerID(owner)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if f.State != file.StateReady {
		return nil, ErrNotFound
	}
	if err = addClaim(ctx, tx, f.ID, consumer, consumerRef); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return info(f), nil
}

// process reads the staging object and turns it into canonical bytes, holding one
// of the bounded decode slots while it works.
func (s *Service) process(ctx context.Context, f *ent.File, p Policy) (*imaging.Result, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	defer s.release()
	r, err := s.Blobs.Get(ctx, f.UploadKey)
	if err != nil {
		if errors.Is(err, blobstore.ErrNotFound) {
			return nil, ErrNotUploaded
		}
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	data, err := io.ReadAll(io.LimitReader(r, f.SizeBytes+1))
	_ = r.Close()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if int64(len(data)) != f.SizeBytes {
		return nil, fmt.Errorf("%w: uploaded size differs from the reservation", ErrInvalid)
	}
	res, err := imaging.Process(data, f.ContentType, p.limits())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return res, nil
}

// Get returns the file if the caller owns it and it is not being deleted.
func (s *Service) Get(ctx context.Context, owner, ref string) (*Info, error) {
	if !ValidRef(ref) || owner == "" {
		return nil, ErrNotFound
	}
	f, err := s.DB.File.Query().Where(file.FileRef(ref), file.OwnerID(owner), file.StateNEQ(file.StateDeleting)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return info(f), nil
}

// Download is a short-lived signed address.
type Download struct {
	URL, ContentType, Filename string
	ExpiresAt                  time.Time
}

// IssueDownload signs a GET for a ready file. owner "" skips the ownership check;
// only the BFF may call it that way, after the owning business service authorized
// the read.
func (s *Service) IssueDownload(ctx context.Context, owner, ref string, v Variant) (*Download, error) {
	if !ValidRef(ref) {
		return nil, ErrNotFound
	}
	q := s.DB.File.Query().Where(file.FileRef(ref), file.StateEQ(file.StateReady))
	if owner != "" {
		q = q.Where(file.OwnerID(owner))
	}
	f, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	key, ctype := f.ObjectKey, f.ContentType
	if v == VariantThumbnail {
		if !f.HasThumbnail {
			return nil, fmt.Errorf("%w: file has no thumbnail", ErrInvalid)
		}
		key, ctype = f.ThumbnailKey, "image/jpeg"
	}
	signer, ok := s.Blobs.(blobstore.DownloadSigner)
	if !ok {
		return nil, ErrSigningMissing
	}
	ttl := 5 * time.Minute
	if p, ok := s.policy(f.Namespace); ok && p.DownloadTTL > 0 {
		ttl = p.DownloadTTL
	}
	url, err := signer.SignDownload(ctx, key, ttl)
	if err != nil {
		if errors.Is(err, blobstore.ErrSigningUnavailable) {
			return nil, ErrSigningMissing
		}
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return &Download{URL: url, ContentType: ctype, Filename: f.Filename, ExpiresAt: s.now().Add(ttl)}, nil
}

// Claim identifies one business use of a file.
type Claim struct{ FileRef, Consumer, ConsumerRef string }

// ReleaseClaim drops a claim. When it was the last one, the file is marked
// deleting and every object key goes to the cleanup queue. Unknown files and
// claims succeed, so callers can retry compensation freely.
func (s *Service) ReleaseClaim(ctx context.Context, c Claim) (fileDeleted bool, err error) {
	if !ValidRef(c.FileRef) || !validConsumer(c.Consumer, c.ConsumerRef) {
		return false, ErrInvalid
	}
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	f, err := tx.File.Query().Where(file.FileRef(c.FileRef)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	n, err := tx.FileClaim.Delete().Where(fileclaim.FileID(f.ID), fileclaim.Consumer(c.Consumer), fileclaim.ConsumerRef(c.ConsumerRef)).Exec(ctx)
	if err != nil {
		return false, err
	}
	if n > 0 && f.State != file.StateDeleting {
		left, cerr := tx.FileClaim.Query().Where(fileclaim.FileID(f.ID)).Count(ctx)
		if cerr != nil {
			return false, cerr
		}
		if left == 0 {
			if err = s.queueFile(ctx, tx, f); err != nil {
				return false, err
			}
			if err = f.Update().SetState(file.StateDeleting).Exec(ctx); err != nil {
				return false, err
			}
			fileDeleted = true
		}
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return fileDeleted, nil
}

// BatchReleaseClaims releases every claim; it stops at the first failure and the
// caller retries the whole (idempotent) batch.
func (s *Service) BatchReleaseClaims(ctx context.Context, claims []Claim) (deleted int, err error) {
	for _, c := range claims {
		gone, rerr := s.ReleaseClaim(ctx, c)
		if rerr != nil {
			return deleted, rerr
		}
		if gone {
			deleted++
		}
	}
	return deleted, nil
}

// DeleteAccountData removes every file of the account and queues all of its
// objects. A still-valid staging key is deleted now and again after
// StagingCleanupDelay, so a replayed signed PUT cannot leave the account's bytes
// behind. The queue rows carry no user data. It is idempotent.
func (s *Service) DeleteAccountData(ctx context.Context, owner string) (int, error) {
	if owner == "" {
		return 0, ErrInvalid
	}
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.File.Query().Where(file.OwnerID(owner)).ForUpdate().All(ctx)
	if err != nil {
		return 0, err
	}
	for _, f := range rows {
		if err = s.queueFile(ctx, tx, f); err != nil {
			return 0, err
		}
	}
	if _, err = tx.File.Delete().Where(file.OwnerID(owner)).Exec(ctx); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	for _, f := range rows {
		s.deleteStagingNow(ctx, f)
	}
	return len(rows), nil
}

// DrainBatch bounds how many queued objects one Drain call handles.
const DrainBatch = 200

// Drain deletes queued objects that are due. A deleted (or already missing)
// object removes its row; a failure records the attempt, backs the row off and
// moves on, so the next pass retries exactly what is still there.
func (s *Service) Drain(ctx context.Context) error {
	now := s.now()
	rows, err := s.DB.FileCleanupObject.Query().Where(filecleanupobject.DeleteAfterLTE(now)).Order(ent.Asc(filecleanupobject.FieldDeleteAfter)).Limit(DrainBatch).All(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, row := range rows {
		if err := s.Blobs.Delete(ctx, row.ObjectKey); err != nil {
			backoff := min(time.Hour, time.Minute<<min(row.Attempts, 6))
			if _, uerr := row.Update().AddAttempts(1).SetDeleteAfter(now.Add(backoff)).Save(ctx); uerr != nil {
				failed = append(failed, uerr)
			}
			// The key is opaque but there is still no reason to log it.
			failed = append(failed, errors.New("delete object failed"))
			continue
		}
		if err := s.DB.FileCleanupObject.DeleteOne(row).Exec(ctx); err != nil && !ent.IsNotFound(err) {
			failed = append(failed, err)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("drain cleanup queue: %w", errors.Join(failed...))
	}
	return nil
}

// Reap reclaims reservations that were never confirmed (upload window plus
// PendingGrace passed) and removes deleted files' rows after DeletedRetention.
func (s *Service) Reap(ctx context.Context) error {
	now := s.now()
	expired, err := s.DB.File.Query().Where(file.StateEQ(file.StatePending), file.UploadExpiresAtLT(now.Add(-PendingGrace))).Limit(DrainBatch).All(ctx)
	if err != nil {
		return err
	}
	for _, f := range expired {
		if err = s.reapPending(ctx, f.ID); err != nil {
			return err
		}
	}
	_, err = s.DB.File.Delete().Where(file.StateEQ(file.StateDeleting), file.UpdatedAtLT(now.Add(-DeletedRetention))).Exec(ctx)
	return err
}

func (s *Service) reapPending(ctx context.Context, id string) error {
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	f, err := tx.File.Query().Where(file.ID(id)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if f.State != file.StatePending || f.UploadExpiresAt.After(s.now().Add(-PendingGrace)) {
		return nil
	}
	if err = s.queueFile(ctx, tx, f); err != nil {
		return err
	}
	if err = tx.File.DeleteOne(f).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}
