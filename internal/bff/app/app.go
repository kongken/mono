// Package app wires the BFF: the public entry in front of every business
// service.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"butterfly.orx.me/core/store/redis"
	"butterfly.orx.me/core/store/sqldb"
	"connectrpc.com/connect"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kongken/mono/internal/bff/accesstoken"
	"github.com/kongken/mono/internal/bff/adminguard"
	bffauth "github.com/kongken/mono/internal/bff/auth"
	bffbilling "github.com/kongken/mono/internal/bff/billing"
	"github.com/kongken/mono/internal/bff/config"
	"github.com/kongken/mono/internal/bff/ent"
	bfffilesrv "github.com/kongken/mono/internal/bff/filesrv"
	bffflight "github.com/kongken/mono/internal/bff/flight"
	"github.com/kongken/mono/internal/bff/flightrelease"
	"github.com/kongken/mono/internal/bff/gateway"
	"github.com/kongken/mono/internal/bff/ingress"
	bffmail "github.com/kongken/mono/internal/bff/mail"
	bffmetro "github.com/kongken/mono/internal/bff/metro"
	"github.com/kongken/mono/internal/bff/metro/mcp"
	"github.com/kongken/mono/internal/bff/navigation"
	"github.com/kongken/mono/internal/bff/ratelimit"
	"github.com/kongken/mono/internal/bff/session"
	bfftimeline "github.com/kongken/mono/internal/bff/timeline"
	timelinemcp "github.com/kongken/mono/internal/bff/timeline/mcp"
	bfftripmap "github.com/kongken/mono/internal/bff/tripmap"
	"github.com/kongken/mono/internal/bff/upstream"
	"github.com/kongken/mono/internal/bff/useradmin"
	"github.com/kongken/mono/internal/bff/usersrv"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/httpx"
	"github.com/kongken/mono/pkg/proto/bff/billing/v1/bffbillingv1connect"
	bfftimelinev1connect "github.com/kongken/mono/pkg/proto/bff/timeline/v1/bfftimelinev1connect"
	"github.com/kongken/mono/pkg/proto/bff/v1/bffv1connect"
	timelinev1 "github.com/kongken/mono/pkg/proto/timeline/v1"
	tripmapv1 "github.com/kongken/mono/pkg/proto/tripmap/v1"
	redisclient "github.com/redis/go-redis/v9"
)

const publicPrefix = "/api/bff."

// authReadMaxBytes bounds a request to the account, profile and access-token
// services.
const authReadMaxBytes = 16 << 10

type Resources struct {
	DB        *ent.Client
	Redis     *redisclient.Client
	KeyPrefix string
}

type Handlers struct {
	cfg           *config.Config
	services      []gateway.Service
	gateway       atomic.Pointer[gateway.Gateway]
	health        atomic.Pointer[health.Checker]
	productHealth atomic.Pointer[map[string]*health.Checker]
	public        atomic.Pointer[http.Handler]
	upstreams     atomic.Pointer[upstream.Clients]
	resources     atomic.Pointer[Resources]
	auth          atomic.Pointer[bffauth.Handler]
	authSvc       atomic.Pointer[bffauth.Service]
	usersClient   atomic.Pointer[usersrv.Client]
	adminGuard    atomic.Pointer[adminguard.Guard]
	stopRunner    atomic.Pointer[context.CancelFunc]
	files         atomic.Pointer[bfffilesrv.Client]
	outbox        atomic.Pointer[bfffilesrv.Outbox]
	stopOutbox    atomic.Pointer[context.CancelFunc]
	settler       atomic.Pointer[bffbilling.Settler]
	stopSettler   atomic.Pointer[context.CancelFunc]
	reminders     atomic.Pointer[bffmail.Reminders]
	stopReminders atomic.Pointer[context.CancelFunc]
	flightRelease atomic.Pointer[flightrelease.Handler]
}

// isolatedProducts report their health on their own endpoint (/readyz/<name>) instead of the global
// readiness, so an outage of one of them never takes the others out of service.
var isolatedProducts = []string{bffflight.Service, bffmail.Service, bffbilling.Service}

