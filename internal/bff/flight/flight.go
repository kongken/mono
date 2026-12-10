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

type Handler struct {
	client  flightv1.AirportServiceClient
	limiter Limiter
	slots   chan struct{}
}

func New(client flightv1.AirportServiceClient, limiter Limiter) *Handler {
	return &Handler{client: client, limiter: limiter, slots: make(chan struct{}, MaxConcurrent)}
}

// acquire bounds concurrent work even in a BFF without session stores. When
// Redis is configured, both methods also share the existing per-IP limiter.
func (h *Handler) acquire(ctx context.Context) (func(), error) {
	select {
	case h.slots <- struct{}{}:
	default:
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("too many airport queries"))
	}
	release := func() { <-h.slots }
	if h.limiter != nil {
		allowed, err := h.limiter.Allow(ctx, "flight:airports:"+rpcauth.CallFrom(ctx).ClientIP, RatePerMinute, time.Minute)
		if err != nil {
			release()
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("service unavailable"))
		}
		if !allowed {
			release()
			return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("too many airport queries"))
		}
	}
	return release, nil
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

func MountRPC(mux *http.ServeMux, conn *grpc.ClientConn, limiter Limiter, opts []connect.HandlerOption) {
	opts = append(opts[:len(opts):len(opts)], connect.WithReadMaxBytes(ReadMaxBytes), connect.WithSendMaxBytes(SendMaxBytes))
	route, handler := bffflightv1connect.NewAirportServiceHandler(New(flightv1.NewAirportServiceClient(conn), limiter), opts...)
	mux.Handle(route, ingress.ConnectOnly(handler))
}
