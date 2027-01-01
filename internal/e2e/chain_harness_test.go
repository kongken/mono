// Package e2e runs the real BFF in front of the real usersrv and tripmap (and,
// on request, metro) gRPC servers over TLS or h2c.
//
// ChainHarness starts the services with isolated PostgreSQL schemas and Redis
// key prefixes (requires TRIPMAP_TEST_POSTGRES_DSN, TRIPMAP_TEST_REDIS_ADDR,
// USERSRV_TEST_POSTGRES_DSN and USERSRV_TEST_REDIS_ADDR, same as make
// test-integration). The only thing replaced is the far end of account mail: a
// local Inbox that records what a vendor would have been handed. Use
// FreshBrowser for a cookie jar + CSRF-aware Connect client against the BFF
// public URL:
//
//	h := NewChainHarness(t)
//	a := h.FreshBrowser()
//	id, err := a.Register(t.Context(), "alice", "", "Alice")
//
// Register runs the real flow: request mail, read the token out of the inbox,
// complete the registration, sign in.
//
// Later tickets add scenarios by reusing ChainHarness and Browser helpers only.
package e2e_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gin-gonic/gin"
	bffapp "github.com/kongken/mono/internal/bff/app"
	bffconfig "github.com/kongken/mono/internal/bff/config"
	bffent "github.com/kongken/mono/internal/bff/ent"
	bffsession "github.com/kongken/mono/internal/bff/ent/session"
	"github.com/kongken/mono/internal/bff/navigation"
	"github.com/kongken/mono/internal/bff/session"
	bfftestutil "github.com/kongken/mono/internal/bff/testutil"
	billingapp "github.com/kongken/mono/internal/billing/app"
	billingconfig "github.com/kongken/mono/internal/billing/config"
	billingent "github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/fakestripe"
	billingtestutil "github.com/kongken/mono/internal/billing/testutil"
	filesrvapp "github.com/kongken/mono/internal/filesrv/app"
	filesrvconfig "github.com/kongken/mono/internal/filesrv/config"
	filesrvent "github.com/kongken/mono/internal/filesrv/ent"
	filesrvfiles "github.com/kongken/mono/internal/filesrv/files"
	filesrvtestutil "github.com/kongken/mono/internal/filesrv/testutil"
	flightapp "github.com/kongken/mono/internal/flight/app"
	flightconfig "github.com/kongken/mono/internal/flight/config"
	mailapp "github.com/kongken/mono/internal/mail/app"
	mailconfig "github.com/kongken/mono/internal/mail/config"
	mailent "github.com/kongken/mono/internal/mail/ent"
	mailfake "github.com/kongken/mono/internal/mail/fakegoogle"
	mailgoogle "github.com/kongken/mono/internal/mail/google"
	mailtestutil "github.com/kongken/mono/internal/mail/testutil"
	metroapp "github.com/kongken/mono/internal/metro/app"
	metroconfig "github.com/kongken/mono/internal/metro/config"
	metroent "github.com/kongken/mono/internal/metro/ent"
	metrotestutil "github.com/kongken/mono/internal/metro/testutil"
	"github.com/kongken/mono/internal/platform/blobstore"
	"github.com/kongken/mono/internal/platform/grpcx"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/platform/servicetoken"
	"github.com/kongken/mono/internal/platform/testkit"
	tripmapapp "github.com/kongken/mono/internal/tripmap/app"
	tripmapconfig "github.com/kongken/mono/internal/tripmap/config"
	tripmapent "github.com/kongken/mono/internal/tripmap/ent"
	"github.com/kongken/mono/internal/tripmap/regions"
	"github.com/kongken/mono/internal/tripmap/testutil"
	usersrvaccount "github.com/kongken/mono/internal/usersrv/account"
	usersrvapp "github.com/kongken/mono/internal/usersrv/app"
	usersrvapplication "github.com/kongken/mono/internal/usersrv/application"
	usersrvconfig "github.com/kongken/mono/internal/usersrv/config"
	usersrvent "github.com/kongken/mono/internal/usersrv/ent"
	usersrvmailer "github.com/kongken/mono/internal/usersrv/mailer"
	usersrvoutbox "github.com/kongken/mono/internal/usersrv/outbox"
	usersrvtestutil "github.com/kongken/mono/internal/usersrv/testutil"
	"github.com/kongken/mono/pkg/proto/bff/billing/v1/bffbillingv1connect"
	"github.com/kongken/mono/pkg/proto/bff/mail/v1/bffmailv1connect"
	bffmetrov1connect "github.com/kongken/mono/pkg/proto/bff/metro/v1/bffmetrov1connect"
	bfftripmapv1 "github.com/kongken/mono/pkg/proto/bff/tripmap/v1"
	bfftripmapv1connect "github.com/kongken/mono/pkg/proto/bff/tripmap/v1/bfftripmapv1connect"
	bffv1 "github.com/kongken/mono/pkg/proto/bff/v1"
	"github.com/kongken/mono/pkg/proto/bff/v1/bffv1connect"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

// ChainHarness is a live BFF → internal gRPC (TLS or h2c) → tripmap stack with real auth and business DBs.
type ChainHarness struct {
	T *testing.T

	BFFURL  string
	BFF     *bffapp.Handlers
	Tripmap *tripmapapp.Handlers

	BFFDB     *bffent.Client
	TripmapDB *tripmapent.Client

	// Usersrv is the real account service; Accounts is its account core, for the
	// operator actions that have no browser path (granting a role).
	Usersrv   *usersrvapp.Handlers
	UsersrvDB *usersrvent.Client
	// UsersrvSQL is the connection under UsersrvDB, for row states no code path produces.
	UsersrvSQL   *sql.DB
	UsersrvRes   *usersrvapp.Resources
	Accounts     *usersrvaccount.Service
	Inbox        *Inbox
	usersrvFault *usersrvFault

	// Filesrv is the real file service; FileBlobs is its object store (in memory unless the test passed
	// another filesrvfiles.Store) and FilesDB its database.
	Filesrv   *filesrvapp.Handlers
	FilesDB   *filesrvent.Client
	FileBlobs filesrvfiles.Store

	// Flight and FlightHTTP are set only with ChainFlight.
	Flight     *flightapp.Handlers
	FlightHTTP *httptest.Server

	// Metro and MetroDB are set when the harness was built with ChainMetro.
	Metro   *metroapp.Handlers
	MetroDB *metroent.Client

	// Mail, its database and the fake Google behind it are set only with ChainMail.
	Mail     *mailapp.Handlers
	MailDB   *mailent.Client
	MailSQL  *sql.DB
	Google   *mailfake.Server
	MailHTTP *httptest.Server

	// Billing, its database and the fake Stripe behind it are set only with ChainBilling.
	Billing     *billingapp.Handlers
	BillingDB   *billingent.Client
	BillingSQL  *sql.DB
	Stripe      *fakestripe.Server
	BillingHTTP *httptest.Server
	// restartMail and restartBilling end the service, run whileDown, and start another process of it
	// on the same address and database.
	restartMail    func(whileDown func())
	restartBilling func(whileDown func())

	// bffCfg and bffRes are what BFF was built from; RestartBFF builds another one from them.
	bffCfg *bffconfig.Config
	bffRes *bffapp.Resources

	regionVersion string
	// transport is the internal gRPC transport in use: "tls" or "h2c".
	transport  string
	caFile     string
	serverName string
	signer     *servicetoken.Signer
}