// OutboxInterval is how often undelivered file releases are retried.
const OutboxInterval = 30 * time.Second

func New(cfg *config.Config) *Handlers {
	return &Handlers{cfg: cfg, services: gateway.Services}
}

func (h *Handlers) SetServices(services []gateway.Service) { h.services = services }
func (h *Handlers) SetResources(r *Resources)              { h.resources.Store(r) }

func (h *Handlers) Bootstrap() error {
	services := gateway.Active(h.services, h.cfg.Upstreams)
	if err := h.cfg.Validate(gateway.Names(services)); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if h.cfg.DBStore != "" {
		if err := h.bootstrapStores(ctx); err != nil {
			return err
		}
	}
	gw, err := gateway.New(h.cfg, services)
	if err != nil {
		return err
	}
	grpcServices := gateway.GRPCNames(services)
	if err := h.cfg.ValidateInternal(grpcServices); err != nil {
		return err
	}
	var clients *upstream.Clients
	if len(grpcServices) > 0 {
		clients, err = upstream.Dial(h.cfg, grpcServices)
		if err != nil {
			return err
		}
		h.upstreams.Store(clients)
	}
	if clients != nil {
		// The filesrv client and the release outbox exist before the handlers that orchestrate files are built.
		h.startFileOutbox(clients)
		if err := h.startFlightRelease(clients); err != nil {
			return err
		}
		public, err := h.publicAPI(clients)
		if err != nil {
			return err
		}
		h.public.Store(&public)
		h.startDeletionRunner()
		h.startSettler(clients)
		h.startReminders(clients)
	}
	probes := gw.Probes()
	if r := h.resources.Load(); r != nil && r.DB != nil {
		probes = append(probes, health.Probe{Name: "bff_postgres", Check: func(ctx context.Context) error {
			_, err := r.DB.Session.Query().Exist(ctx)
			return err
		}})
		if r.Redis != nil {
			probes = append(probes, health.Probe{Name: "bff_redis", Check: func(ctx context.Context) error {
				return r.Redis.Ping(ctx).Err()
			}})
		}
	}
	if clients != nil {
		probes = append(probes, upstream.GRPCProbes(clients, grpcServices)...)
	}
	h.gateway.Store(gw)
	// Only flight, mail and billing are isolated. Existing products retain their aggregate readiness
	// semantics, including optional metro/timeline once configured.
	var required []health.Probe
	products := map[string][]health.Probe{}
	for _, probe := range probes {
		if name := strings.TrimSuffix(probe.Name, "_grpc"); slices.Contains(isolatedProducts, name) {
			products[name] = append(products[name], probe)
		} else {
			required = append(required, probe)
		}
	}
	h.health.Store(health.New(required...))
	checkers := map[string]*health.Checker{}
	for name, list := range products {
		checkers[name] = health.New(list...)
	}
	h.productHealth.Store(&checkers)
	return nil
}

func (h *Handlers) bootstrapStores(ctx context.Context) error {
	if r := h.resources.Load(); r != nil {
		return nil
	}
	if h.cfg.DBStore == "" || h.cfg.RedisStore == "" {
		return fmt.Errorf("db_store and redis_store are required")
	}
	db := sqldb.GetDB(h.cfg.DBStore)
	if db == nil {
		return fmt.Errorf("db_store does not refer to a configured store.db client")
	}
	if _, ok := db.Driver().(*stdlib.Driver); !ok {
		return fmt.Errorf("db_store must use PostgreSQL")
	}
	cache := redis.GetClient(h.cfg.RedisStore)
	if cache == nil {
		return fmt.Errorf("redis_store does not refer to a configured store.redis client")
	}
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("postgres startup check: %w", err)
	}
	if err := cache.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("redis startup check: %w", err)
	}
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	if h.cfg.AutoMigrate {
		if err := client.Schema.Create(ctx); err != nil {
			_ = client.Close()
			return fmt.Errorf("ent migration: %w", err)
		}
	}
	h.resources.Store(&Resources{DB: client, Redis: cache, KeyPrefix: h.cfg.KeyPrefix})
	return nil
}

