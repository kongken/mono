// Package app wires the flight service: it loads and validates the local airport
// catalog, builds the in-memory index and serves the internal gRPC API. There is
// no database, object storage or outbound network access.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/flight/airlines"
	"github.com/kongken/mono/internal/flight/airportdb"
	"github.com/kongken/mono/internal/flight/airportdir"
	"github.com/kongken/mono/internal/flight/application"
	"github.com/kongken/mono/internal/flight/catalog"
	"github.com/kongken/mono/internal/flight/config"
	"github.com/kongken/mono/internal/flight/snapshot"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc"
)

const grpcShutdownTimeout = 10 * time.Second

// CatalogProbe is the name of the only readiness dependency.
const CatalogProbe = "airport_catalog"

// AirlineProbe is the readiness dependency that exists only when an airline
// catalog is configured; an unconfigured airline catalog never affects readiness.
const AirlineProbe = "airline_catalog"

// Handlers is the Butterfly application object of flight.
type Handlers struct {
	cfg  *config.AppConfig
	snap *snapshot.Manager
	// airlines is nil unless an airline seed is configured and loaded.
	airlines atomic.Pointer[airlines.Index]
	// directory is nil unless the configured global airport directory verified and loaded. A
	// failure to load it never affects the pilot catalog, airlines or readiness.
	directory atomic.Pointer[airportdir.Directory]
	// dirDB is the opt-in PostgreSQL reader of the global directory (airport_directory.backend: postgres).
	// It is nil when that backend is off or could not be opened; the database itself is only
	// contacted by requests, never by the start or by readiness.
	dirDB atomic.Pointer[airportdb.Reader]
	grpc  atomic.Pointer[grpcx.Server]
}

func New(cfg *config.AppConfig) *Handlers {
	return &Handlers{cfg: cfg, snap: snapshot.NewManager(cfg.Catalog.Path, cfg.Catalog.MaxBytes)}
}

// SetIndex installs a prebuilt index; tests use it instead of loading a file.
func (h *Handlers) SetIndex(ix *catalog.Index) {
	h.snap.Install(ix, snapshot.State{Origin: snapshot.OriginLocalFile})
}

// Snapshots exposes the snapshot manager (tests, operator tooling).
func (h *Handlers) Snapshots() *snapshot.Manager { return h.snap }

// SetAirlineIndex installs a prebuilt airline index; tests use it instead of loading a file.
func (h *Handlers) SetAirlineIndex(ix *airlines.Index) { h.airlines.Store(ix) }

// SetDirectory installs a prebuilt global directory; tests use it instead of loading a version.
func (h *Handlers) SetDirectory(d *airportdir.Directory) { h.directory.Store(d) }

func (h *Handlers) directoryState() application.DirectoryState {
	if h.cfg.AirportDirectory.UsesPostgres() {
		return application.DirectoryState{Provider: dbProvider{h}, Configured: true}
	}
	return application.DirectoryState{Directory: h.directory.Load(), Configured: h.cfg.AirportDirectory.Path != ""}
}

// dbProvider resolves the published database version per request.
type dbProvider struct{ h *Handlers }

func (p dbProvider) Acquire(ctx context.Context) (application.DirectoryView, error) {
	r := p.h.dirDB.Load()
	if r == nil {
		return nil, errors.New("the airport directory database reader is not open")
	}
	v, err := r.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	return v, nil
}