// Browser is a cookie-aware Connect client for bff.v1 (CSRF + schema headers).
type Browser struct {
	t          *testing.T
	h          *ChainHarness
	HTTP       *http.Client
	Auth       bffv1connect.AuthServiceClient
	Users      bffv1connect.UserServiceClient
	Tokens     bffv1connect.AccessTokenServiceClient
	Catalog    bffmetrov1connect.CatalogServiceClient
	MetroAdmin bffmetrov1connect.AdminServiceClient
	MetroRider bffmetrov1connect.RiderServiceClient
	Mailbox    bffmailv1connect.MailboxServiceClient
	MailAdmin  bffmailv1connect.MailAdminServiceClient
	Purchases  bffmailv1connect.PurchaseServiceClient
	Billing    bffbillingv1connect.BillingAdminServiceClient
	Messages   bffmailv1connect.MessageServiceClient
	Domains    bffmailv1connect.DomainServiceClient
	Foot       bfftripmapv1connect.FootprintServiceClient
	Snap       bfftripmapv1connect.SnapshotServiceClient
	Friends    bfftripmapv1connect.FriendServiceClient
	SharedTrip bfftripmapv1connect.SharedTripServiceClient
	Itin       bfftripmapv1connect.ItineraryServiceClient
	media      bfftripmapv1connect.MediaServiceClient
	Report     bfftripmapv1connect.ReportServiceClient
	Search     bfftripmapv1connect.SearchServiceClient
	RegionSvc  bfftripmapv1connect.RegionServiceClient
	World      bfftripmapv1connect.WorldServiceClient
	APIURL     string
	Origin     string
	Region     string
}

// ChainHTTPOptions configures browser tests before Bootstrap, using the actual
// listener URL so the provider's fixed redirect URI matches the HTTP callback.
type ChainHTTPOptions struct {
	Observe   func(*http.Request, http.Header, int)
	TLS       bool
	Configure func(*bffconfig.Config, string)
	// MailOzidOrigin is the central OzID origin that account mail links to (usersrv's
	// auth.apps.ozid); the default is a reserved example name nothing resolves.
	MailOzidOrigin string
}

// ChainMetro adds the metro service (with an isolated database of its own) to the
// harness and registers it with the BFF as an optional product.
type ChainMetro struct{}

// ChainMail adds the mail service, with an isolated database and a local fake of Google.
type ChainMail struct{}

// ChainBilling adds the billing service, with an isolated database and a local fake of Stripe.
type ChainBilling struct{}

// ozmailOrigin is where OzMail is registered when mailboxes are sold.
const ozmailOrigin = "http://ozmail.localhost:5182"

// ChainFlight adds the local airport catalog, without any new backing stores.
// Empty Path uses the importer's pilot golden output.
type ChainFlight struct{ Path string }

// ChainMetroUnary adds server interceptors to metro (after authentication), for
// injecting faults.
type ChainMetroUnary []grpc.UnaryServerInterceptor

// ChainFilesrvUnary adds server interceptors to filesrv (after authentication), for injecting faults.
type ChainFilesrvUnary []grpc.UnaryServerInterceptor

// ChainTransport selects the internal gRPC transport of a harness ("tls" or
// "h2c"). Without it the harness uses TRIPMAP_TEST_GRPC_TRANSPORT, then tls, so
// the whole suite can be rerun over h2c.
type ChainTransport string