// heavyProcedures are the procedures that get the long request deadline: account
// deletion plus each product's own.
func heavyProcedures() map[string]bool {
	heavy := map[string]bool{bffv1connect.AuthServiceDeleteAccountProcedure: true, bffv1connect.AuthServiceRetryAccountDeletionProcedure: true}
	for procedure := range bfftripmap.HeavyProcedures() {
		heavy[procedure] = true
	}
	for procedure := range bfftimeline.HeavyProcedures() {
		heavy[procedure] = true
	}
	for procedure := range bffmetro.HeavyProcedures() {
		heavy[procedure] = true
	}
	for procedure := range bffmail.HeavyProcedures() {
		heavy[procedure] = true
	}
	return heavy
}

// publicAPI builds the public Connect handler. It fails when the account wiring cannot be built
// (an unusable navigation registry): the caller must then not serve, instead of serving an
// API whose sign-in return flow silently refuses everything.
func (h *Handlers) publicAPI(clients *upstream.Clients) (http.Handler, error) {
	conn := clients.Conn(bfftripmap.Service)
	usersConn := clients.Conn(usersrv.Service)
	// The admin perimeter exists even when nothing is configured: an empty allowlist
	// (or no registered console) refuses every management procedure.
	guard, err := adminguard.New(h.cfg.Admin, h.cfg.Navigation.Apps[navigation.AppAdmin].Origin)
	if err != nil {
		return nil, fmt.Errorf("admin: %w", err)
	}
	h.adminGuard.Store(guard)
	// The account procedures take the user center's origin only (the old-mail transition aside).
	accountOrigins, err := newAccountOriginPolicy(h.cfg, usersConn != nil)
	if err != nil {
		return nil, fmt.Errorf("account origins: %w", err)
	}
	switch {
	case accountOrigins.legacyExpired():
		slog.Warn("auth.legacy_mail_transition has ended: its origins are no longer accepted; remove the section", "until", h.cfg.Auth.LegacyMailTransition.Until)
	case accountOrigins != nil && len(accountOrigins.legacy) > 0:
		slog.Warn("auth.legacy_mail_transition is active: product origins may complete old account mails until it ends", "until", h.cfg.Auth.LegacyMailTransition.Until)
	}
	policy := ingress.Policy{
		Perimeter: func(procedure string, header http.Header, remoteAddr string) error {
			// AccessTokenService serves both account self-service (Timeline tokens
			// from OzID) and metro administration (the console). Only the latter
			// uses the source allowlist; accountOriginPolicy still rejects every
			// other origin.
			consoleToken := isAccessTokenProcedure(procedure) && h.accessTokenOrigins().IsConsole(header)
			if isAdminProcedure(procedure) || consoleToken {
				return guard.Check(header, remoteAddr)
			}
			return accountOrigins.Check(procedure, header)
		},
		// The console's token administration needs metro-admin, as it did before Timeline
		// self-service shared the service; the user center's origin needs no role.
		RequiredRole: func(procedure string, header http.Header) string {
			if isAccessTokenProcedure(procedure) {
				return h.accessTokenOrigins().RequiredRole(header)
			}
			return ""
		},
		ClientIPHeader:     h.cfg.ClientIPHeader,
		AllowedOrigins:     h.cfg.CORSAllowedOrigins,
		Heavy:              heavyProcedures(),
		AdminSessionMaxAge: h.cfg.Auth.AdminSessionLimit(),
	}
	if r := h.resources.Load(); r != nil && usersConn != nil {
		cookies := session.CookieConfig{Path: "/", SameSite: http.SameSiteLaxMode, Secure: h.cfg.Auth.CookieSecure, Domain: h.cfg.Auth.CookieDomain}
		users := usersrv.New(usersConn)
		h.usersClient.Store(users)
		svc := bffauth.NewService(&h.cfg.Auth, cookies, r.DB, ratelimit.New(r.Redis, r.KeyPrefix), users, h.cleaners(clients))
		h.authSvc.Store(svc)
		// config.Validate has already checked this; failing here too keeps the wiring from
		// ever serving without the registry it was configured with.
		registry, err := navigation.New(h.cfg.Navigation, h.cfg.CORSAllowedOrigins, h.cfg.Auth.CookieSecure)
		if err != nil {
			return nil, fmt.Errorf("navigation: %w", err)
		}
		authHandler := bffauth.NewHandler(svc, h.cfg.Auth.CSRFTokenTTL).WithNavigation(registry)
		h.auth.Store(authHandler)
		policy.Authenticate = authHandler.Authenticate
		policy.DeletionKnown = authHandler.DeletionKnown
		if conn != nil {
			// tripmap keeps a display projection of the account, ensured before a
			// signed-in tripmap request.
			policy.Projection = bfftripmap.NewProjector(r.Redis, r.KeyPrefix, users, tripmapv1.NewProfileServiceClient(conn)).Ensure
		}
	}
	opts := []connect.HandlerOption{
		connect.WithInterceptors(ingress.Interceptor(policy)),
		connect.WithRequireConnectProtocolHeader(),
		connect.WithReadMaxBytes(grpcx.LegitimatePayloadBytes),
	}
	mux := http.NewServeMux()
	if conn != nil {
		bfftripmap.MountStatus(mux, conn, opts)
	}
	if flightConn := clients.Conn(bffflight.Service); flightConn != nil {
		var limiter bffflight.Limiter
		if r := h.resources.Load(); r != nil && r.Redis != nil {
			limiter = ratelimit.New(r.Redis, r.KeyPrefix)
		}
		bffflight.MountRPC(mux, flightConn, limiter, opts)
	}
	if auth := h.auth.Load(); auth != nil {
		// Account requests are tiny (a password, a token, a nickname); a small read
		// limit keeps them from being used to push bytes at usersrv.
		authOpts := append(opts[:len(opts):len(opts)], connect.WithReadMaxBytes(authReadMaxBytes))
		route, handler := bffv1connect.NewAuthServiceHandler(auth, authOpts...)
		mux.Handle(route, ingress.ConnectOnly(handler))
		route, handler = bffv1connect.NewUserServiceHandler(auth, authOpts...)
		mux.Handle(route, ingress.ConnectOnly(handler))
		var ext *bffauth.ExternalHandler
		if svc := h.authSvc.Load(); svc != nil {
			registry, err := navigation.New(h.cfg.Navigation, h.cfg.CORSAllowedOrigins, h.cfg.Auth.CookieSecure)
			if err != nil {
				return nil, err
			}
			startCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			ext, err = bffauth.NewExternalHandler(startCtx, svc, h.usersClient.Load(), h.cfg.Auth.External, h.cfg.Navigation, registry, h.cfg.ClientIPHeader)
			cancel()
			if err != nil {
				return nil, err
			}
			route, handler = bffv1connect.NewExternalAuthServiceHandler(ext, authOpts...)
			mux.Handle(route, ingress.ConnectOnly(handler))
			mux.HandleFunc("/identity/callback/google", ext.Callback)
			mux.HandleFunc("/identity/callback/github", ext.Callback)
			identityHandler := bffauth.NewIdentityHandler(h.authSvc.Load(), h.usersClient.Load(), ext)
			route, handler = bffv1connect.NewIdentityServiceHandler(identityHandler, authOpts...)
			mux.Handle(route, ingress.ConnectOnly(handler))
		}
		if r := h.resources.Load(); r != nil {
			route, handler = bffv1connect.NewAccessTokenServiceHandler(accesstoken.NewHandler(accesstoken.New(r.DB), h.accessTokenOrigins()), authOpts...)
			mux.Handle(route, ingress.ConnectOnly(handler))
			if users := h.usersClient.Load(); users != nil {
				adminHandler := useradmin.New(users, ratelimit.New(r.Redis, r.KeyPrefix), h.cfg.Admin.Limit(), h.cfg.Admin.WriteLimit())
				route, handler = bffv1connect.NewUserAdminServiceHandler(adminHandler, authOpts...)
				mux.Handle(route, ingress.ConnectOnly(handler))
			}
		}
		if conn != nil {
			bfftripmap.MountRPC(mux, conn, h.files.Load(), h.releaser(), opts)
		}
		if metroConn := clients.Conn(bffmetro.Service); metroConn != nil {
			bffmetro.MountRPC(mux, metroConn, opts)
		}
		if mailConn := clients.Conn(bffmail.Service); mailConn != nil {
			payments, err := h.mailPayments(clients)
			if err != nil {
				return nil, err
			}
			bffmail.MountRPC(mux, mailConn, h.usersClient.Load(), payments, opts)
		}
		if billingConn := clients.Conn(bffbilling.Service); billingConn != nil {
			policies := map[string]bffbilling.RefundPolicy{}
			if mailConn := clients.Conn(bffmail.Service); mailConn != nil {
				policies[bffmail.Service] = bffmail.NewSettlement(mailConn)
			}
			route, handler := bffbillingv1connect.NewBillingAdminServiceHandler(bffbilling.NewAdmin(billingConn, policies), opts...)
			mux.Handle(route, ingress.ConnectOnly(handler))
		}
		if timelineConn := clients.Conn(bfftimeline.Service); timelineConn != nil {
			route, handler := bfftimelinev1connect.NewTimelineServiceHandler(bfftimeline.NewHandler(timelineConn, h.releaser()), opts...)
			mux.Handle(route, ingress.ConnectOnly(handler))
			route, handler = bfftimelinev1connect.NewMediaServiceHandler(bfftimeline.NewMediaHandler(timelineConn, h.files.Load(), h.releaser()), opts...)
			mux.Handle(route, ingress.ConnectOnly(handler))
		}
	}
	return http.StripPrefix("/api", mux), nil
}