// openDirectoryDB prepares the opt-in database reader. It never connects and never fails the
// start: a bad or unreadable connection setting is logged and the directory answers UNAVAILABLE.
func (h *Handlers) openDirectoryDB() {
	pg := h.cfg.AirportDirectory.Postgres
	dsn := pg.DSN
	if pg.DSNFile != "" {
		b, err := os.ReadFile(pg.DSNFile)
		if err != nil {
			slog.Error("flight airport directory database is not used: the DSN file cannot be read; the pilot catalog is unaffected",
				"path", pg.DSNFile, "error", err)
			return
		}
		dsn = strings.TrimSpace(string(b))
	}
	r, err := airportdb.Open(airportdb.Config{DSN: dsn, MaxConns: pg.MaxConns, QueryTimeout: pg.QueryTimeout})
	if err != nil {
		slog.Error("flight airport directory database is not used: the connection setting is invalid; the pilot catalog is unaffected", "error", err)
		return
	}
	h.dirDB.Store(r)
	slog.Info("flight global airport directory reads PostgreSQL (the connection is made per request)")
}

// loadDirectory verifies and loads the optional global directory. It never fails the start:
// a damaged version is logged and then simply not served.
func (h *Handlers) loadDirectory() {
	if h.cfg.AirportDirectory.UsesPostgres() {
		h.openDirectoryDB()
		return
	}
	path := h.cfg.AirportDirectory.Path
	if path == "" {
		return
	}
	start := time.Now()
	d, err := airportdir.Load(path, h.cfg.AirportDirectory.MaxBytes)
	if err != nil {
		slog.Error("flight global airport directory failed verification and is not served; the pilot catalog is unaffected",
			"path", path, "error", err)
		return
	}
	h.directory.Store(d)
	// The verified file buffers and decoder garbage of this one-off load are about as large as
	// the index itself; hand them back instead of keeping them as resident memory.
	debug.FreeOSMemory()
	slog.Info("flight global airport directory loaded", "path", path, "airports", d.Len(),
		"default_scope_airports", d.DefaultScopeLen(), "snapshot_id", d.Info().SnapshotID, "elapsed", time.Since(start).String())
}

// Bootstrap validates the configuration, loads the catalog file and starts the
// gRPC listener.
//
// With catalog.mode static (default) a missing or invalid catalog is an error: the listener is not
// started and the service never reports ready.
//
// With catalog.mode managed the file is the last-known-good snapshot written by this service. When
// it is missing, damaged or expired the service still starts, so that the release identity can
// deliver the first snapshot, but there is no catalog to answer from: /readyz is 503 and every
// AirportService call is UNAVAILABLE until a snapshot has been loaded.
func (h *Handlers) Bootstrap(context.Context) error {
	if err := h.cfg.Validate(); err != nil {
		return err
	}
	if h.cfg.Catalog.Managed() {
		if err := h.snap.LoadLocal(h.cfg.Catalog.MaxAge); err != nil {
			slog.Warn("flight has no valid local catalog snapshot: not ready until one is loaded", "path", h.cfg.Catalog.Path, "error", err)
		} else if st := h.snap.State(); st != nil {
			slog.Info("flight airport catalog loaded from the last-known-good snapshot", "path", h.cfg.Catalog.Path,
				"airports", st.AirportCount, "sha256", st.SHA256, "version_id", st.VersionID)
		}
	} else {
		c, err := catalog.LoadFile(h.cfg.Catalog.Path)
		if err != nil {
			return err
		}
		h.snap.Install(catalog.NewIndex(c), snapshot.State{SHA256: c.Source.InputSHA256, AirportCount: len(c.Airports), Origin: snapshot.OriginLocalFile})
		slog.Info("flight airport catalog loaded", "path", h.cfg.Catalog.Path, "airports", len(c.Airports),
			"input_sha256", c.Source.InputSHA256)
	}
	// The airline seed is independent of how the airport catalog is delivered.
	if path := h.cfg.Airlines.Path; path != "" {
		loaded, err := airlines.LoadFile(path)
		if err != nil {
			return err
		}
		h.airlines.Store(airlines.NewIndex(loaded.Catalog, loaded.SHA256))
		for _, w := range loaded.Warnings {
			slog.Warn("flight airline catalog warning", "code", w.Code, "path", w.Path, "message", w.Message)
		}
		slog.Info("flight airline catalog loaded", "path", path, "airlines", len(loaded.Catalog.Airlines),
			"sha256", loaded.SHA256)
	}
	h.loadDirectory()
	return h.StartGRPC()
}

