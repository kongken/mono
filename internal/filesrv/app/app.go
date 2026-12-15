// Package app wires the filesrv service: PostgreSQL, the S3 client, the internal
// gRPC server and the cleanup loops.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	s3store "butterfly.orx.me/core/store/s3"
	"butterfly.orx.me/core/store/sqldb"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kongken/mono/internal/filesrv/application"
	"github.com/kongken/mono/internal/filesrv/artifacts"
	"github.com/kongken/mono/internal/filesrv/config"
	"github.com/kongken/mono/internal/filesrv/ent"
	"github.com/kongken/mono/internal/filesrv/files"
	"github.com/kongken/mono/internal/platform/blobstore"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	"google.golang.org/grpc"
)

// MaintenanceInterval is how often the cleanup queue is drained and abandoned
// reservations are reclaimed.
const MaintenanceInterval = time.Minute

const grpcShutdownTimeout = 10 * time.Second

// Resources are the live dependencies of the service.
type Resources struct {
	DB    *ent.Client
	Blobs files.Store
	Files *files.Service
	// Artifacts is the system artifact store (flight airport catalog). It is independent of Files.
	Artifacts *artifacts.Service
	Health    *health.Checker
}

// Handlers is the Butterfly application object of filesrv.
type Handlers struct {
	cfg       *config.AppConfig
	resources atomic.Pointer[Resources]
	grpc      atomic.Pointer[grpcx.Server]
	stopMaint atomic.Pointer[context.CancelFunc]
	// grpcUnaryExtra run after authentication; tests inject faults with them.
	grpcUnaryExtra []grpc.UnaryServerInterceptor
}

// SetGRPCTestUnaryInterceptors adds server interceptors behind the authentication one; tests only.
func (h *Handlers) SetGRPCTestUnaryInterceptors(in ...grpc.UnaryServerInterceptor) {
	h.grpcUnaryExtra = append(h.grpcUnaryExtra, in...)
}

func New(cfg *config.AppConfig) *Handlers { return &Handlers{cfg: cfg} }

// SetResources installs prebuilt dependencies; tests use it instead of Bootstrap.
func (h *Handlers) SetResources(r *Resources) { h.resources.Store(r) }

// Files exposes the core service (tests, operator tooling).
func (h *Handlers) Files() *files.Service {
	if r := h.resources.Load(); r != nil {
		return r.Files
	}
	return nil
}

func (h *Handlers) Bootstrap(ctx context.Context) error {
	if err := h.cfg.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	db := sqldb.GetDB(h.cfg.DBStore)
	if db == nil {
		return fmt.Errorf("db_store does not refer to a configured store.db client")
	}
	if _, ok := db.Driver().(*stdlib.Driver); !ok {
		return fmt.Errorf("db_store must use PostgreSQL")
	}
	if err := db.PingContext(ctx); err != nil {
		return err
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	s3c, bucket := s3store.GetClient(h.cfg.Storage.S3Store), s3store.GetBucket(h.cfg.Storage.S3Store)
	if s3c == nil || bucket == "" {
		return fmt.Errorf("storage.s3_store must refer to a configured S3 client with a bucket")
	}
	blobs := blobstore.NewS3(s3c, bucket, h.cfg.Storage.KeyPrefix)
	if err := blobs.Check(ctx); err != nil {
		return fmt.Errorf("S3 bucket unavailable: %w", err)
	}
	if h.cfg.AutoMigrate {
		if err := client.Schema.Create(ctx); err != nil {
			return err
		}
	}
	svcCfg, err := h.cfg.ServiceConfig()
	if err != nil {
		return err
	}
	h.resources.Store(&Resources{
		DB: client, Blobs: blobs, Files: files.New(client, blobs, svcCfg), Artifacts: artifacts.New(client, blobs, h.cfg.SystemArtifacts.Service()),
		Health: health.New(health.Probe{Name: "postgres", Check: db.PingContext}, health.Probe{Name: "s3", Check: blobs.Check}),
	})
	if err := h.StartGRPC(); err != nil {
		return err
	}
	h.StartMaintenance()
	return nil
}

// Check reports the readiness of PostgreSQL and S3.
func (h *Handlers) Check(ctx context.Context) []health.Status {
	if r := h.resources.Load(); r != nil && r.Health != nil {
		return r.Health.Check(ctx)
	}
	return []health.Status{{Name: "postgres"}, {Name: "s3"}}
}

// StartGRPC starts the listener the BFF calls (TLS unless grpc.transport is h2c).
// Every call, anonymous ones included, must carry a credential from a trusted BFF
// key with aud=filesrv bound to the method.
func (h *Handlers) StartGRPC() error {
	verifier, err := h.cfg.InternalAuth.NewVerifier()
	if err != nil {
		return err
	}
	srv, err := grpcx.Start(h.cfg.GRPC, func(r grpc.ServiceRegistrar) {
		filesrvv1.RegisterSystemServiceServer(r, application.NewSystemService(h.Check))
		if res := h.resources.Load(); res != nil && res.Files != nil {
			filesrvv1.RegisterFileServiceServer(r, application.NewFileService(res.Files))
			filesrvv1.RegisterAccountCleanupServiceServer(r, application.NewAccountCleanupService(res.Files))
		}
		if res := h.resources.Load(); res != nil && res.Artifacts != nil {
			filesrvv1.RegisterSystemArtifactServiceServer(r, application.NewSystemArtifactService(res.Artifacts))
		}
	}, append([]grpc.UnaryServerInterceptor{rpcauth.UnaryServerInterceptor(verifier)}, h.grpcUnaryExtra...), []grpc.StreamServerInterceptor{rpcauth.StreamServerInterceptor(verifier)})
	if err != nil {
		return fmt.Errorf("start grpc: %w", err)
	}
	h.grpc.Store(srv)
	slog.Info("filesrv grpc listening", "addr", srv.Addr(), "transport", srv.Transport())
	return nil
}

// GRPCAddr is the address the gRPC server listens on, or "" when not started.
func (h *Handlers) GRPCAddr() string {
	if srv := h.grpc.Load(); srv != nil {
		return srv.Addr()
	}
	return ""
}

// StartMaintenance drains the cleanup queue and reclaims abandoned reservations
// for the life of the service. A failed pass is logged and retried on the next
// tick: queue rows stay pending.
func (h *Handlers) StartMaintenance() {
	res := h.resources.Load()
	if res == nil || res.Files == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	if old := h.stopMaint.Swap(&cancel); old != nil {
		(*old)()
	}
	go func() {
		ticker := time.NewTicker(MaintenanceInterval)
		defer ticker.Stop()
		for {
			if err := res.Files.Reap(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("filesrv reclaim of abandoned uploads failed", "error", err)
			}
			if err := res.Files.Drain(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("filesrv cleanup queue: some objects are still pending", "error", err)
			}
			if res.Artifacts != nil {
				if err := res.Artifacts.Maintain(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("filesrv system artifacts: expired versions are still pending removal", "error", err)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (h *Handlers) Shutdown() error {
	if stop := h.stopMaint.Swap(nil); stop != nil {
		(*stop)()
	}
	if s := h.grpc.Swap(nil); s != nil {
		s.Shutdown(grpcShutdownTimeout)
	}
	if r := h.resources.Swap(nil); r != nil && r.DB != nil {
		return r.DB.Close()
	}
	return nil
}

// Routes serves only the liveness and readiness probes.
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