// mailPayments lets OzMail sell mailboxes when billing is deployed. The addresses a checkout page leads
// back to come from the navigation registry.
func (h *Handlers) mailPayments(clients *upstream.Clients) (bffmail.Payments, error) {
	conn := clients.Conn(bffbilling.Service)
	if conn == nil {
		return bffmail.Payments{}, nil
	}
	registry, err := navigation.New(h.cfg.Navigation, h.cfg.CORSAllowedOrigins, h.cfg.Auth.CookieSecure)
	if err != nil {
		return bffmail.Payments{}, fmt.Errorf("navigation: %w", err)
	}
	return bffmail.Payments{Conn: conn, ReturnURL: func(path string) (string, error) {
		target, err := registry.Resolve(navigation.AppMail, path)
		return target.URL, err
	}}, nil
}

// startSettler carries the results of payments from billing to OzMail in the background.
func (h *Handlers) startSettler(clients *upstream.Clients) {
	billingConn, mailConn, users := clients.Conn(bffbilling.Service), clients.Conn(bffmail.Service), h.usersClient.Load()
	if billingConn == nil || mailConn == nil || users == nil {
		return
	}
	settler := bffbilling.NewSettler(billingConn, users, map[string]bffbilling.Product{bffmail.Service: bffmail.NewSettlement(mailConn)})
	h.settler.Store(settler)
	ctx, cancel := context.WithCancel(context.Background())
	if old := h.stopSettler.Swap(&cancel); old != nil {
		(*old)()
	}
	go settler.Run(ctx, bffbilling.SettleInterval)
}

