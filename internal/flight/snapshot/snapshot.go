// Package snapshot owns the airport catalog flight is serving: the in-memory index, the
// last-known-good file on local disk and the outcome of the last refresh. A new catalog replaces
// all three only after it passed every check, and a failure at any step leaves the previous
// index and file exactly as they were. flight never fetches a catalog itself: bytes arrive from
// the BFF, which relays a version filesrv has already verified.
package snapshot

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kongken/mono/internal/flight/catalog"
)

// Origins of a State.
const (
	OriginRPC       = "snapshot_rpc"
	OriginLocalFile = "local_file"
)

// Refresh statuses.
const (
	RefreshNone   = "none"
	RefreshOK     = "ok"
	RefreshFailed = "failed"
)

// DefaultMaxBytes bounds one received catalog.
const DefaultMaxBytes = 32 << 20

// Errors the application layer maps to gRPC codes.
var (
	// ErrInvalid is a header or byte string that does not describe a catalog (size or hash mismatch).
	ErrInvalid = errors.New("snapshot does not match its header")
	// ErrPersist is a failure to write the local last-known-good file; the index was not replaced.
	ErrPersist = errors.New("snapshot could not be written to local storage")
	// ErrExpired is a local snapshot older than the configured maximum age.
	ErrExpired = errors.New("local snapshot is expired")
)

// State describes the snapshot in service.
type State struct {
	// VersionID and Sequence are the filesrv identity, empty/zero for a catalog placed by hand.
	VersionID    string
	Sequence     int64
	SHA256       string
	SizeBytes    int64
	AirportCount int
	LoadedAt     time.Time
	Origin       string
}

// Refresh is the outcome of the last attempt to replace the snapshot.
type Refresh struct {
	Status string
	At     time.Time
	Error  string
}

// Header identifies bytes about to be applied.
type Header struct {
	VersionID string
	Sequence  int64
	SizeBytes int64
	SHA256    string
}

// meta is the advisory sidecar next to the catalog file: it remembers which filesrv version the
// file was, across restarts. The catalog file alone is always enough to serve.
type meta struct {
	VersionID    string    `json:"version_id"`
	Sequence     int64     `json:"sequence"`
	SHA256       string    `json:"sha256"`
	SizeBytes    int64     `json:"size_bytes"`
	AirportCount int       `json:"airport_count"`
	LoadedAt     time.Time `json:"loaded_at"`
}

// Manager serializes snapshot replacement and publishes the result atomically.
type Manager struct {
	path     string
	maxBytes int64
	now      func() time.Time

	mu      sync.Mutex // one replacement at a time
	index   atomic.Pointer[catalog.Index]
	state   atomic.Pointer[State]
	refresh atomic.Pointer[Refresh]
}

// NewManager manages the catalog stored at path. maxBytes <= 0 means DefaultMaxBytes.
func NewManager(path string, maxBytes int64) *Manager {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	m := &Manager{path: path, maxBytes: maxBytes, now: func() time.Time { return time.Now().UTC() }}
	m.refresh.Store(&Refresh{Status: RefreshNone})
	return m
}

// SetClock replaces the clock; tests only.
func (m *Manager) SetClock(now func() time.Time) { m.now = now }

// MaxBytes is the bound on one received catalog.
func (m *Manager) MaxBytes() int64 { return m.maxBytes }

// Path is the local last-known-good file.
func (m *Manager) Path() string { return m.path }

// Index is the index in service, or nil when no catalog is loaded.
func (m *Manager) Index() *catalog.Index { return m.index.Load() }

// State is the snapshot in service, or nil.
func (m *Manager) State() *State { return m.state.Load() }

// LastRefresh is the outcome of the last replacement attempt.
func (m *Manager) LastRefresh() Refresh { return *m.refresh.Load() }

// Install serves a prebuilt index; tests and the static start use it.
func (m *Manager) Install(ix *catalog.Index, s State) {
	m.index.Store(ix)
	m.state.Store(&s)
}

func digest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// LoadLocal reads the last-known-good file at start. A missing, unreadable, malformed or (when
// maxAge > 0, measured from the file's modification time) expired file is an error and nothing is
// installed. The sidecar, when it matches the file, restores the filesrv version identity.
func (m *Manager) LoadLocal(maxAge time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	info, err := os.Stat(m.path)
	if err != nil {
		return fmt.Errorf("read airport catalog: %w", err)
	}
	if maxAge > 0 && m.now().Sub(info.ModTime()) > maxAge {
		return fmt.Errorf("%w: written %s ago, the limit is %s", ErrExpired, m.now().Sub(info.ModTime()).Round(time.Second), maxAge)
	}
	data, err := os.ReadFile(m.path)
	if err != nil {
		return fmt.Errorf("read airport catalog: %w", err)
	}
	c, err := catalog.Parse(data)
	if err != nil {
		return err
	}
	st := State{SHA256: digest(data), SizeBytes: int64(len(data)), AirportCount: len(c.Airports), LoadedAt: info.ModTime().UTC(), Origin: OriginLocalFile}
	if raw, rerr := os.ReadFile(m.metaPath()); rerr == nil {
		var side meta
		if json.Unmarshal(raw, &side) == nil && side.SHA256 == st.SHA256 {
			st.VersionID, st.Sequence = side.VersionID, side.Sequence
		}
	}
	m.Install(catalog.NewIndex(c), st)
	return nil
}

