// Package app wires the flight service: it loads and validates the local airport
// catalog, builds the in-memory index and serves the internal gRPC API. There is
// no database, object storage or outbound network access.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/kongken/mono/internal/flight/application"
	"github.com/kongken/mono/internal/flight/catalog"
	"github.com/kongken/mono/internal/flight/config"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc"
)

const grpcShutdownTimeout = 10 * time.Second

// CatalogProbe is the name of the only readiness dependency.
const CatalogProbe = "airport_catalog"

// Handlers is the Butterfly application object of flight.
type Handlers struct {
	cfg   *config.AppConfig
	index atomic.Pointer[catalog.Index]
	grpc  atomic.Pointer[grpcx.Server]
}

func New(cfg *config.AppConfig) *Handlers { return &Handlers{cfg: cfg} }

// SetIndex installs a prebuilt index; tests use it instead of loading a file.
func (h *Handlers) SetIndex(ix *catalog.Index) { h.index.Store(ix) }

// Bootstrap validates the configuration, loads the catalog file and starts the
// gRPC listener. A missing or invalid catalog is an error: the listener is not
// started and the service never reports ready.
func (h *Handlers) Bootstrap(context.Context) error {
	if err := h.cfg.Validate(); err != nil {
		return err
	}
	c, err := catalog.LoadFile(h.cfg.Catalog.Path)
	if err != nil {
		return err
	}
	h.index.Store(catalog.NewIndex(c))
	slog.Info("flight airport catalog loaded", "path", h.cfg.Catalog.Path, "airports", len(c.Airports),
		"input_sha256", c.Source.InputSHA256)
	return h.StartGRPC()
}

// Check reports whether the airport catalog is loaded.
func (h *Handlers) Check(ctx context.Context) []health.Status {
	return health.New(health.Probe{Name: CatalogProbe, Check: func(context.Context) error {
		if h.index.Load() == nil {
			return fmt.Errorf("airport catalog is not loaded")
		}
		return nil
	}}).Check(ctx)
}

// StartGRPC starts the listener the BFF calls (TLS unless grpc.transport is
// h2c). Every call, anonymous ones included, must carry a credential from a
// trusted BFF key with aud=flight bound to the method. Without a loaded index
// there is no listener.
func (h *Handlers) StartGRPC() error {
	ix := h.index.Load()
	if ix == nil {
		return fmt.Errorf("airport catalog is not loaded")
	}
	verifier, err := h.cfg.InternalAuth.NewVerifier()
	if err != nil {
		return err
	}
	srv, err := grpcx.Start(h.cfg.GRPC, func(r grpc.ServiceRegistrar) {
		flightv1.RegisterSystemServiceServer(r, application.NewSystemService(h.Check))
		flightv1.RegisterAirportServiceServer(r, application.NewAirportService(ix))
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
