package flight

import (
	"context"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/bff/upstream"
	bffflightv1 "github.com/kongken/mono/pkg/proto/bff/flight/v1"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
)

// AirlineHandler adapts the anonymous, read-only airline lookup sample to the
// signed internal flight.v1.AirlineService. Like the airport handler it reads no
// session and assigns no identity. When flight has no airline catalog
// configured the upstream answers FAILED_PRECONDITION, which passes through
// as a distinct "not configured" answer (it is not NOT_FOUND and not an outage).
type AirlineHandler struct {
	client flightv1.AirlineServiceClient
	guard  *guard
}

// NewAirline builds the handler with its own concurrency bound; MountRPC shares
// one bound with the airport handler instead.
func NewAirline(client flightv1.AirlineServiceClient, limiter Limiter) *AirlineHandler {
	return &AirlineHandler{client: client, guard: newGuard(limiter)}
}

func (h *AirlineHandler) acquire(ctx context.Context) (func(), error) {
	return h.guard.acquire(ctx, "flight:airlines:", "too many airline queries")
}

func (h *AirlineHandler) GetAirline(ctx context.Context, req *connect.Request[bffflightv1.GetAirlineRequest]) (*connect.Response[bffflightv1.GetAirlineResponse], error) {
	release, err := h.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	in := &flightv1.GetAirlineRequest{}
	switch c := req.Msg.GetCode().(type) {
	case *bffflightv1.GetAirlineRequest_IataCode:
		in.Code = &flightv1.GetAirlineRequest_IataCode{IataCode: c.IataCode}
	case *bffflightv1.GetAirlineRequest_IcaoCode:
		in.Code = &flightv1.GetAirlineRequest_IcaoCode{IcaoCode: c.IcaoCode}
	}
	out, err := h.client.GetAirline(ctx, in)
	if err != nil {
		return nil, upstream.ToConnect(Service, err)
	}
	return connect.NewResponse(&bffflightv1.GetAirlineResponse{Airline: mapAirline(out.GetAirline()), Catalog: mapAirlineCatalog(out.GetCatalog())}), nil
}

func (h *AirlineHandler) ListAirlines(ctx context.Context, req *connect.Request[bffflightv1.ListAirlinesRequest]) (*connect.Response[bffflightv1.ListAirlinesResponse], error) {
	release, err := h.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	in, err := h.client.ListAirlines(ctx, &flightv1.ListAirlinesRequest{Query: req.Msg.GetQuery(), Limit: req.Msg.GetLimit()})
	if err != nil {
		return nil, upstream.ToConnect(Service, err)
	}
	out := &bffflightv1.ListAirlinesResponse{TotalMatches: in.GetTotalMatches(), Truncated: in.GetTruncated(), Catalog: mapAirlineCatalog(in.GetCatalog())}
	for _, a := range in.GetAirlines() {
		out.Airlines = append(out.Airlines, mapAirline(a))
	}
	return connect.NewResponse(out), nil
}

// mapAirline copies the record field by field: unset optional values (a missing
// code, no group, no evidence, no applicable date) stay unset.
func mapAirline(a *flightv1.Airline) *bffflightv1.Airline {
	if a == nil {
		return nil
	}
	out := &bffflightv1.Airline{
		WikidataId: a.GetWikidataId(), Name: a.GetName(), IataCode: a.IataCode, IcaoCode: a.IcaoCode,
		WikidataReviewedAt: a.GetWikidataReviewedAt(),
		PilotBasis:         mapClaim(a.GetPilotBasis()), OperatingModel: mapClaim(a.GetOperatingModel()),
	}
	if a.Group != nil {
		out.Group = mapClaim(a.GetGroup())
	}
	for _, h := range a.GetHubs() {
		out.Hubs = append(out.Hubs, mapClaim(h))
	}
	return out
}

func mapClaim(c *flightv1.Claim) *bffflightv1.Claim {
	if c == nil {
		return nil
	}
	out := &bffflightv1.Claim{Value: c.GetValue()}
	if e := c.Evidence; e != nil {
		out.Evidence = &bffflightv1.Evidence{Kind: e.GetKind(), SourceUrl: e.GetSourceUrl(), AsOf: e.AsOf, ReviewedAt: e.GetReviewedAt()}
	}
	return out
}

func mapAirlineCatalog(c *flightv1.AirlineCatalogInfo) *bffflightv1.AirlineCatalogInfo {
	if c == nil {
		return nil
	}
	return &bffflightv1.AirlineCatalogInfo{
		SchemaVersion: c.GetSchemaVersion(), SourceName: c.GetSourceName(), SourceUrl: c.GetSourceUrl(), License: c.GetLicense(),
		LicenseUrl: c.GetLicenseUrl(), IataProperty: c.GetIataProperty(), IcaoProperty: c.GetIcaoProperty(),
		ScopeStatus: c.GetScopeStatus(), ScopeBasis: c.GetScopeBasis(), ScopeReviewedAt: c.GetScopeReviewedAt(),
		InputSha256: c.GetInputSha256(), AirlineCount: c.GetAirlineCount(),
	}
}