// NewChainHarness builds the full stack or skips when storage env is unset.
// Optional extras: ChainUsersrvLimits, func(*tripmapconfig.AppConfig), filesrvfiles.Store (the file service's object store),
// ChainHTTPOptions, ChainTransport, ChainFlight, []grpc.UnaryServerInterceptor.
func NewChainHarness(t *testing.T, extras ...any) *ChainHarness {
	t.Helper()
	usersrvLimit := usersrvLimits()
	var httpOptions ChainHTTPOptions
	var mutate []func(*tripmapconfig.AppConfig)
	var tripUnary []grpc.UnaryServerInterceptor
	withMetro, withMail, withBilling := false, false, false
	var flightOption *ChainFlight
	var metroUnary []grpc.UnaryServerInterceptor
	var filesUnary []grpc.UnaryServerInterceptor
	transport := os.Getenv("TRIPMAP_TEST_GRPC_TRANSPORT")
	var fileStore filesrvfiles.Store = blobstore.NewMemory()
	for _, e := range extras {
		switch v := e.(type) {
		case ChainHTTPOptions:
			httpOptions = v
		case ChainTransport:
			transport = string(v)
		case ChainFlight:
			flightOption = &v
		case ChainMetro:
			withMetro = true
		case ChainMail:
			withMail = true
		case ChainBilling:
			withBilling = true
		case ChainMetroUnary:
			metroUnary = v
		case ChainFilesrvUnary:
			filesUnary = v
		case ChainUsersrvLimits:
			usersrvLimit = usersrvapplication.Limits(v)
		case func(*tripmapconfig.AppConfig):
			mutate = append(mutate, v)
		case filesrvfiles.Store:
			if v != nil {
				fileStore = v
			}
		case []grpc.UnaryServerInterceptor:
			tripUnary = v
		default:
			t.Fatalf("NewChainHarness: unsupported option %T", e)
		}
	}
	gin.SetMode(gin.TestMode)
	idx, err := regions.Default()
	if err != nil {
		t.Fatal(err)
	}
	h := &ChainHarness{T: t, regionVersion: idx.Version()}

	ca := testkit.NewCA(t)
	keys := testkit.NewKeys(t)
	if transport == "" {
		transport = "tls"
	}
	h.transport = transport
	grpcCfg := grpcx.ServerConfig{Transport: transport, Listen: "127.0.0.1:0"}
	if transport == "tls" { // h2c needs no certificate
		tls := ca.Issue(t, "tripmap.internal")
		grpcCfg.CertFile, grpcCfg.KeyFile = tls.CertFile, tls.KeyFile
	}
	h.caFile = ca.CAFile
	h.serverName = "tripmap.internal"
	h.signer = &servicetoken.Signer{Issuer: issuer, KID: "k1", Key: keys.Private}

	tripDB, tripRedis, tripPrefix := testutil.Backing(t)
	bffDB, bffRedis, bffPrefix := bfftestutil.Backing(t)
	h.TripmapDB = tripDB
	h.BFFDB = bffDB

	tripCfg := &tripmapconfig.AppConfig{
		GRPC:         grpcCfg,
		InternalAuth: servicetoken.VerifyConfig{Issuer: issuer, Audience: audience, TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}},
	}
	for _, m := range mutate {
		m(tripCfg)
	}
	h.Tripmap = tripmapapp.New(tripCfg)
	if len(tripUnary) > 0 {
		h.Tripmap.SetGRPCTestUnaryInterceptors(tripUnary...)
	}
	h.Tripmap.SetResources(&tripmapapp.Resources{
		DB: tripDB, Redis: tripRedis, KeyPrefix: tripPrefix,
		Health: health.New(
			health.Probe{Name: "postgres", Check: func(ctx context.Context) error { _, err := tripDB.User.Query().Exist(ctx); return err }},
			health.Probe{Name: "redis", Check: func(ctx context.Context) error { return tripRedis.Ping(ctx).Err() }},
		),
	})
	if err := h.Tripmap.StartGRPC(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Tripmap.Shutdown() })

	tripHTTP := gin.New()
	h.Tripmap.Routes(tripHTTP)
	tripSrv := httptest.NewServer(tripHTTP)
	t.Cleanup(tripSrv.Close)

	// usersrv: the real account service over its own PostgreSQL schema and Redis
	// prefix. Mail is the only thing replaced; the outbox runs for real and the
	// harness delivers it on demand (DeliverMail).
	h.Inbox = &Inbox{}
	h.usersrvFault = &usersrvFault{}
	usersrvDB, usersrvSQL := usersrvtestutil.DBWithSQL(t)
	usersrvRedis, usersrvPrefix := usersrvtestutil.Redis(t)
	usersrvGRPC := grpcx.ServerConfig{Transport: transport, Listen: "127.0.0.1:0"}
	if transport == "tls" {
		tls := ca.Issue(t, "usersrv.internal")
		usersrvGRPC.CertFile, usersrvGRPC.KeyFile = tls.CertFile, tls.KeyFile
	}
	h.Usersrv = usersrvapp.New(&usersrvconfig.AppConfig{
		GRPC:         usersrvGRPC,
		InternalAuth: servicetoken.VerifyConfig{Issuer: issuer, Audience: "usersrv", TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}},
	})
	h.Usersrv.SetGRPCTestUnaryInterceptors(h.usersrvFault.interceptor())
	mailSender, err := usersrvmailer.NewWithSender(usersrvmailer.Config{Provider: "sendgrid", FromEmail: "no-reply@example.com", SendGrid: usersrvmailer.SendGridConfig{APIKey: "SG.key"}}, h.Inbox)
	if err != nil {
		t.Fatal(err)
	}
	mailOzid := "https://id.example.com"
	if httpOptions.MailOzidOrigin != "" {
		mailOzid = httpOptions.MailOzidOrigin
	}
	links, err := usersrvmailer.NewLinks(map[string]string{"ozid": mailOzid, "trip-map": "https://map.example.com", "metro": "https://metro.example.com"}, false)
	if err != nil {
		t.Fatal(err)
	}
	outboxSvc, err := usersrvoutbox.New(usersrvDB, mailKeyring(t), links, mailSender, usersrvoutbox.Settings{RegistrationTTL: 30 * time.Minute, ResetTTL: 15 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	usersrvRes, err := usersrvapp.NewResources(usersrvDB, usersrvtestutil.Hasher(t), usersrvRedis, usersrvPrefix, []byte(strings.Repeat("h", 32)), usersrvLimit,
		func(ctx context.Context) error { _, err := usersrvDB.User.Query().Exist(ctx); return err }, usersrvapp.WithMail(outboxSvc))
	if err != nil {
		t.Fatal(err)
	}
	h.Usersrv.SetResources(usersrvRes)
	h.UsersrvDB, h.UsersrvSQL, h.UsersrvRes, h.Accounts = usersrvDB, usersrvSQL, usersrvRes, usersrvRes.Accounts
	// The workers run as in production (readiness reports them); DeliverMail
	// additionally runs the outbox by hand so a scenario does not wait for a tick.
	for _, w := range usersrvRes.Workers {
		w.Start()
	}
	if err = h.Usersrv.StartGRPC(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Usersrv.Shutdown() })
	usersrvHTTP := gin.New()
	h.Usersrv.Routes(usersrvHTTP)
	usersrvSrv := httptest.NewServer(usersrvHTTP)
	t.Cleanup(usersrvSrv.Close)

	// filesrv: the real file service over its own PostgreSQL schema and an in-memory object store.
	h.FileBlobs = fileStore
	h.FilesDB = filesrvtestutil.DB(t)
	filesGRPC := grpcx.ServerConfig{Transport: transport, Listen: "127.0.0.1:0"}
	if transport == "tls" {
		tls := ca.Issue(t, "filesrv.internal")
		filesGRPC.CertFile, filesGRPC.KeyFile = tls.CertFile, tls.KeyFile
	}
	filesCfg := &filesrvconfig.AppConfig{
		GRPC:         filesGRPC,
		InternalAuth: servicetoken.VerifyConfig{Issuer: issuer, Audience: "filesrv", TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}},
	}
	filesSvcCfg, err := filesCfg.ServiceConfig()
	if err != nil {
		t.Fatal(err)
	}
	h.Filesrv = filesrvapp.New(filesCfg)
	if len(filesUnary) > 0 {
		h.Filesrv.SetGRPCTestUnaryInterceptors(filesUnary...)
	}
	h.Filesrv.SetResources(&filesrvapp.Resources{
		DB: h.FilesDB, Blobs: h.FileBlobs, Files: filesrvfiles.New(h.FilesDB, h.FileBlobs, filesSvcCfg),
		Health: health.New(
			health.Probe{Name: "postgres", Check: func(ctx context.Context) error { _, err := h.FilesDB.File.Query().Exist(ctx); return err }},
			health.Probe{Name: "s3", Check: h.FileBlobs.Check},
		),
	})
	if err = h.Filesrv.StartGRPC(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Filesrv.Shutdown() })
	filesHTTP := gin.New()
	h.Filesrv.Routes(filesHTTP)
	filesSrv := httptest.NewServer(filesHTTP)
	t.Cleanup(filesSrv.Close)

	bffCfg := &bffconfig.Config{
		Upstreams:    map[string]string{"usersrv": usersrvSrv.URL, "filesrv": filesSrv.URL, "tripmap": tripSrv.URL},
		InternalAuth: bffconfig.InternalAuth{Issuer: issuer, KID: "k1", PrivateKeyFile: keys.PrivateFile},
		GRPC: bffconfig.GRPCConfig{CAFile: ca.CAFile, Services: map[string]bffconfig.GRPCService{
			"usersrv": {Address: h.Usersrv.GRPCAddr(), ServerName: "usersrv.internal"},
			"filesrv": {Address: h.Filesrv.GRPCAddr(), ServerName: "filesrv.internal"},
			"tripmap": {Address: h.Tripmap.GRPCAddr(), ServerName: "tripmap.internal"},
		}},
		Auth: bffconfig.AuthConfig{CookieSecure: false},
	}
	if transport == "h2c" {
		bffCfg.GRPC = bffconfig.GRPCConfig{Services: map[string]bffconfig.GRPCService{
			"usersrv": {Address: h.Usersrv.GRPCAddr(), Transport: "h2c"},
			"filesrv": {Address: h.Filesrv.GRPCAddr(), Transport: "h2c"},
			"tripmap": {Address: h.Tripmap.GRPCAddr(), Transport: "h2c"},
		}}
	}
	if withMetro {
		h.MetroDB = metrotestutil.DB(t)
		metroGRPC := grpcx.ServerConfig{Transport: transport, Listen: "127.0.0.1:0"}
		if transport == "tls" {
			tls := ca.Issue(t, "metro.internal")
			metroGRPC.CertFile, metroGRPC.KeyFile = tls.CertFile, tls.KeyFile
		}
		h.Metro = metroapp.New(&metroconfig.AppConfig{
			GRPC:         metroGRPC,
			InternalAuth: servicetoken.VerifyConfig{Issuer: issuer, Audience: "metro", TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}},
		})
		h.Metro.SetResources(&metroapp.Resources{
			DB: h.MetroDB,
			Health: health.New(health.Probe{Name: "postgres", Check: func(ctx context.Context) error {
				_, err := h.MetroDB.CatalogState.Query().Exist(ctx)
				return err
			}}),
		})
		h.Metro.SetGRPCTestUnaryInterceptors(metroUnary...)
		bffCfg.Auth.AccountCleanup = []string{"tripmap", "metro", "filesrv"}
		if err := h.Metro.StartGRPC(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Metro.Shutdown() })
		metroHTTP := gin.New()
		h.Metro.Routes(metroHTTP)
		metroSrv := httptest.NewServer(metroHTTP)
		t.Cleanup(metroSrv.Close)
		bffCfg.Upstreams["metro"] = metroSrv.URL
		svc := bffconfig.GRPCService{Address: h.Metro.GRPCAddr(), ServerName: "metro.internal"}
		if transport == "h2c" {
			svc = bffconfig.GRPCService{Address: h.Metro.GRPCAddr(), Transport: "h2c"}
		}
		bffCfg.GRPC.Services["metro"] = svc
	}
	if withMail {
		h.MailDB, h.MailSQL = mailtestutil.DB(t)
		mailRedis, mailPrefix := mailtestutil.Redis(t)
		h.Google = mailfake.New(t)
		mailGRPC := grpcx.ServerConfig{Transport: transport, Listen: "127.0.0.1:0"}
		if transport == "tls" {
			cert := ca.Issue(t, "mail.internal")
			mailGRPC.CertFile, mailGRPC.KeyFile = cert.CertFile, cert.KeyFile
		}
		mailCfg := &mailconfig.AppConfig{
			GRPC: mailGRPC, KeyPrefix: mailPrefix,
			InternalAuth: servicetoken.VerifyConfig{Issuer: issuer, Audience: "mail", TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}},
			Domains:      []mailconfig.Domain{{Domain: "mail.example.test", AdminSubject: mailfake.AdminSubject, MaxAccounts: 5}},
		}
		mailRes, err := mailapp.NewResources(t.Context(), mailCfg, h.MailDB, mailRedis, h.Google.ServiceAccount(), []health.Probe{{Name: "postgres", Check: h.MailSQL.PingContext}},
			[]mailgoogle.Option{mailgoogle.WithEndpoints(h.Google.Endpoints())})
		if err != nil {
			t.Fatal(err)
		}
		h.Mail = mailapp.New(mailCfg)
		h.Mail.SetResources(mailRes)
		if err = h.Mail.StartGRPC(); err != nil {
			t.Fatal(err)
		}
		h.Mail.StartWorker()
		t.Cleanup(func() { _ = h.Mail.Shutdown() })
		h.restartMail = func(whileDown func()) {
			t.Helper()
			mailCfg.GRPC.Listen = h.Mail.GRPCAddr()
			// The database is not part of the process: the old one lets go of it without closing it.
			h.Mail.StopWorker()
			h.Mail.SetResources(&mailapp.Resources{})
			_ = h.Mail.Shutdown()
			whileDown()
			res, err := mailapp.NewResources(t.Context(), mailCfg, h.MailDB, mailRedis, h.Google.ServiceAccount(), []health.Probe{{Name: "postgres", Check: h.MailSQL.PingContext}},
				[]mailgoogle.Option{mailgoogle.WithEndpoints(h.Google.Endpoints())})
			if err != nil {
				t.Fatal(err)
			}
			next := mailapp.New(mailCfg)
			next.SetResources(res)
			if err = next.StartGRPC(); err != nil {
				t.Fatal(err)
			}
			next.StartWorker()
			h.Mail = next
		}
		router := gin.New()
		h.Mail.Routes(router)
		h.MailHTTP = httptest.NewServer(router)
		t.Cleanup(h.MailHTTP.Close)
		bffCfg.Upstreams["mail"] = h.MailHTTP.URL
		svc := bffconfig.GRPCService{Address: h.Mail.GRPCAddr(), ServerName: "mail.internal"}
		if transport == "h2c" {
			svc = bffconfig.GRPCService{Address: h.Mail.GRPCAddr(), Transport: "h2c"}
		}
		bffCfg.GRPC.Services["mail"] = svc
	}
	if withBilling {
		h.BillingDB, h.BillingSQL = billingtestutil.DB(t)
		h.Stripe = fakestripe.New(t)
		billingGRPC := grpcx.ServerConfig{Transport: transport, Listen: "127.0.0.1:0"}
		if transport == "tls" {
			cert := ca.Issue(t, "billing.internal")
			billingGRPC.CertFile, billingGRPC.KeyFile = cert.CertFile, cert.KeyFile
		}
		billingRes, err := billingapp.NewResources(h.BillingDB, h.Stripe.Credentials(), []health.Probe{{Name: "postgres", Check: h.BillingSQL.PingContext}}, h.Stripe.Options())
		if err != nil {
			t.Fatal(err)
		}
		billingCfg := &billingconfig.AppConfig{
			GRPC:         billingGRPC,
			InternalAuth: servicetoken.VerifyConfig{Issuer: issuer, Audience: "billing", TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}},
		}
		h.Billing = billingapp.New(billingCfg)
		h.Billing.SetResources(billingRes)
		if err = h.Billing.StartGRPC(); err != nil {
			t.Fatal(err)
		}
		h.Billing.StartWorker()
		t.Cleanup(func() { _ = h.Billing.Shutdown() })
		h.restartBilling = func(whileDown func()) {
			t.Helper()
			billingCfg.GRPC.Listen = h.Billing.GRPCAddr()
			h.Billing.StopWorker()
			h.Billing.SetResources(&billingapp.Resources{})
			_ = h.Billing.Shutdown()
			whileDown()
			res, err := billingapp.NewResources(h.BillingDB, h.Stripe.Credentials(), []health.Probe{{Name: "postgres", Check: h.BillingSQL.PingContext}}, h.Stripe.Options())
			if err != nil {
				t.Fatal(err)
			}
			next := billingapp.New(billingCfg)
			next.SetResources(res)
			if err = next.StartGRPC(); err != nil {
				t.Fatal(err)
			}
			next.StartWorker()
			h.Billing = next
		}
		router := gin.New()
		h.Billing.Routes(router)
		h.BillingHTTP = httptest.NewServer(router)
		t.Cleanup(h.BillingHTTP.Close)
		bffCfg.Upstreams["billing"] = h.BillingHTTP.URL
		svc := bffconfig.GRPCService{Address: h.Billing.GRPCAddr(), ServerName: "billing.internal"}
		if transport == "h2c" {
			svc = bffconfig.GRPCService{Address: h.Billing.GRPCAddr(), Transport: "h2c"}
		}
		bffCfg.GRPC.Services["billing"] = svc
	}
	if flightOption != nil {
		flightGRPC := grpcx.ServerConfig{Transport: transport, Listen: "127.0.0.1:0"}
		if transport == "tls" {
			cert := ca.Issue(t, "flight.internal")
			flightGRPC.CertFile, flightGRPC.KeyFile = cert.CertFile, cert.KeyFile
		}
		catalogPath := flightOption.Path
		if catalogPath == "" {
			catalogPath = "../flight/catalog/testdata/pilot.golden.json"
		}
		h.Flight = flightapp.New(&flightconfig.AppConfig{
			Catalog: flightconfig.CatalogConfig{Path: catalogPath}, GRPC: flightGRPC,
			InternalAuth: servicetoken.VerifyConfig{Issuer: issuer, Audience: "flight", TrustedKeys: []servicetoken.TrustedKey{{KID: "k1", PublicKeyFile: keys.PublicFile}}},
		})
		if err := h.Flight.Bootstrap(context.Background()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = h.Flight.Shutdown() })
		router := gin.New()
		h.Flight.Routes(router)
		h.FlightHTTP = httptest.NewServer(router)
		t.Cleanup(h.FlightHTTP.Close)
		bffCfg.Upstreams["flight"] = h.FlightHTTP.URL
		svc := bffconfig.GRPCService{Address: h.Flight.GRPCAddr(), ServerName: "flight.internal"}
		if transport == "h2c" {
			svc = bffconfig.GRPCService{Address: h.Flight.GRPCAddr(), Transport: "h2c"}
		}
		bffCfg.GRPC.Services["flight"] = svc
	}
	bffRouter := gin.New()
	bffSrv := httptest.NewUnstartedServer(bffRouter)
	scheme := "http"
	if httpOptions.TLS {
		scheme = "https"
	}
	baseURL := fmt.Sprintf("%s://localhost:%d", scheme, bffSrv.Listener.Addr().(*net.TCPAddr).Port)
	if httpOptions.Configure != nil {
		httpOptions.Configure(bffCfg, baseURL)
	}
	if !bffCfg.Navigation.Enabled() {
		// A BFF that serves accounts does not start without the user center's registered origin (there is no
		// unrestricted mode). The harness's browser speaks from the BFF's own origin, so that is the origin
		// registered for tests that are not about the registry; one that configures its own keeps it.
		bffCfg.Navigation = navigation.Config{APIOrigin: baseURL, Apps: map[string]navigation.App{navigation.AppOzID: {Origin: baseURL}}}
		bffCfg.CORSAllowedOrigins = append(bffCfg.CORSAllowedOrigins, baseURL)
	}
	if withMail && withBilling {
		// A checkout page leads back to OzMail, so it has to be registered.
		apps := maps.Clone(bffCfg.Navigation.Apps)
		apps[navigation.AppMail] = navigation.App{Origin: ozmailOrigin, Paths: []string{"/purchases/*"}}
		bffCfg.Navigation.Apps = apps
		bffCfg.CORSAllowedOrigins = append(bffCfg.CORSAllowedOrigins, ozmailOrigin)
	}
	h.BFF = bffapp.New(bffCfg)
	h.bffCfg = bffCfg
	h.bffRes = &bffapp.Resources{DB: bffDB, Redis: bffRedis, KeyPrefix: bffPrefix}
	h.BFF.SetResources(h.bffRes)
	if err := h.BFF.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.BFF.Shutdown() })

	if httpOptions.Observe != nil {
		bffRouter.Use(func(c *gin.Context) { c.Next(); httpOptions.Observe(c.Request, c.Writer.Header(), c.Writer.Status()) })
	}
	h.BFF.Routes(bffRouter)
	if httpOptions.TLS {
		bffSrv.StartTLS()
	} else {
		bffSrv.Start()
	}
	t.Cleanup(bffSrv.Close)
	h.BFFURL = baseURL
	return h
}