// Check reports whether the airport catalog is loaded and, only when an airline
// catalog is configured, whether that one is loaded too.
func (h *Handlers) Check(ctx context.Context) []health.Status {
	probes := []health.Probe{{Name: CatalogProbe, Check: func(context.Context) error {
		if h.snap.Index() == nil {
			return fmt.Errorf("airport catalog is not loaded")
		}
		return nil
	}}}
	if h.cfg.Airlines.Path != "" {
		probes = append(probes, health.Probe{Name: AirlineProbe, Check: func(context.Context) error {
			if h.airlines.Load() == nil {
				return fmt.Errorf("airline catalog is not loaded")
			}
			return nil
		}})
	}
	return health.New(probes...).Check(ctx)
}

// StartGRPC starts the listener the BFF calls (TLS unless grpc.transport is
// h2c). Every call, anonymous ones included, must carry a credential from a
// trusted BFF key with aud=flight bound to the method. Without a loaded index
// there is no listener.
func (h *Handlers) StartGRPC() error {
	// A managed service may start without a catalog (see Bootstrap); a static one never does.
	if h.snap.Index() == nil && !h.cfg.Catalog.Managed() {
		return fmt.Errorf("airport catalog is not loaded")
	}
	verifier, err := h.cfg.InternalAuth.NewVerifier()
	if err != nil {
		return err
	}
	srv, err := grpcx.Start(h.cfg.GRPC, func(r grpc.ServiceRegistrar) {
		flightv1.RegisterSystemServiceServer(r, application.NewSystemService(h.Check))
		flightv1.RegisterAirportServiceServer(r, application.NewLiveAirportService(h.snap.Index))
		flightv1.RegisterCatalogSnapshotServiceServer(r, application.NewCatalogSnapshotService(h.snap, h.cfg.Catalog.Managed()))
		// Always registered: without a configured seed it answers FAILED_PRECONDITION.
		flightv1.RegisterAirlineServiceServer(r, application.NewAirlineService(h.airlines.Load()))
		// Always registered, like the airline service: not configured is FAILED_PRECONDITION,
		// a version that failed verification is UNAVAILABLE.
		flightv1.RegisterAirportDirectoryServiceServer(r, application.NewAirportDirectoryService(h.directoryState))
	}, []grpc.UnaryServerInterceptor{rpcauth.UnaryServerInterceptor(verifier)}, []grpc.StreamServerInterceptor{rpcauth.StreamServerInterceptor(verifier)})
	if err != nil {
		return fmt.Errorf("start grpc: %w", err)
	}
	h.grpc.Store(srv)
	slog.Info("flight grpc listening", "addr", srv.Addr(), "transport", srv.Transport())
	return nil
}

// GRPCAddr is the address the gRPC server listens on, or "" when not started.
func (h *Handlers) GRPCAddr() string {
	if srv := h.grpc.Load(); srv != nil {
		return srv.Addr()
	}
	return ""
}

func (h *Handlers) Shutdown() error {
	if s := h.grpc.Swap(nil); s != nil {
		s.Shutdown(grpcShutdownTimeout)
	}
	if r := h.dirDB.Swap(nil); r != nil {
		_ = r.Close()
	}
	return nil
}

// Routes serves only the liveness and readiness probes: there is no business
// path over HTTP.
func (h *Handlers) Routes(r *gin.Engine) {
	r.GET("/ping", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"message": "pong"}) })
	r.GET("/readyz", func(c *gin.Context) {
		s := h.Check(c)
		code := http.StatusOK
		if !health.Ready(s) {
			code = http.StatusServiceUnavailable
		}
		c.JSON(code, gin.H{"ready": health.Ready(s), "dependencies": s})
	})
}