// startReminders mails the owners of mailboxes that end soon, whether or not anything is sold here.
func (h *Handlers) startReminders(clients *upstream.Clients) {
	conn, users := clients.Conn(bffmail.Service), h.usersClient.Load()
	if conn == nil || users == nil {
		return
	}
	reminders := bffmail.NewReminders(conn, users)
	h.reminders.Store(reminders)
	ctx, cancel := context.WithCancel(context.Background())
	if old := h.stopReminders.Swap(&cancel); old != nil {
		(*old)()
	}
	go reminders.Run(ctx, bffmail.ReminderInterval)
}

// Reminders exposes the reminder run for tests.
func (h *Handlers) Reminders() *bffmail.Reminders { return h.reminders.Load() }

// Settler exposes the delivery of payment results for tests, and StopSettler ends its background runner
// like a process that is gone.
func (h *Handlers) Settler() *bffbilling.Settler { return h.settler.Load() }

func (h *Handlers) StopSettler() {
	if stop := h.stopSettler.Swap(nil); stop != nil {
		(*stop)()
	}
}

// cleaners builds the account-deletion cleaners of the products enabled by
// auth.account_cleanup.
func (h *Handlers) cleaners(clients *upstream.Clients) []bffauth.UserDataCleaner {
	var out []bffauth.UserDataCleaner
	for _, name := range h.cfg.CleanupProducts() {
		conn := clients.Conn(name)
		if conn == nil {
			continue
		}
		switch name {
		case bfftripmap.Service:
			out = append(out, bfftripmap.NewCleaner(conn))
		case bffmetro.Service:
			out = append(out, bffmetro.NewCleaner(conn))
		case bfftimeline.Service:
			out = append(out, bfftimeline.NewCleaner(conn))
		case bffmail.Service:
			out = append(out, bffmail.NewCleaner(conn))
		case bffbilling.Service:
			out = append(out, bffbilling.NewCleaner(conn))
		case bfffilesrv.Service:
			out = append(out, bfffilesrv.NewCleaner(conn))
		}
	}
	return out
}