// RestartBFF builds another BFF over the same persisted state (database, Redis), as a
// restarted process would: new upstream connections, no in-memory state, and the
// configuration of the moment, which `mutate` may change on a copy (the products enabled,
// the upstreams). Its HTTP routes are not served; it is for the background deletion runner
// and for checking what a restart with a changed configuration does. The database client
// is shared, so closing either BFF at the end of the test is the only close that matters.
func (h *ChainHarness) RestartBFF(mutate func(*bffconfig.Config)) *bffapp.Handlers {
	h.T.Helper()
	cfg := *h.bffCfg
	cfg.Upstreams = maps.Clone(h.bffCfg.Upstreams)
	cfg.GRPC.Services = maps.Clone(h.bffCfg.GRPC.Services)
	cfg.Auth.AccountCleanup = slices.Clone(h.bffCfg.Auth.AccountCleanup)
	if mutate != nil {
		mutate(&cfg)
	}
	next := bffapp.New(&cfg)
	res := *h.bffRes
	next.SetResources(&res)
	if err := next.Bootstrap(); err != nil {
		h.T.Fatal(err)
	}
	h.T.Cleanup(func() { _ = next.Shutdown() })
	return next
}

func (h *ChainHarness) DirectTripmapGRPC() *grpc.ClientConn {
	h.T.Helper()
	if h.transport == "h2c" {
		conn, err := grpc.NewClient(h.Tripmap.GRPCAddr(), grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			h.T.Fatal(err)
		}
		h.T.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	pem, err := os.ReadFile(h.caFile)
	if err != nil {
		h.T.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	conn, err := grpc.NewClient(h.Tripmap.GRPCAddr(), grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		RootCAs: pool, ServerName: h.serverName, MinVersion: tls.VersionTLS13,
	})))
	if err != nil {
		h.T.Fatal(err)
	}
	h.T.Cleanup(func() { _ = conn.Close() })
	return conn
}

