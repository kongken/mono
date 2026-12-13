// Package artifacts is the system artifact layer of filesrv: immutable, versioned platform
// artifacts (today the processed airport catalog of flight) published by a controlled release
// identity. It shares nothing with the user attachment model in package files: no owner, no
// file_claims, no per-user quota, no cleanup queue and no account deletion path.
package artifacts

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
	"regexp"
	"time"

	"github.com/kongken/mono/internal/filesrv/ent"
	"github.com/kongken/mono/internal/filesrv/ent/systemartifact"
	"github.com/kongken/mono/internal/filesrv/ent/systemartifactevent"
	"github.com/kongken/mono/internal/filesrv/ent/systemartifactpointer"
	"github.com/kongken/mono/internal/platform/blobstore"
)

// Errors map one-to-one to gRPC codes in the application layer.
var (
	ErrInvalid      = errors.New("invalid artifact request")
	ErrChecksum     = errors.New("artifact checksum or size does not match the declared header")
	ErrNotFound     = errors.New("artifact version not found")
	ErrPrecondition = errors.New("artifact precondition failed")
	ErrBusy         = errors.New("artifact version is being processed; retry")
	ErrUnavailable  = errors.New("object storage unavailable")
	ErrCorrupt      = errors.New("stored artifact does not match its recorded checksum")
)

// InvalidContentError says why the uploaded bytes are not an acceptable artifact of their type.
type InvalidContentError struct{ Reason string }

func (e *InvalidContentError) Error() string { return "invalid artifact content: " + e.Reason }

// Defaults of the retention policy and of the upload bound.
const (
	// DefaultRetention is how long a published version is kept (unless it is among the newest
	// DefaultKeepVersions verified versions, or active).
	DefaultRetention    = 30 * 24 * time.Hour
	DefaultKeepVersions = 3
	DefaultMaxBytes     = 32 << 20
	// PendingGrace is how long a reserved-but-never-verified version is kept before it is reclaimed.
	PendingGrace = time.Hour
	// ObjectPrefix separates system artifacts from user files, thumbnails and staging objects.
	ObjectPrefix = "system-artifacts/"
	// maintenanceBatch bounds how many rows one maintenance pass touches.
	maintenanceBatch = 100
)

var versionPattern = regexp.MustCompile(`^sav_[0-9a-f]{26}$`)

// ValidVersionID reports whether id has the version ID format.
func ValidVersionID(id string) bool { return versionPattern.MatchString(id) }

// Config tunes the service. Zero values take the defaults above.
type Config struct {
	// MaxBytes bounds one artifact.
	MaxBytes int64
	// Retention is how long a version is kept; KeepVersions is how many of the newest verified
	// versions are kept regardless of age. An active version is never purged.
	Retention    time.Duration
	KeepVersions int
}

func (c Config) withDefaults() Config {
	if c.MaxBytes <= 0 {
		c.MaxBytes = DefaultMaxBytes
	}
	if c.Retention <= 0 {
		c.Retention = DefaultRetention
	}
	if c.KeepVersions <= 0 {
		c.KeepVersions = DefaultKeepVersions
	}
	return c
}

// Service implements the system artifact store on PostgreSQL (Ent) and the object store.
type Service struct {
	DB    *ent.Client
	Blobs blobstore.Store
	cfg   Config
	now   func() time.Time
}