// mountMCP serves the metro MCP endpoint when metro is deployed and the BFF has
// its database and Redis. Every method is routed so that anything but POST gets
// a clear 405 from the handler.
// DeletionInterval is how often the background runner looks for account deletions
// that have to be continued.
const DeletionInterval = 30 * time.Second

// startDeletionRunner advances persisted account deletions in the background: a
// deletion whose browser never came back, or whose Cookie expired, still finishes.
func (h *Handlers) startDeletionRunner() {
	svc := h.authSvc.Load()
	if svc == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	if old := h.stopRunner.Swap(&cancel); old != nil {
		(*old)()
	}
	go func() {
		ticker := time.NewTicker(DeletionInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := svc.RunDeletionsOnce(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("account deletion runner", "error", err)
				}
			}
		}
	}()
}

// startFileOutbox builds the filesrv client and, when the BFF has its database, the release
// outbox with its retry runner. Media orchestration (tripmap, timeline) uses both.
func (h *Handlers) startFileOutbox(clients *upstream.Clients) {
	conn := clients.Conn(bfffilesrv.Service)
	if conn == nil {
		return
	}
	client := bfffilesrv.New(conn)
	h.files.Store(client)
	r := h.resources.Load()
	if r == nil || r.DB == nil {
		return
	}
	outbox := bfffilesrv.NewOutbox(r.DB, client)
	h.outbox.Store(outbox)
	ctx, cancel := context.WithCancel(context.Background())
	if old := h.stopOutbox.Swap(&cancel); old != nil {
		(*old)()
	}
	go outbox.Run(ctx, OutboxInterval)
	reconciler := bfffilesrv.ClaimReconciler{Files: client.Files(), Releases: outbox}
	if conn := clients.Conn(bfftripmap.Service); conn != nil {
		reconciler.Tripmap = tripmapv1.NewMediaServiceClient(conn)
	}
	if conn := clients.Conn(bfftimeline.Service); conn != nil {
		reconciler.Timeline = timelinev1.NewMediaServiceClient(conn)
	}
	go reconciler.Run(ctx)
}

// releaser is the outbox as the interface the handlers take, or nil (not a typed nil) when the BFF has none.
func (h *Handlers) releaser() bfftimeline.Releaser {
	if o := h.outbox.Load(); o != nil {
		return o
	}
	return nil
}

// FileOutbox exposes the release outbox for tests and operators.
func (h *Handlers) FileOutbox() *bfffilesrv.Outbox { return h.outbox.Load() }