// DirectMetroGRPC dials metro's gRPC port, bypassing the BFF, with the BFF's
// credential interceptor so a test decides exactly what the credential carries.
func (h *ChainHarness) DirectMetroGRPC() *grpc.ClientConn {
	h.T.Helper()
	creds := insecure.NewCredentials()
	if h.transport != "h2c" {
		pem, err := os.ReadFile(h.caFile)
		if err != nil {
			h.T.Fatal(err)
		}
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(pem)
		creds = credentials.NewTLS(&tls.Config{RootCAs: pool, ServerName: "metro.internal", MinVersion: tls.VersionTLS13})
	}
	conn, err := grpc.NewClient(h.Metro.GRPCAddr(), grpc.WithTransportCredentials(creds),
		grpc.WithUnaryInterceptor(rpcauth.UnaryClientInterceptor(h.signer, "metro")))
	if err != nil {
		h.T.Fatal(err)
	}
	h.T.Cleanup(func() { _ = conn.Close() })
	return conn
}

// consoleOrigin makes the management clients (metro catalogue administration and the management
// tokens) speak as the unified console does: they are only answered for its exact Origin, whatever
// the test-wide browser Origin is. A test about the perimeter itself builds its own client.
var consoleOrigin = connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		req.Header().Set("Origin", adminOrigin)
		return next(ctx, req)
	}
}))

