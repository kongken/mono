// Package app wires the billing service: the store, the Stripe adapter, the worker and the
// internal gRPC listener. The service has no public routes; Stripe's webhooks reach it through
// the BFF.
package app

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"butterfly.orx.me/core/store/sqldb"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kongken/mono/internal/billing/application"
	"github.com/kongken/mono/internal/billing/config"
	"github.com/kongken/mono/internal/billing/core"
	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/stripe"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	"google.golang.org/grpc"
)

// Resources are the running parts of the service.
type Resources struct {
	DB     *ent.Client
	Core   *core.Service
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

// NewResources builds the service on an open store. opts reach the Stripe adapter; production
// passes none.
func NewResources(db *ent.Client, credentials config.Credentials, probes []health.Probe, opts []stripe.Option, coreOpts ...core.Option) (*Resources, error) {
	client, err := stripe.New(credentials.SecretKey, credentials.WebhookSecrets, opts...)
	if err != nil {
		return nil, err
	}
	return &Resources{DB: db, Core: core.New(db, client, credentials.Live, coreOpts...), Health: health.New(probes...)}, nil
}

func (h *Handlers) SetResources(r *Resources) { h.resources.Store(r) }

// Bootstrap runs after Butterfly loads YAML and registers its named store clients.
func (h *Handlers) Bootstrap(ctx context.Context) error {
	if err := h.cfg.Validate(); err != nil {
		return err
	}
	credentials, err := h.cfg.Stripe.Load()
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
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	if h.cfg.AutoMigrate {
		if err = client.Schema.Create(ctx); err != nil {
			_ = client.Close()
			return fmt.Errorf("ent migration: %w", err)
		}
	}
	// Stripe is not a readiness probe: while it is down the service still answers and catches up later.
	res, err := NewResources(client, credentials, []health.Probe{{Name: "postgres", Check: db.PingContext}}, nil)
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
	return []health.Status{{Name: "postgres"}}
}

// StartGRPC serves the internal contracts. SetResources or Bootstrap comes first.
func (h *Handlers) StartGRPC() error {
	v, err := h.cfg.InternalAuth.NewVerifier()
	if err != nil {
		return err
	}
	r := h.resources.Load()
	if r == nil {
		return fmt.Errorf("billing resources are not set")
	}
	srv, err := grpcx.Start(h.cfg.GRPC, func(reg grpc.ServiceRegistrar) {
		billingv1.RegisterSystemServiceServer(reg, application.NewSystemService(h.Check))
		billingv1.RegisterPaymentServiceServer(reg, application.NewPaymentService(r.Core))
		billingv1.RegisterBillingAdminServiceServer(reg, application.NewAdminService(r.Core))
		billingv1.RegisterAccountCleanupServiceServer(reg, application.NewAccountCleanupService(r.Core))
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

// StartWorker runs the checks against Stripe in the background.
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

// StopWorker ends the background work; an interrupted check runs again after a restart.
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