func (h *Handlers) mountMCP(r *gin.Engine) {
	clients, res := h.upstreams.Load(), h.resources.Load()
	if clients == nil || res == nil {
		return
	}
	conn := clients.Conn(bffmetro.Service)
	timelineConn := clients.Conn(bfftimeline.Service)
	if conn == nil && timelineConn == nil {
		return
	}
	users := h.usersClient.Load()
	if users == nil {
		return
	}
	// The machine perimeter is its own list (mcp.*), never the browser console's (admin.*). If it cannot be
	// built the handler is mounted closed: a missing perimeter admits nobody.
	var perimeter mcp.Perimeter
	if src, err := adminguard.NewSource("mcp", h.cfg.MCP.Source()); err != nil {
		slog.Error("mcp source perimeter is invalid; every MCP request is refused", "error", err)
	} else {
		if !src.Open() {
			slog.Warn("mcp.allowed_cidrs is empty: every MCP request is refused until a machine allowlist is configured")
		}
		perimeter = src
	}
	limiter := ratelimit.New(res.Redis, res.KeyPrefix)
	if conn != nil {
		handler := bffmetro.NewMCP(conn, accesstoken.New(res.DB), users, limiter, h.cfg.MCP.RateLimit(), perimeter)
		r.Any(mcp.Path, gin.WrapH(handler))
		r.Any(mcp.Path+"/", gin.WrapH(handler))
	}
	if timelineConn != nil {
		media := bfftimeline.NewMediaHandler(timelineConn, h.files.Load(), h.releaser()).MCP()
		handler := bfftimeline.NewMCP(timelineConn, media, accesstoken.New(res.DB), users, limiter, h.cfg.MCP.RateLimit(), perimeter)
		r.Any(timelinemcp.Path, gin.WrapH(handler))
		r.Any(timelinemcp.Path+"/", gin.WrapH(handler))
	}
}

// mountMailDownloads serves attachments and .eml files of OzMail as streams (GET, browser session).
func (h *Handlers) mountMailDownloads(r *gin.Engine) {
	clients, auth := h.upstreams.Load(), h.auth.Load()
	if clients == nil || auth == nil {
		return
	}
	conn := clients.Conn(bffmail.Service)
	if conn == nil {
		return
	}
	handler := bffmail.NewDownloads(conn, auth.Authenticate, h.cfg.CORSAllowedOrigins, h.cfg.ClientIPHeader)
	cors := func(c *gin.Context) { h.gateway.Load().CORS()(c) }
	handler.Mount(r, cors)
}

// mountStripeWebhook serves Stripe's webhooks when billing is deployed.
func (h *Handlers) mountStripeWebhook(r *gin.Engine) {
	clients := h.upstreams.Load()
	if clients == nil {
		return
	}
	if conn := clients.Conn(bffbilling.Service); conn != nil {
		r.Any(bffbilling.WebhookPath, gin.WrapH(bffbilling.NewWebhook(conn)))
	}
}

func (h *Handlers) mountPublicHTTP(r *gin.Engine) {
	clients := h.upstreams.Load()
	if clients == nil {
		return
	}
	conn := clients.Conn(bfftripmap.Service)
	if conn == nil {
		return
	}
	var limiter *ratelimit.Limiter
	if res := h.resources.Load(); res != nil {
		limiter = ratelimit.New(res.Redis, res.KeyPrefix)
	}
	bfftripmap.MountPublicHTTP(r, conn, h.files.Load(), limiter, h.cfg.ClientIPHeader)
}

func (h *Handlers) Shutdown() error {
	var errs []error
	if stop := h.stopRunner.Swap(nil); stop != nil {
		(*stop)()
	}
	if stop := h.stopOutbox.Swap(nil); stop != nil {
		(*stop)()
	}
	h.StopSettler()
	if stop := h.stopReminders.Swap(nil); stop != nil {
		(*stop)()
	}
	if c := h.upstreams.Swap(nil); c != nil {
		errs = append(errs, c.Close())
	}
	if r := h.resources.Swap(nil); r != nil && r.DB != nil {
		errs = append(errs, r.DB.Close())
	}
	if len(errs) == 0 {
		return nil
	}
	return errs[0]
}

