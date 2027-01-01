// Package app wires the mail service: stores, the Workspace adapter, the job worker and the
// internal gRPC listener. The service has no public routes; browsers reach it through the BFF.
package app

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	redisstore "butterfly.orx.me/core/store/redis"
	"butterfly.orx.me/core/store/sqldb"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kongken/mono/internal/mail/application"
	"github.com/kongken/mono/internal/mail/config"
	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/google"
	"github.com/kongken/mono/internal/mail/limits"
	"github.com/kongken/mono/internal/mail/managed"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
)

// Resources are the running parts of the service.
type Resources struct {
	DB     *ent.Client
	Core   *core.Service
	Limits application.Limiter
	Health *health.Checker
}

type Handlers struct {
	cfg       *config.AppConfig
	resources atomic.Pointer[Resources]
	grpc      atomic.Pointer[grpcx.Server]
	worker    struct {
		sync.Mutex
		stop context.CancelFunc
		done chan struct{}
	}
}

func New(cfg *config.AppConfig) *Handlers { return &Handlers{cfg: cfg} }

// NewResources builds the service on open stores and takes over the mail domains of an old
// configuration. opts reach the Workspace adapter; production passes none.
func NewResources(ctx context.Context, cfg *config.AppConfig, db *ent.Client, rdb redis.Cmdable, account google.ServiceAccount, probes []health.Probe, opts []google.Option, coreOpts ...core.Option) (*Resources, error) {
	client, err := google.New(account, managed.New(managed.DB{Client: db}), opts...)
	if err != nil {
		return nil, err
	}
	limiter := limits.New(rdb, cfg.KeyPrefix)
	service := core.New(db, client, limiter, coreOpts...)
	if err = service.ImportDomains(ctx, cfg.Domains); err != nil {
		return nil, err
	}
	return &Resources{DB: db, Core: service, Limits: limiter, Health: health.New(probes...)}, nil
}

func (h *Handlers) SetResources(r *Resources) { h.resources.Store(r) }

// Bootstrap runs after Butterfly loads YAML and registers its named store clients.
func (h *Handlers) Bootstrap(ctx context.Context) error {
	if err := h.cfg.Validate(); err != nil {
		return err
	}
	account, err := h.cfg.Google.ServiceAccount()
	if err != nil {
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
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err = db.PingContext(ctx); err != nil {
		return fmt.Errorf("postgres startup check: %w", err)
	}
	cache := redisstore.GetClient(h.cfg.RedisStore)
	if cache == nil {
		return fmt.Errorf("redis_store does not refer to a configured store.redis client")
	}
	if err = cache.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("redis startup check: %w", err)
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	if h.cfg.AutoMigrate {
		if err = client.Schema.Create(ctx); err != nil {
			_ = client.Close()
			return fmt.Errorf("ent migration: %w", err)
		}
	}
	// Google is not a readiness probe: while it is down the service still answers and queues.
	res, err := NewResources(ctx, h.cfg, client, cache, account, []health.Probe{
		{Name: "postgres", Check: db.PingContext},
		{Name: "redis", Check: func(ctx context.Context) error { return cache.Ping(ctx).Err() }},
	}, nil)
	if err != nil {
		_ = client.Close()
		return err
	}
	h.resources.Store(res)
	if err = h.StartGRPC(); err != nil {
		_ = h.Shutdown()
		return err
	}
	h.StartWorker()
	return nil
}

func (h *Handlers) Check(ctx context.Context) []health.Status {
	if r := h.resources.Load(); r != nil && r.Health != nil {
		return r.Health.Check(ctx)
	}
	return []health.Status{{Name: "postgres"}, {Name: "redis"}}
}

// StartGRPC serves the internal contracts. SetResources or Bootstrap comes first.
func (h *Handlers) StartGRPC() error {
	v, err := h.cfg.InternalAuth.NewVerifier()
	if err != nil {
		return err
	}
	r := h.resources.Load()
	if r == nil {
		return fmt.Errorf("mail resources are not set")
	}
	srv, err := grpcx.Start(h.cfg.GRPC, func(reg grpc.ServiceRegistrar) {
		mailv1.RegisterSystemServiceServer(reg, application.NewSystemService(h.Check))
		mailv1.RegisterMailboxServiceServer(reg, application.NewMailboxService(r.Core, r.Limits))
		mailv1.RegisterMessageServiceServer(reg, application.NewMessageService(r.Core, r.Limits))
		mailv1.RegisterContentServiceServer(reg, application.NewContentService(r.Core, r.Limits))
		mailv1.RegisterDomainServiceServer(reg, application.NewDomainService(r.Core, r.Limits))
		mailv1.RegisterPurchaseServiceServer(reg, application.NewPurchaseService(r.Core, r.Limits))
		mailv1.RegisterSettlementServiceServer(reg, application.NewSettlementService(r.Core))
		mailv1.RegisterReminderServiceServer(reg, application.NewReminderService(r.Core))
		mailv1.RegisterMailAdminServiceServer(reg, application.NewAdminService(r.Core))
		mailv1.RegisterAccountCleanupServiceServer(reg, application.NewAccountCleanupService(r.Core))
	}, []grpc.UnaryServerInterceptor{rpcauth.UnaryServerInterceptor(v)}, []grpc.StreamServerInterceptor{rpcauth.StreamServerInterceptor(v)})
	if err != nil {
		return err
	}
	h.grpc.Store(srv)
	return nil
}

// GRPCAddr is the address of the started gRPC listener.
func (h *Handlers) GRPCAddr() string {
	if s := h.grpc.Load(); s != nil {
		return s.Addr()
	}
	return ""
}

// StartWorker runs the sweeps and provider jobs in the background.
func (h *Handlers) StartWorker() {
	r := h.resources.Load()
	h.worker.Lock()
	defer h.worker.Unlock()
	if r == nil || h.worker.stop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	h.worker.stop, h.worker.done = cancel, done
	go func() { defer close(done); r.Core.Run(ctx) }()
}

// StopWorker ends the background work; an interrupted job runs again after a restart.
func (h *Handlers) StopWorker() {
	h.worker.Lock()
	defer h.worker.Unlock()
	if h.worker.stop == nil {
		return
	}
	h.worker.stop()
	<-h.worker.done
	h.worker.stop = nil
}

func (h *Handlers) Shutdown() error {
	if s := h.grpc.Swap(nil); s != nil {
		s.Shutdown(10 * time.Second)
	}
	h.StopWorker()
	if r := h.resources.Swap(nil); r != nil && r.DB != nil {
		return r.DB.Close()
	}
	return nil
}

// Routes serves the internal health endpoints; business RPCs are gRPC only.
func (h *Handlers) Routes(r *gin.Engine) {
	_ = r.SetTrustedProxies(nil)
	r.GET("/ping", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"message": "pong"}) })
	r.GET("/readyz", func(c *gin.Context) {
		statuses := h.Check(c.Request.Context())
		code := http.StatusOK
		if !health.Ready(statuses) {
			code = http.StatusServiceUnavailable
		}
		c.JSON(code, gin.H{"ready": health.Ready(statuses), "dependencies": statuses})
	})
}