// New builds a service.
func New(db *ent.Client, blobs blobstore.Store, cfg Config) *Service {
	return &Service{DB: db, Blobs: blobs, cfg: cfg.withDefaults(), now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; tests only.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// MaxBytes is the bound on one artifact.
func (s *Service) MaxBytes() int64 { return s.cfg.MaxBytes }

// Version is the immutable description of one published version.
type Version struct {
	VersionID, ArtifactType, SHA256, Publisher string
	Sequence, SizeBytes                        int64
	Active                                     bool
	PublishedAt, RetainUntil                   time.Time
	FlightCatalog                              *FlightCatalogMeta
}

// Pointer is where an artifact type stands: which version is active and which one a rollback
// without a target would pick.
type Pointer struct{ ActiveVersionID, PreviousVersionID string }

func newVersionID() string {
	var b [13]byte
	_, _ = rand.Read(b[:])
	return "sav_" + hex.EncodeToString(b[:])
}

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func toVersion(a *ent.SystemArtifact, active string) *Version {
	v := &Version{VersionID: a.VersionID, ArtifactType: a.ArtifactType, SHA256: a.Sha256, Publisher: a.Publisher,
		Sequence: a.Sequence, SizeBytes: a.SizeBytes, Active: a.VersionID == active, PublishedAt: a.PublishedAt, RetainUntil: a.RetainUntil}
	if c := a.Edges.FlightCatalog; c != nil {
		v.FlightCatalog = &FlightCatalogMeta{SchemaVersion: c.CatalogSchemaVersion, SourceName: c.SourceName, SourceURL: c.SourceURL,
			SourceVersion: c.SourceVersion, SnapshotDate: c.SnapshotDate, RetrievedAt: c.RetrievedAt, License: c.License,
			LicenseNote: c.LicenseNote, InputSHA256: c.InputSha256, AirportCount: c.AirportCount}
	}
	return v
}

func supportedType(t string) bool { return t == TypeFlightAirportCatalog }

func objectKey(artifactType, versionID string) string {
	return ObjectPrefix + artifactType + "/" + versionID + ".json"
}

// ensurePointer creates the pointer row of a type on first use. It is idempotent and safe under
// concurrent publication.
func ensurePointer(ctx context.Context, tx *ent.Tx, artifactType string) error {
	err := tx.SystemArtifactPointer.Create().SetArtifactType(artifactType).
		OnConflictColumns(systemartifactpointer.FieldArtifactType).DoNothing().Exec(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func lockPointer(ctx context.Context, tx *ent.Tx, artifactType string) (*ent.SystemArtifactPointer, error) {
	return tx.SystemArtifactPointer.Query().Where(systemartifactpointer.ArtifactType(artifactType)).ForUpdate().Only(ctx)
}

func recordEvent(ctx context.Context, tx *ent.Tx, artifactType, action, versionID, from, sha, actor string) error {
	return tx.SystemArtifactEvent.Create().SetArtifactType(artifactType).SetAction(action).SetVersionID(versionID).
		SetFromVersionID(from).SetSha256(sha).SetActor(actor).Exec(ctx)
}

// Publish stores data as a new version of artifactType, or returns the version that already holds
// the same bytes (created=false). The declared size and SHA-256 must describe data exactly, and
// the bytes must pass the type's content checks before anything is written. The object is written,
// read back and compared before the version becomes visible; until then the version is pending and
// invisible to every read. A failure leaves the previous versions and the active pointer untouched.
func (s *Service) Publish(ctx context.Context, publisher, artifactType string, declaredSize int64, declaredSHA string, data []byte) (*Version, bool, error) {
	if publisher == "" || !supportedType(artifactType) || !hexSHA256.MatchString(declaredSHA) || declaredSize <= 0 {
		return nil, false, ErrInvalid
	}
	if declaredSize > s.cfg.MaxBytes || int64(len(data)) > s.cfg.MaxBytes {
		return nil, false, ErrInvalid
	}
	if int64(len(data)) != declaredSize || sum(data) != declaredSHA {
		return nil, false, ErrChecksum
	}
	meta, err := ValidateFlightCatalog(data)
	if err != nil {
		return nil, false, err
	}
	now := s.now()

	art, created, err := s.reserve(ctx, publisher, artifactType, declaredSize, declaredSHA, meta, now)
	if err != nil {
		return nil, false, err
	}
	if art.State == systemartifact.StateVerified {
		if art, err = s.DB.SystemArtifact.Query().Where(systemartifact.ID(art.ID)).WithFlightCatalog().Only(ctx); err != nil {
			return nil, false, err
		}
		return s.describe(ctx, art, artifactType), created, nil
	}
	// Write, read back and verify, then make the version visible. A retry of the same bytes lands
	// here again and finishes what an interrupted publication started.
	if err := s.Blobs.Put(ctx, art.ObjectKey, bytes.NewReader(data), int64(len(data)), "application/json"); err != nil {
		return nil, false, ErrUnavailable
	}
	stored, err := s.readObject(ctx, art.ObjectKey, art.SizeBytes)
	if err != nil {
		return nil, false, err
	}
	if sum(stored) != art.Sha256 {
		return nil, false, ErrCorrupt
	}
	if err := s.markVerified(ctx, art, publisher); err != nil {
		return nil, false, err
	}
	art, err = s.DB.SystemArtifact.Query().Where(systemartifact.ID(art.ID)).WithFlightCatalog().Only(ctx)
	if err != nil {
		return nil, false, err
	}
	return s.describe(ctx, art, artifactType), true, nil
}

// reserve finds the version that holds these bytes or inserts a pending one with the next sequence.
func (s *Service) reserve(ctx context.Context, publisher, artifactType string, size int64, sha string, meta *FlightCatalogMeta, now time.Time) (*ent.SystemArtifact, bool, error) {
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = ensurePointer(ctx, tx, artifactType); err != nil {
		return nil, false, err
	}
	ptr, err := lockPointer(ctx, tx, artifactType)
	if err != nil {
		return nil, false, err
	}
	existing, err := tx.SystemArtifact.Query().Where(systemartifact.ArtifactType(artifactType), systemartifact.Sha256(sha)).WithFlightCatalog().Only(ctx)
	switch {
	case err == nil:
		if existing.State == systemartifact.StatePurging {
			return nil, false, ErrBusy
		}
		// Publishing the same bytes again renews their retention; it never creates a second version.
		if until := now.Add(s.cfg.Retention); existing.RetainUntil.Before(until) {
			if existing, err = existing.Update().SetRetainUntil(until).Save(ctx); err != nil {
				return nil, false, err
			}
		}
		if err = tx.Commit(); err != nil {
			return nil, false, err
		}
		return existing, false, nil
	case !ent.IsNotFound(err):
		return nil, false, err
	}
	seq := ptr.LastSequence + 1
	if err = ptr.Update().SetLastSequence(seq).Exec(ctx); err != nil {
		return nil, false, err
	}
	versionID := newVersionID()
	art, err := tx.SystemArtifact.Create().SetVersionID(versionID).SetArtifactType(artifactType).SetSequence(seq).
		SetObjectKey(objectKey(artifactType, versionID)).SetSizeBytes(size).SetSha256(sha).SetPublisher(publisher).
		SetPublishedAt(now).SetRetainUntil(now.Add(s.cfg.Retention)).Save(ctx)
	if err != nil {
		return nil, false, err
	}
	create := tx.FlightCatalogSnapshot.Create().SetArtifactID(art.ID).SetCatalogSchemaVersion(meta.SchemaVersion).
		SetSourceName(meta.SourceName).SetLicense(meta.License).SetInputSha256(meta.InputSHA256).SetAirportCount(meta.AirportCount).
		SetNillableSourceURL(meta.SourceURL).SetNillableSourceVersion(meta.SourceVersion).SetNillableSnapshotDate(meta.SnapshotDate).
		SetNillableRetrievedAt(meta.RetrievedAt).SetNillableLicenseNote(meta.LicenseNote)
	if err = create.Exec(ctx); err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return art, true, nil
}

func (s *Service) markVerified(ctx context.Context, art *ent.SystemArtifact, publisher string) error {
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := tx.SystemArtifact.Query().Where(systemartifact.ID(art.ID)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if cur.State == systemartifact.StateVerified {
		return nil
	}
	if cur.State != systemartifact.StatePending {
		return ErrBusy
	}
	if err = cur.Update().SetState(systemartifact.StateVerified).Exec(ctx); err != nil {
		return err
	}
	if err = recordEvent(ctx, tx, cur.ArtifactType, "publish", cur.VersionID, "", cur.Sha256, publisher); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) describe(ctx context.Context, art *ent.SystemArtifact, artifactType string) *Version {
	active := ""
	if ptr, err := s.DB.SystemArtifactPointer.Query().Where(systemartifactpointer.ArtifactType(artifactType)).Only(ctx); err == nil {
		active = ptr.ActiveVersionID
	}
	return toVersion(art, active)
}

// readObject reads the stored object, refusing anything longer than the recorded size.
func (s *Service) readObject(ctx context.Context, key string, size int64) ([]byte, error) {
	rc, err := s.Blobs.Get(ctx, key)
	if err != nil {
		if errors.Is(err, blobstore.ErrNotFound) {
			return nil, ErrCorrupt
		}
		return nil, ErrUnavailable
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, size+1))
	if err != nil {
		return nil, ErrUnavailable
	}
	if int64(len(data)) != size {
		return nil, ErrCorrupt
	}
	return data, nil
}

// retained reports whether a verified version is inside its retention: not yet expired, or among
// the newest KeepVersions verified versions of its type, or active.
func (s *Service) retained(ctx context.Context, tx *ent.Tx, a *ent.SystemArtifact, active string) (bool, error) {
	if a.VersionID == active || a.RetainUntil.After(s.now()) {
		return true, nil
	}
	newer, err := tx.SystemArtifact.Query().Where(systemartifact.ArtifactType(a.ArtifactType),
		systemartifact.StateEQ(systemartifact.StateVerified), systemartifact.SequenceGT(a.Sequence)).Count(ctx)
	if err != nil {
		return false, err
	}
	return newer < s.cfg.KeepVersions, nil
}

// move points the artifact type at target under the pointer lock. rollback selects the recorded action.
func (s *Service) move(ctx context.Context, actor, artifactType, target string, expected *string, rollback bool) (*Version, string, bool, error) {
	if actor == "" || !supportedType(artifactType) {
		return nil, "", false, ErrInvalid
	}
	if expected != nil && *expected != "" && !ValidVersionID(*expected) {
		return nil, "", false, ErrInvalid
	}
	if target != "" && !ValidVersionID(target) {
		return nil, "", false, ErrInvalid
	}
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return nil, "", false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = ensurePointer(ctx, tx, artifactType); err != nil {
		return nil, "", false, err
	}
	ptr, err := lockPointer(ctx, tx, artifactType)
	if err != nil {
		return nil, "", false, err
	}
	if expected != nil && *expected != ptr.ActiveVersionID {
		return nil, "", false, fmt.Errorf("%w: the active version is not the expected one", ErrPrecondition)
	}
	if target == "" {
		if !rollback {
			return nil, "", false, ErrInvalid
		}
		if target = ptr.PreviousVersionID; target == "" {
			return nil, "", false, fmt.Errorf("%w: there is no previous version to roll back to", ErrPrecondition)
		}
	}
	art, err := tx.SystemArtifact.Query().Where(systemartifact.ArtifactType(artifactType), systemartifact.VersionID(target)).WithFlightCatalog().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, "", false, ErrNotFound
	}
	if err != nil {
		return nil, "", false, err
	}
	if art.State != systemartifact.StateVerified {
		return nil, "", false, fmt.Errorf("%w: the version is not verified", ErrPrecondition)
	}
	keep, err := s.retained(ctx, tx, art, ptr.ActiveVersionID)
	if err != nil {
		return nil, "", false, err
	}
	if !keep {
		return nil, "", false, fmt.Errorf("%w: the version is outside its retention", ErrPrecondition)
	}
	previous := ptr.ActiveVersionID
	if previous == target {
		// Already active: nothing moves and nothing is recorded.
		return toVersion(art, target), ptr.PreviousVersionID, false, nil
	}
	if err = ptr.Update().SetActiveVersionID(target).SetPreviousVersionID(previous).SetUpdatedBy(actor).Exec(ctx); err != nil {
		return nil, "", false, err
	}
	action := "activate"
	if rollback {
		action = "rollback"
	}
	if err = recordEvent(ctx, tx, artifactType, action, target, previous, art.Sha256, actor); err != nil {
		return nil, "", false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, "", false, err
	}
	return toVersion(art, target), previous, true, nil
}

// Activate makes target the active version of artifactType. expected, when set, must equal the
// currently active version ("" for none).
func (s *Service) Activate(ctx context.Context, actor, artifactType, target string, expected *string) (v *Version, previous string, changed bool, err error) {
	if target == "" {
		return nil, "", false, ErrInvalid
	}
	return s.move(ctx, actor, artifactType, target, expected, false)
}

// Rollback makes target (or, when empty, the previously active version) the active one.
func (s *Service) Rollback(ctx context.Context, actor, artifactType, target string, expected *string) (v *Version, previous string, changed bool, err error) {
	return s.move(ctx, actor, artifactType, target, expected, true)
}

// List returns the verified versions of artifactType, newest first, and where the pointer stands.
func (s *Service) List(ctx context.Context, artifactType string, limit int) ([]*Version, Pointer, error) {
	if !supportedType(artifactType) {
		return nil, Pointer{}, ErrInvalid
	}
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	var p Pointer
	if ptr, err := s.DB.SystemArtifactPointer.Query().Where(systemartifactpointer.ArtifactType(artifactType)).Only(ctx); err == nil {
		p = Pointer{ActiveVersionID: ptr.ActiveVersionID, PreviousVersionID: ptr.PreviousVersionID}
	} else if !ent.IsNotFound(err) {
		return nil, Pointer{}, err
	}
	rows, err := s.DB.SystemArtifact.Query().Where(systemartifact.ArtifactType(artifactType), systemartifact.StateEQ(systemartifact.StateVerified)).
		WithFlightCatalog().Order(ent.Desc(systemartifact.FieldSequence)).Limit(limit).All(ctx)
	if err != nil {
		return nil, Pointer{}, err
	}
	out := make([]*Version, 0, len(rows))
	for _, r := range rows {
		out = append(out, toVersion(r, p.ActiveVersionID))
	}
	return out, p, nil
}

// Read returns one retained version and its bytes (the active version when versionID is empty),
// after checking the bytes against the SHA-256 recorded at publication. A mismatch is ErrCorrupt:
// corrupted storage is never passed on.
func (s *Service) Read(ctx context.Context, artifactType, versionID string) (*Version, []byte, error) {
	if !supportedType(artifactType) || (versionID != "" && !ValidVersionID(versionID)) {
		return nil, nil, ErrInvalid
	}
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	active := ""
	if ptr, perr := tx.SystemArtifactPointer.Query().Where(systemartifactpointer.ArtifactType(artifactType)).Only(ctx); perr == nil {
		active = ptr.ActiveVersionID
	} else if !ent.IsNotFound(perr) {
		return nil, nil, perr
	}
	if versionID == "" {
		if versionID = active; versionID == "" {
			return nil, nil, ErrNotFound
		}
	}
	art, err := tx.SystemArtifact.Query().Where(systemartifact.ArtifactType(artifactType), systemartifact.VersionID(versionID)).WithFlightCatalog().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	if art.State != systemartifact.StateVerified {
		return nil, nil, ErrNotFound
	}
	keep, err := s.retained(ctx, tx, art, active)
	if err != nil {
		return nil, nil, err
	}
	if !keep {
		return nil, nil, fmt.Errorf("%w: the version is outside its retention", ErrPrecondition)
	}
	_ = tx.Rollback() // reads are done; do not hold the transaction across S3
	data, err := s.readObject(ctx, art.ObjectKey, art.SizeBytes)
	if err != nil {
		return nil, nil, err
	}
	if sum(data) != art.Sha256 {
		return nil, nil, ErrCorrupt
	}
	return toVersion(art, active), data, nil
}

// Maintain reclaims abandoned pending versions and purges expired ones. It deletes only versions
// that are not active, are past their retention and are not among the newest KeepVersions verified
// ones; the object goes first, so a storage outage leaves every row (and the version) in place and
// the next pass retries. The previous-version pointer never refers to a purged version.
func (s *Service) Maintain(ctx context.Context) error {
	var errs []error
	if err := s.reapPending(ctx); err != nil {
		errs = append(errs, err)
	}
	if err := s.purgeExpired(ctx); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *Service) reapPending(ctx context.Context) error {
	stale, err := s.DB.SystemArtifact.Query().Where(systemartifact.StateEQ(systemartifact.StatePending),
		systemartifact.PublishedAtLT(s.now().Add(-PendingGrace))).Limit(maintenanceBatch).All(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, a := range stale {
		if err := s.Blobs.Delete(ctx, a.ObjectKey); err != nil {
			errs = append(errs, errors.New("delete pending artifact object failed"))
			continue
		}
		// Only a row that is still pending may go: a retry may have verified it meanwhile.
		if _, err := s.DB.SystemArtifact.Delete().Where(systemartifact.ID(a.ID), systemartifact.StateEQ(systemartifact.StatePending)).Exec(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Service) purgeExpired(ctx context.Context) error {
	now := s.now()
	// Versions whose deletion already started are finished first.
	var errs []error
	rows, err := s.DB.SystemArtifact.Query().Where(systemartifact.StateEQ(systemartifact.StatePurging)).Limit(maintenanceBatch).All(ctx)
	if err != nil {
		return err
	}
	for _, a := range rows {
		errs = append(errs, s.finishPurge(ctx, a))
	}
	types, err := s.DB.SystemArtifact.Query().Where(systemartifact.StateEQ(systemartifact.StateVerified), systemartifact.RetainUntilLT(now)).
		Select(systemartifact.FieldArtifactType).Strings(ctx)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	seen := map[string]bool{}
	for _, typ := range types {
		if seen[typ] {
			continue
		}
		seen[typ] = true
		errs = append(errs, s.purgeType(ctx, typ))
	}
	return errors.Join(errs...)
}

func (s *Service) purgeType(ctx context.Context, artifactType string) error {
	verified, err := s.DB.SystemArtifact.Query().Where(systemartifact.ArtifactType(artifactType), systemartifact.StateEQ(systemartifact.StateVerified)).
		Order(ent.Desc(systemartifact.FieldSequence)).All(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for i, a := range verified {
		if i < s.cfg.KeepVersions || a.RetainUntil.After(s.now()) {
			continue
		}
		marked, err := s.markPurging(ctx, a.ID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if marked == nil {
			continue
		}
		errs = append(errs, s.finishPurge(ctx, marked))
	}
	return errors.Join(errs...)
}

// markPurging flips an expired, inactive version to purging under the pointer lock, so a concurrent
// Activate either wins (the version is active and stays) or sees a version that is no longer verified.
func (s *Service) markPurging(ctx context.Context, id string) (*ent.SystemArtifact, error) {
	tx, err := s.DB.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	a, err := tx.SystemArtifact.Get(ctx, id)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ptr, err := lockPointer(ctx, tx, a.ArtifactType)
	if err != nil {
		return nil, err
	}
	if a.State != systemartifact.StateVerified || a.VersionID == ptr.ActiveVersionID || a.RetainUntil.After(s.now()) {
		return nil, nil
	}
	if ptr.PreviousVersionID == a.VersionID {
		if err = ptr.Update().SetPreviousVersionID("").Exec(ctx); err != nil {
			return nil, err
		}
	}
	a, err = a.Update().SetState(systemartifact.StatePurging).Save(ctx)
	if err != nil {
		return nil, err
	}
	if err = recordEvent(ctx, tx, a.ArtifactType, "purge", a.VersionID, "", a.Sha256, "maintenance"); err != nil {
		return nil, err
	}
	return a, tx.Commit()
}

func (s *Service) finishPurge(ctx context.Context, a *ent.SystemArtifact) error {
	if err := s.Blobs.Delete(ctx, a.ObjectKey); err != nil {
		return errors.New("delete artifact object failed")
	}
	_, err := s.DB.SystemArtifact.Delete().Where(systemartifact.ID(a.ID), systemartifact.StateEQ(systemartifact.StatePurging)).Exec(ctx)
	return err
}

// Events returns the audit history of an artifact type, oldest first; tests and operator tooling.
func (s *Service) Events(ctx context.Context, artifactType string) ([]*ent.SystemArtifactEvent, error) {
	return s.DB.SystemArtifactEvent.Query().Where(systemartifactevent.ArtifactType(artifactType)).Order(ent.Asc(systemartifactevent.FieldCreatedAt)).All(ctx)
}