// accountOrigin makes the account clients (AuthService and UserService) speak as the user center does.
// The BFF takes the account procedures from the registered OzID origin only (the final source rule),
// except Me, the CSRF token, navigation and sign-out, which every registered application keeps. A test
// that leaves the browser's Origin at the harness default is a test about the account, not about who
// may call it, so its calls go out with the OzID origin of the harness's registry (when it has one);
// a test that sets b.Origin itself (a product, an unregistered sibling) speaks as that and meets the rule.
func (h *ChainHarness) accountOrigin(b *Browser) connect.Option {
	open := map[string]bool{
		bffv1connect.AuthServiceMeProcedure: true, bffv1connect.AuthServiceIssueCSRFTokenProcedure: true,
		bffv1connect.AuthServiceResolveNavigationProcedure: true, bffv1connect.AuthServiceLogoutProcedure: true,
	}
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if o := h.bffCfg.Navigation.Apps["ozid"].Origin; o != "" && b.Origin == h.BFFURL && (req.Header().Get("Origin") == "" || req.Header().Get("Origin") == h.BFFURL) && !open[req.Spec().Procedure] {
				req.Header().Set("Origin", o)
			}
			return next(ctx, req)
		}
	}))
}

// FreshBrowser returns a new isolated cookie jar for another user/session.
func (h *ChainHarness) FreshBrowser() *Browser {
	h.T.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		h.T.Fatal(err)
	}
	hc := &http.Client{Jar: jar}
	api := h.BFFURL + "/api"
	b := new(Browser) // the account clients look at its Origin when a call goes out
	*b = Browser{
		t: h.T, h: h, HTTP: hc, APIURL: api, Origin: h.BFFURL, Region: h.regionVersion,
		Auth:       bffv1connect.NewAuthServiceClient(hc, api, h.accountOrigin(b)),
		Users:      bffv1connect.NewUserServiceClient(hc, api, h.accountOrigin(b)),
		Tokens:     bffv1connect.NewAccessTokenServiceClient(hc, api, consoleOrigin),
		Catalog:    bffmetrov1connect.NewCatalogServiceClient(hc, api),
		MetroAdmin: bffmetrov1connect.NewAdminServiceClient(hc, api, consoleOrigin),
		MetroRider: bffmetrov1connect.NewRiderServiceClient(hc, api),
		Mailbox:    bffmailv1connect.NewMailboxServiceClient(hc, api),
		Domains:    bffmailv1connect.NewDomainServiceClient(hc, api),
		Messages:   bffmailv1connect.NewMessageServiceClient(hc, api),
		MailAdmin:  bffmailv1connect.NewMailAdminServiceClient(hc, api, consoleOrigin),
		Purchases:  bffmailv1connect.NewPurchaseServiceClient(hc, api),
		Billing:    bffbillingv1connect.NewBillingAdminServiceClient(hc, api, consoleOrigin),
		Foot:       bfftripmapv1connect.NewFootprintServiceClient(hc, api),
		Snap:       bfftripmapv1connect.NewSnapshotServiceClient(hc, api),
		Friends:    bfftripmapv1connect.NewFriendServiceClient(hc, api),
		SharedTrip: bfftripmapv1connect.NewSharedTripServiceClient(hc, api),
		Itin:       bfftripmapv1connect.NewItineraryServiceClient(hc, api),
		media:      bfftripmapv1connect.NewMediaServiceClient(hc, api),
		Report:     bfftripmapv1connect.NewReportServiceClient(hc, api),
		Search:     bfftripmapv1connect.NewSearchServiceClient(hc, api),
		RegionSvc:  bfftripmapv1connect.NewRegionServiceClient(hc, api),
		World:      bfftripmapv1connect.NewWorldServiceClient(hc, api),
	}
	return b
}

func (b *Browser) Media() bfftripmapv1connect.MediaServiceClient { return b.media }