func (m *Manager) metaPath() string { return m.path + ".meta.json" }

// Fail records a refresh attempt that was refused before Apply (a transfer that overran its header or
// was cut off), so GetCatalogSnapshotStatus reports it. It returns err.
func (m *Manager) Fail(err error) error { return m.fail(err) }

func (m *Manager) fail(err error) error {
	m.refresh.Store(&Refresh{Status: RefreshFailed, At: m.now(), Error: err.Error()})
	return err
}

// Apply validates data against h and the catalog rules, writes it to the local file atomically and
// only then switches the index. changed is false when the bytes are the snapshot already in service
// (the version identity is still recorded). On any error the previous index, file and state remain.
func (m *Manager) Apply(h Header, data []byte) (active State, previous *State, changed bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if int64(len(data)) > m.maxBytes {
		return State{}, nil, false, m.fail(fmt.Errorf("%w: larger than the %d byte limit", ErrInvalid, m.maxBytes))
	}
	if h.SizeBytes != int64(len(data)) {
		return State{}, nil, false, m.fail(fmt.Errorf("%w: received %d bytes, the header says %d", ErrInvalid, len(data), h.SizeBytes))
	}
	sha := digest(data)
	if sha != h.SHA256 {
		return State{}, nil, false, m.fail(fmt.Errorf("%w: SHA-256 differs from the header", ErrInvalid))
	}
	c, err := catalog.Parse(data)
	if err != nil {
		return State{}, nil, false, m.fail(err)
	}
	previous = m.state.Load()
	next := State{VersionID: h.VersionID, Sequence: h.Sequence, SHA256: sha, SizeBytes: int64(len(data)), AirportCount: len(c.Airports), LoadedAt: m.now(), Origin: OriginRPC}
	if previous != nil && previous.SHA256 == sha && m.index.Load() != nil {
		// The same bytes are already in service: keep the file and the index, learn the identity.
		next.LoadedAt = previous.LoadedAt
		if previous.VersionID != next.VersionID || previous.Sequence != next.Sequence || previous.Origin != OriginRPC {
			m.writeMeta(next)
			m.state.Store(&next)
		}
		m.refresh.Store(&Refresh{Status: RefreshOK, At: m.now()})
		return next, previous, false, nil
	}
	if err := writeFileAtomic(m.path, data); err != nil {
		return State{}, nil, false, m.fail(fmt.Errorf("%w: %v", ErrPersist, err))
	}
	m.writeMeta(next)
	m.Install(catalog.NewIndex(c), next)
	m.refresh.Store(&Refresh{Status: RefreshOK, At: m.now()})
	slog.Info("flight airport catalog replaced", "version_id", next.VersionID, "sequence", next.Sequence, "sha256", sha, "airports", next.AirportCount)
	return next, previous, true, nil
}

// writeMeta stores the sidecar. It is advisory, so a failure is logged and never fails a refresh:
// the catalog file is already in place and is all the service needs.
func (m *Manager) writeMeta(s State) {
	raw, _ := json.Marshal(meta{VersionID: s.VersionID, Sequence: s.Sequence, SHA256: s.SHA256, SizeBytes: s.SizeBytes, AirportCount: s.AirportCount, LoadedAt: s.LoadedAt})
	if err := writeFileAtomic(m.metaPath(), append(raw, '\n')); err != nil {
		slog.Warn("flight snapshot metadata could not be written; the catalog itself is in place", "error", err)
	}
}

// writeFileAtomic replaces path with data: write to a temporary file in the same directory, fsync
// it, rename it over path and fsync the directory. A crash leaves either the old file or the new
// one, never a mix.
func writeFileAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = bytes.NewReader(data).WriteTo(tmp); err != nil {
		return err
	}
	if err = tmp.Chmod(0o644); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	// The rename is done and the new file is in place; making the directory entry durable is best
	// effort, and failing here must not report a replaced file as a failed write.
	if d, derr := os.Open(dir); derr == nil {
		if serr := d.Sync(); serr != nil {
			slog.Warn("flight snapshot directory could not be synced", "error", serr)
		}
		_ = d.Close()
	}
	return nil
}
