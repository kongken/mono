// Package flight adapts the public airport catalog to signed internal gRPC.
// It has no session dependency and never assigns a user identity.
package flight

import (
	"context"
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/bff/ingress"
	"github.com/kongken/mono/internal/bff/upstream"
	"github.com/kongken/mono/internal/platform/rpcauth"
	bffflightv1 "github.com/kongken/mono/pkg/proto/bff/flight/v1"
	"github.com/kongken/mono/pkg/proto/bff/flight/v1/bffflightv1connect"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc"
)

const Service = "flight"

const (
	ReadMaxBytes  = 4 << 10
	SendMaxBytes  = 256 << 10
	MaxConcurrent = 16
	RatePerMinute = 120
)

type Limiter interface {
	Allow(context.Context, string, int64, time.Duration) (bool, error)
}

// guard bounds the anonymous catalog queries of one BFF instance: a fixed number
// of concurrent calls, shared by the airport and airline services, and (with
// Redis configured) a per-client-IP budget per service.
type guard struct {
	limiter Limiter
	slots   chan struct{}
}

func newGuard(limiter Limiter) *guard {
	return &guard{limiter: limiter, slots: make(chan struct{}, MaxConcurrent)}
}

// acquire bounds concurrent work even in a BFF without session stores. When
// Redis is configured, the methods of one service also share the existing per-IP
// limiter under rateKey.
func (g *guard) acquire(ctx context.Context, rateKey, overloaded string) (func(), error) {
	select {
	case g.slots <- struct{}{}:
	default:
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New(overloaded))
	}
	release := func() { <-g.slots }
	if g.limiter != nil {
		allowed, err := g.limiter.Allow(ctx, rateKey+rpcauth.CallFrom(ctx).ClientIP, RatePerMinute, time.Minute)
		if err != nil {
			release()
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("service unavailable"))
		}
		if !allowed {
			release()
			return nil, connect.NewError(connect.CodeResourceExhausted, errors.New(overloaded))
		}
	}
	return release, nil
}

type Handler struct {
	client flightv1.AirportServiceClient
	guard  *guard
}

func New(client flightv1.AirportServiceClient, limiter Limiter) *Handler {
	return &Handler{client: client, guard: newGuard(limiter)}
}

func (h *Handler) acquire(ctx context.Context) (func(), error) {
	return h.guard.acquire(ctx, "flight:airports:", "too many airport queries")
}

func (h *Handler) GetAirport(ctx context.Context, req *connect.Request[bffflightv1.GetAirportRequest]) (*connect.Response[bffflightv1.GetAirportResponse], error) {
	release, err := h.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	in := &flightv1.GetAirportRequest{}
	switch c := req.Msg.GetCode().(type) {
	case *bffflightv1.GetAirportRequest_IataCode:
		in.Code = &flightv1.GetAirportRequest_IataCode{IataCode: c.IataCode}
	case *bffflightv1.GetAirportRequest_IcaoCode:
		in.Code = &flightv1.GetAirportRequest_IcaoCode{IcaoCode: c.IcaoCode}
	}
	out, err := h.client.GetAirport(ctx, in)
	if err != nil {
		return nil, upstream.ToConnect(Service, err)
	}
	return connect.NewResponse(&bffflightv1.GetAirportResponse{Airport: mapAirport(out.GetAirport()), Catalog: mapCatalog(out.GetCatalog())}), nil
}

func (h *Handler) ListAirports(ctx context.Context, req *connect.Request[bffflightv1.ListAirportsRequest]) (*connect.Response[bffflightv1.ListAirportsResponse], error) {
	release, err := h.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	in, err := h.client.ListAirports(ctx, &flightv1.ListAirportsRequest{Query: req.Msg.GetQuery(), Limit: req.Msg.GetLimit()})
	if err != nil {
		return nil, upstream.ToConnect(Service, err)
	}
	out := &bffflightv1.ListAirportsResponse{TotalMatches: in.GetTotalMatches(), Truncated: in.GetTruncated(), Catalog: mapCatalog(in.GetCatalog())}
	for _, a := range in.GetAirports() {
		out.Airports = append(out.Airports, mapAirport(a))
	}
	return connect.NewResponse(out), nil
}

func mapAirport(a *flightv1.Airport) *bffflightv1.Airport {
	if a == nil {
		return nil
	}
	return &bffflightv1.Airport{
		SourceId: a.GetSourceId(), IataCode: a.GetIataCode(), IcaoCode: a.GetIcaoCode(), Name: a.GetName(),
		ServiceCity: a.GetServiceCity(), CountryCode: a.GetCountryCode(), LatitudeDeg: a.GetLatitudeDeg(),
		LongitudeDeg: a.GetLongitudeDeg(), Timezone: a.GetTimezone(),
	}
}

func mapCatalog(c *flightv1.CatalogInfo) *bffflightv1.CatalogInfo {
	if c == nil {
		return nil
	}
	return &bffflightv1.CatalogInfo{
		SchemaVersion: c.GetSchemaVersion(), SourceName: c.GetSourceName(), SourceUrl: c.GetSourceUrl(), License: c.GetLicense(),
		SourceVersion: c.SourceVersion, SnapshotDate: c.SnapshotDate, RetrievedAt: c.RetrievedAt,
		InputSha256: c.GetInputSha256(), TimezoneSourceName: c.GetTimezoneSourceName(),
		TimezoneSourceVersion: c.GetTimezoneSourceVersion(), AirportCount: c.GetAirportCount(),
	}
}

// MountRPC mounts the anonymous airport service, the optional-content airline
// service and the optional global airport directory on the same guard: one
// concurrency bound for all of them.
func MountRPC(mux *http.ServeMux, conn *grpc.ClientConn, limiter Limiter, opts []connect.HandlerOption) {
	opts = append(opts[:len(opts):len(opts)], connect.WithReadMaxBytes(ReadMaxBytes), connect.WithSendMaxBytes(SendMaxBytes))
	g := newGuard(limiter)
	route, handler := bffflightv1connect.NewAirportServiceHandler(&Handler{client: flightv1.NewAirportServiceClient(conn), guard: g}, opts...)
	mux.Handle(route, ingress.ConnectOnly(handler))
	route, handler = bffflightv1connect.NewAirlineServiceHandler(&AirlineHandler{client: flightv1.NewAirlineServiceClient(conn), guard: g}, opts...)
	mux.Handle(route, ingress.ConnectOnly(handler))
	route, handler = bffflightv1connect.NewAirportDirectoryServiceHandler(&DirectoryHandler{client: flightv1.NewAirportDirectoryServiceClient(conn), guard: g}, opts...)
	mux.Handle(route, ingress.ConnectOnly(handler))
}