func (b *Browser) GetRegionIndex(ctx context.Context) (*bfftripmapv1.GetRegionIndexResponse, error) {
	req := connect.NewRequest(&bfftripmapv1.GetRegionIndexRequest{})
	b.withTripmapHeaders(req)
	res, err := b.RegionSvc.GetRegionIndex(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) PreviewRegionUpgrade(ctx context.Context) (*bfftripmapv1.PreviewRegionUpgradeResponse, error) {
	req := connect.NewRequest(&bfftripmapv1.PreviewRegionUpgradeRequest{})
	b.withTripmapHeaders(req)
	res, err := b.RegionSvc.PreviewRegionUpgrade(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) ApplyRegionUpgrade(ctx context.Context, version string, baseRevision int64, mutationID string) (*bfftripmapv1.ApplyRegionUpgradeResponse, error) {
	csrf := b.refreshCSRF(ctx)
	req := connect.NewRequest(&bfftripmapv1.ApplyRegionUpgradeRequest{
		Version: version, BaseRevision: baseRevision, MutationId: mutationID,
	})
	b.writeHeaders(req, csrf, b.Origin)
	res, err := b.RegionSvc.ApplyRegionUpgrade(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) Itinerary() bfftripmapv1connect.ItineraryServiceClient { return b.Itin }

func (b *Browser) GetCollaborationOverview(ctx context.Context) (*bfftripmapv1.GetCollaborationOverviewResponse, error) {
	req := connect.NewRequest(&bfftripmapv1.GetCollaborationOverviewRequest{})
	b.withTripmapHeaders(req)
	res, err := b.Friends.GetCollaborationOverview(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) GetFriendFootprints(ctx context.Context, friendUserID string) (*bfftripmapv1.GetFriendFootprintsResponse, error) {
	req := connect.NewRequest(&bfftripmapv1.GetFriendFootprintsRequest{FriendUserId: friendUserID})
	b.withTripmapHeaders(req)
	res, err := b.Friends.GetFriendFootprints(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) ListItineraries(ctx context.Context) (*bfftripmapv1.ListItinerariesResponse, error) {
	req := connect.NewRequest(&bfftripmapv1.ListItinerariesRequest{})
	b.withTripmapHeaders(req)
	res, err := b.Itin.ListItineraries(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) GetItinerary(ctx context.Context, id string) (*bfftripmapv1.GetItineraryResponse, error) {
	req := connect.NewRequest(&bfftripmapv1.GetItineraryRequest{Id: id})
	b.withTripmapHeaders(req)
	res, err := b.Itin.GetItinerary(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) SaveItinerary(ctx context.Context, msg *bfftripmapv1.SaveItineraryRequest) (*bfftripmapv1.SaveItineraryResponse, error) {
	csrf := b.refreshCSRF(ctx)
	req := connect.NewRequest(msg)
	b.writeHeaders(req, csrf, b.Origin)
	res, err := b.Itin.SaveItinerary(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) DeleteItinerary(ctx context.Context, msg *bfftripmapv1.DeleteItineraryRequest) (*bfftripmapv1.DeleteItineraryResponse, error) {
	csrf := b.refreshCSRF(ctx)
	req := connect.NewRequest(msg)
	b.writeHeaders(req, csrf, b.Origin)
	res, err := b.Itin.DeleteItinerary(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// GetWorld reads the signed-in user's world document.
func (b *Browser) GetWorld(ctx context.Context) (*bfftripmapv1.GetWorldResponse, error) {
	req := connect.NewRequest(&bfftripmapv1.GetWorldRequest{})
	b.withTripmapHeaders(req)
	res, err := b.World.GetWorld(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// ReplaceWorld sends one ReplaceWorld with a fresh CSRF token and the page's Origin.
func (b *Browser) ReplaceWorld(ctx context.Context, msg *bfftripmapv1.ReplaceWorldRequest) (*bfftripmapv1.ReplaceWorldResponse, error) {
	req := connect.NewRequest(msg)
	b.writeHeaders(req, b.refreshCSRF(ctx), b.Origin)
	res, err := b.World.ReplaceWorld(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// Write adds the CSRF token and Origin a state-changing browser call carries.
func (b *Browser) Write(ctx context.Context, req connect.AnyRequest) {
	b.writeHeaders(req, b.refreshCSRF(ctx), b.Origin)
}

func (b *Browser) withTripmapHeaders(req connect.AnyRequest) {
	req.Header().Set("X-Tripmap-Schema", "2")
	req.Header().Set("X-Tripmap-Regions", b.Region)
}

func (b *Browser) refreshCSRF(ctx context.Context) string {
	res, err := b.Auth.IssueCSRFToken(ctx, connect.NewRequest(&bffv1.IssueCSRFTokenRequest{}))
	if err != nil {
		b.t.Fatal(err)
	}
	return res.Msg.GetToken()
}

func (b *Browser) writeHeaders(req connect.AnyRequest, csrf string, origin string) {
	b.withTripmapHeaders(req)
	if csrf != "" {
		req.Header().Set(session.CSRFHeader, csrf)
	}
	if origin != "" {
		req.Header().Set("Origin", origin)
	}
}

// RequestRegistration asks for the verification mail of email.
func (b *Browser) RequestRegistration(ctx context.Context, email, appID string) (*bffv1.RequestRegistrationResponse, error) {
	req := connect.NewRequest(&bffv1.RequestRegistrationRequest{Email: email, AppId: appID})
	b.Write(ctx, req)
	res, err := b.Auth.RequestRegistration(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// CompleteRegistration submits the token from the verification mail.
func (b *Browser) CompleteRegistration(ctx context.Context, token, password, display string) error {
	req := connect.NewRequest(&bffv1.CompleteRegistrationRequest{Token: token, Password: password, DisplayName: display})
	b.Write(ctx, req)
	_, err := b.Auth.CompleteRegistration(ctx, req)
	return err
}

// LoginWithEmail signs in with an address and password.
func (b *Browser) LoginWithEmail(ctx context.Context, email, password string) (*bffv1.LoginWithEmailResponse, error) {
	req := connect.NewRequest(&bffv1.LoginWithEmailRequest{Email: email, Password: password})
	b.Write(ctx, req)
	res, err := b.Auth.LoginWithEmail(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// register runs the real registration of subject and returns its user ID after
// the account exists; it does not sign in.
func (b *Browser) register(ctx context.Context, h *ChainHarness, subject, display string) error {
	email := emailFor(subject)
	if _, err := b.RequestRegistration(ctx, email, ""); err != nil {
		return err
	}
	h.DeliverMail()
	if len(h.Inbox.To(email)) == 0 {
		return fmt.Errorf("no verification mail for %s", email)
	}
	return b.CompleteRegistration(ctx, h.Inbox.TokenIn(b.t, email), E2EPassword, display)
}

// Register registers the account of subject (a label, or an address) through the
// real flow (request, mail, verify) and signs in. The unused legacy password
// argument is kept for existing business fixtures; every account's password is
// E2EPassword.
func (b *Browser) Register(ctx context.Context, subject, _, display string) (string, error) {
	if err := b.register(ctx, b.h, subject, display); err != nil {
		return "", err
	}
	if _, err := b.LoginWithEmail(ctx, emailFor(subject), E2EPassword); err != nil {
		return "", err
	}
	b.touchTripmap(ctx)
	me, err := b.Me(ctx)
	if err != nil {
		return "", err
	}
	return me.Id, nil
}

// Login signs in as the account of subject.
func (b *Browser) Login(ctx context.Context, subject, _ string, _ string) error {
	if _, err := b.LoginWithEmail(ctx, emailFor(subject), E2EPassword); err != nil {
		return err
	}
	b.touchTripmap(ctx)
	return nil
}

// touchTripmap makes the first signed-in tripmap call, as a product page does when
// it loads. tripmap's display projection of the account is made on demand by that
// call, so business fixtures that seed tripmap rows for a user need it to have
// happened. A failure (tripmap paused, usersrv down) is the test's business, not
// the sign-in's.
func (b *Browser) touchTripmap(ctx context.Context) {
	req := connect.NewRequest(&bfftripmapv1.GetFootprintsRequest{})
	b.withTripmapHeaders(req)
	_, _ = b.Foot.GetFootprints(ctx, req)
}

// LoginWithRoles registers the account of subject, has the operator grant it the
// given roles (only roles usersrv knows are granted) and signs in, so the session
// starts at the version that includes them.
func (b *Browser) LoginWithRoles(ctx context.Context, subject string, roles ...string) error {
	if err := b.register(ctx, b.h, subject, subject); err != nil {
		return err
	}
	id, err := b.h.Accounts.ResolveEmail(ctx, emailFor(subject))
	if err != nil {
		return err
	}
	for _, role := range roles {
		if role != "metro-admin" && role != "ozid-admin" && role != "mail-admin" && role != "billing-admin" {
			continue
		}
		if _, err := b.h.Accounts.GrantRole(ctx, usersrvaccount.Operator{Name: "e2e", Reason: "test"}, id, role); err != nil {
			return err
		}
	}
	return b.Login(ctx, subject, "", "")
}

// Reauthenticate re-checks the password on the current session.
func (b *Browser) Reauthenticate(ctx context.Context, password string) error {
	req := connect.NewRequest(&bffv1.ReauthenticateRequest{Password: password})
	b.Write(ctx, req)
	_, err := b.Auth.Reauthenticate(ctx, req)
	return err
}

// ChangePassword changes the password of the signed-in account.
func (b *Browser) ChangePassword(ctx context.Context, current, next string) error {
	req := connect.NewRequest(&bffv1.ChangePasswordRequest{CurrentPassword: current, NewPassword: next})
	b.Write(ctx, req)
	_, err := b.Auth.ChangePassword(ctx, req)
	return err
}

// UpdateMyProfile replaces the nickname and avatar.
func (b *Browser) UpdateMyProfile(ctx context.Context, display, avatar string) (*bffv1.User, error) {
	req := connect.NewRequest(&bffv1.UpdateMyProfileRequest{DisplayName: display, AvatarUrl: avatar})
	b.Write(ctx, req)
	res, err := b.Users.UpdateMyProfile(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg.GetUser(), nil
}

// RequestPasswordReset asks for the reset mail of email.
func (b *Browser) RequestPasswordReset(ctx context.Context, email, appID string) (*bffv1.RequestPasswordResetResponse, error) {
	req := connect.NewRequest(&bffv1.RequestPasswordResetRequest{Email: email, AppId: appID})
	b.Write(ctx, req)
	res, err := b.Auth.RequestPasswordReset(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// ResetPassword submits the token of the reset mail with a new password.
func (b *Browser) ResetPassword(ctx context.Context, token, next string) error {
	req := connect.NewRequest(&bffv1.ResetPasswordRequest{Token: token, NewPassword: next})
	b.Write(ctx, req)
	_, err := b.Auth.ResetPassword(ctx, req)
	return err
}

// MeFull returns the whole Me response.
func (b *Browser) MeFull(ctx context.Context) (*bffv1.MeResponse, error) {
	req := connect.NewRequest(&bffv1.MeRequest{})
	b.withTripmapHeaders(req)
	res, err := b.Auth.Me(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

// GetAccountDeletion reads the deletion the session cookie started.
func (b *Browser) GetAccountDeletion(ctx context.Context) (*bffv1.AccountDeletion, error) {
	req := connect.NewRequest(&bffv1.GetAccountDeletionRequest{})
	if b.Origin != "" {
		req.Header().Set("Origin", b.Origin) // a browser's cross-origin POST always carries it
	}
	res, err := b.Auth.GetAccountDeletion(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg.GetDeletion(), nil
}

// RetryAccountDeletion continues the deletion the session cookie started.
func (b *Browser) RetryAccountDeletion(ctx context.Context) (*bffv1.AccountDeletion, error) {
	req := connect.NewRequest(&bffv1.RetryAccountDeletionRequest{})
	b.Write(ctx, req)
	res, err := b.Auth.RetryAccountDeletion(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg.GetDeletion(), nil
}

// SetSessionCookie puts a session token into the jar, as a browser that kept an
// old Cookie would send it.
func (b *Browser) SetSessionCookie(token string) {
	u, _ := url.Parse(b.Origin)
	b.HTTP.Jar.SetCookies(u, []*http.Cookie{{Name: session.CookieName, Value: token, Path: "/"}})
}

func (b *Browser) Logout(ctx context.Context) error {
	csrf := b.refreshCSRF(ctx)
	req := connect.NewRequest(&bffv1.LogoutRequest{})
	b.writeHeaders(req, csrf, b.Origin)
	_, err := b.Auth.Logout(ctx, req)
	return err
}

func (b *Browser) Me(ctx context.Context) (*bffv1.User, error) {
	req := connect.NewRequest(&bffv1.MeRequest{})
	b.withTripmapHeaders(req)
	res, err := b.Auth.Me(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg.GetUser(), nil
}

func (b *Browser) GetFootprints(ctx context.Context) (*bfftripmapv1.GetFootprintsResponse, error) {
	req := connect.NewRequest(&bfftripmapv1.GetFootprintsRequest{})
	b.withTripmapHeaders(req)
	res, err := b.Foot.GetFootprints(ctx, req)
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}

func (b *Browser) SessionCookie() string {
	u, err := url.Parse(b.Origin)
	if err != nil {
		return ""
	}
	for _, c := range b.HTTP.Jar.Cookies(u) {
		if c.Name == session.CookieName {
			return c.Value
		}
	}
	return ""
}

// operator is the identity the harness acts under for the controlled account
// operations that have no browser path.
var operator = usersrvaccount.Operator{Name: "e2e", Reason: "test"}

// ageSession makes the password check of b's current session d old, as if the
// user had signed in that long ago.
func (h *ChainHarness) ageSession(b *Browser, d time.Duration) {
	h.T.Helper()
	n, err := h.BFFDB.Session.Update().Where(bffsession.TokenHash(session.HashToken(b.SessionCookie()))).
		SetAuthenticatedAt(time.Now().UTC().Add(-d)).Save(context.Background())
	if err != nil || n != 1 {
		h.T.Fatalf("age session: %d %v", n, err)
	}
}

// Status reads the anonymous tripmap status through the BFF.
func (b *Browser) Status(ctx context.Context) (*bfftripmapv1.GetStatusResponse, error) {
	res, err := bfftripmapv1connect.NewStatusServiceClient(b.HTTP, b.APIURL).GetStatus(ctx, connect.NewRequest(&bfftripmapv1.GetStatusRequest{}))
	if err != nil {
		return nil, err
	}
	return res.Msg, nil
}