func (h *Handlers) Check(ctx context.Context) []health.Status {
	if c := h.health.Load(); c != nil {
		return c.Check(ctx)
	}
	return nil
}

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
	// Probe an isolated product only on its own endpoint: even a hung probe of it cannot
	// delay global readiness. A product that is not deployed has no health route.
	for _, name := range isolatedProducts {
		if h.cfg.Upstreams[name] == "" {
			continue
		}
		r.GET("/readyz/"+name, func(c *gin.Context) {
			var statuses []health.Status
			if checkers := h.productHealth.Load(); checkers != nil && (*checkers)[name] != nil {
				statuses = (*checkers)[name].Check(c.Request.Context())
			}
			code := http.StatusOK
			if !health.Ready(statuses) {
				code = http.StatusServiceUnavailable
			}
			c.JSON(code, gin.H{"ready": health.Ready(statuses), "dependencies": statuses})
		})
	}
	h.mountPublicHTTP(r)
	h.mountMCP(r)
	h.mountMailDownloads(r)
	h.mountStripeWebhook(r)
	h.mountFlightRelease(r)
	r.NoRoute(func(c *gin.Context) {
		gw := h.gateway.Load()
		if gw == nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		if strings.HasPrefix(c.Request.URL.Path, "/api/identity/callback/") {
			httpx.RedactSpan(c.Request, "/api/identity/callback/[redacted]")
			c.Header("Cache-Control", "no-store")
			c.Header("Referrer-Policy", "no-referrer")
			h.servePublic(gw, c)
			return
		}
		if strings.HasPrefix(c.Request.URL.Path, publicPrefix) {
			h.servePublic(gw, c)
			return
		}
		// Registered plain HTTP routes (gateway.Service.Routes), such as the tile proxy.
		if gw.Forward(c) {
			return
		}
		c.AbortWithStatus(http.StatusNotFound)
	})
}

func (h *Handlers) servePublic(gw *gateway.Gateway, c *gin.Context) {
	p := c.Request.URL.Path
	public := h.public.Load()
	if public == nil || path.Clean(p) != p {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	// The admin perimeter comes before CORS: a request from outside the allowlist, a
	// preflight included, gets no CORS grant and no hint that the procedure exists.
	// AccessTokenService has two registered surfaces (see accesstoken.Origins): the user
	// center's self-service, which needs no source rule, and the console's metro token
	// administration, which is inside the perimeter. Any other origin (a product, an
	// unregistered sibling, none) gets neither an answer nor a CORS grant, preflight included.
	accessToken := isAccessTokenPath(p)
	consoleToken := accessToken && h.accessTokenOrigins().IsConsole(c.Request.Header)
	if accessToken && !consoleToken && !h.accessTokenOrigins().IsSelfService(c.Request.Header) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	if isAdminPath(p) || consoleToken {
		if h.adminGuard.Load().Check(c.Request.Header, c.Request.RemoteAddr) != nil {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
	}
	if gw.CORS()(c); c.IsAborted() {
		return
	}
	c.Status(http.StatusOK)
	(*public).ServeHTTP(c.Writer, c.Request)
}

// accessTokenOrigins are the registered origins AccessTokenService answers.
func (h *Handlers) accessTokenOrigins() accesstoken.Origins {
	return accesstoken.Origins{
		OzID:     h.cfg.Navigation.Apps[navigation.AppOzID].Origin,
		Timeline: h.cfg.Navigation.Apps[navigation.AppTimeline].Origin,
		Console:  h.cfg.Navigation.Apps[navigation.AppAdmin].Origin,
	}
}

// AuthHandler exposes the auth handler for tests.
func (h *Handlers) AuthHandler() *bffauth.Handler {
	if a := h.auth.Load(); a != nil {
		return a
	}
	return nil
}

// CORSHeaders returns extra allowed headers for bff browser clients.
func CORSHeaders() []string {
	return gateway.BrowserHeaders()
}

// RunDeletionsOnce advances the persisted account deletions that are due, as the
// background runner does on its interval; tests and operators use it to continue
// without waiting.
func (h *Handlers) RunDeletionsOnce(ctx context.Context) (int, error) {
	svc := h.authSvc.Load()
	if svc == nil {
		return 0, nil
	}
	return svc.RunDeletionsOnce(ctx)
}
