package app

import (
	"butterfly.orx.me/core/store/sqldb"
	"context"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/timeline/accountcleanup"
	"github.com/kongken/mono/internal/timeline/application"
	"github.com/kongken/mono/internal/timeline/config"
	"github.com/kongken/mono/internal/timeline/ent"
	"github.com/kongken/mono/internal/timeline/media"
	timelinev1 "github.com/kongken/mono/pkg/proto/timeline/v1"
	"google.golang.org/grpc"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"
)

type Resources struct {
	DB     *ent.Client
	Health *health.Checker
}
type Handlers struct {
	cfg       *config.AppConfig
	resources atomic.Pointer[Resources]
	grpc      atomic.Pointer[grpcx.Server]
	stopMaint atomic.Pointer[context.CancelFunc]
}

// MaintenanceInterval is how often abandoned attachment reservations are reaped.
const MaintenanceInterval = time.Minute

func New(cfg *config.AppConfig) *Handlers { return &Handlers{cfg: cfg} }
func (h *Handlers) Bootstrap(ctx context.Context) error {
	if e := h.cfg.Validate(); e != nil {
		return e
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
	if e := db.PingContext(ctx); e != nil {
		return e
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	if h.cfg.AutoMigrate {
		if e := client.Schema.Create(ctx); e != nil {
			return e
		}
	}
	h.resources.Store(&Resources{DB: client, Health: health.New(health.Probe{Name: "postgres", Check: db.PingContext})})
	if e := h.StartGRPC(); e != nil {
		return e
	}
	h.startMaintenance()
	return nil
}
func (h *Handlers) Check(ctx context.Context) []health.Status {
	if r := h.resources.Load(); r != nil && r.Health != nil {
		return r.Health.Check(ctx)
	}
	return []health.Status{{Name: "postgres"}}
}
func (h *Handlers) StartGRPC() error {
	v, e := h.cfg.InternalAuth.NewVerifier()
	if e != nil {
		return e
	}
	srv, e := grpcx.Start(h.cfg.GRPC, func(r grpc.ServiceRegistrar) {
		if res := h.resources.Load(); res != nil {
			timelinev1.RegisterTimelineServiceServer(r, application.NewTimelineService(res.DB))
			timelinev1.RegisterMediaServiceServer(r, application.NewMediaService(&media.Store{DB: res.DB}))
			timelinev1.RegisterAccountCleanupServiceServer(r, application.NewAccountCleanupService(&accountcleanup.Store{DB: res.DB}))
		}
	}, []grpc.UnaryServerInterceptor{rpcauth.UnaryServerInterceptor(v)}, []grpc.StreamServerInterceptor{rpcauth.StreamServerInterceptor(v)})
	if e != nil {
		return e
	}
	h.grpc.Store(srv)
	return nil
}

// startMaintenance reaps attachment reservations that were never confirmed. Timeline holds no objects:
// it only forgets rows whose upload window closed, and filesrv reclaims its own reservations. A failed pass
// is logged and retried on the next tick.
func (h *Handlers) startMaintenance() {
	res := h.resources.Load()
	if res == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	if old := h.stopMaint.Swap(&cancel); old != nil {
		(*old)()
	}
	st := &media.Store{DB: res.DB}
	go func() {
		ticker := time.NewTicker(MaintenanceInterval)
		defer ticker.Stop()
		for {
			if _, err := media.ReapPending(ctx, st); err != nil && ctx.Err() == nil {
				slog.Warn("timeline: reaping abandoned attachment reservations failed", "error", err)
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
		s.Shutdown(10 * time.Second)
	}
	if r := h.resources.Swap(nil); r != nil && r.DB != nil {
		return r.DB.Close()
	}
	return nil
}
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
