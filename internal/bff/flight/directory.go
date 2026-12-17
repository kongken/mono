package flight

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/bff/upstream"
	bffflightv1 "github.com/kongken/mono/pkg/proto/bff/flight/v1"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// DirectoryHandler adapts the anonymous, read-only global airport directory to the signed internal
// flight.v1.AirportDirectoryService. Like the airport handler it reads no session and assigns no identity.
//
// The directory is independent of the pilot catalog: when flight has no directory version configured, or the
// configured one failed verification, only these three methods say so. The airport and airline methods are
// not touched.
type DirectoryHandler struct {
	client flightv1.AirportDirectoryServiceClient
	guard  *guard
}

// NewDirectory builds the handler with its own concurrency bound; MountRPC shares one bound with the others.
func NewDirectory(client flightv1.AirportDirectoryServiceClient, limiter Limiter) *DirectoryHandler {
	return &DirectoryHandler{client: client, guard: newGuard(limiter)}
}

func (h *DirectoryHandler) acquire(ctx context.Context) (func(), error) {
	return h.guard.acquire(ctx, "flight:directory:", "too many airport directory queries")
}

func (h *DirectoryHandler) GetDirectoryInfo(ctx context.Context, _ *connect.Request[bffflightv1.GetDirectoryInfoRequest]) (*connect.Response[bffflightv1.GetDirectoryInfoResponse], error) {
	release, err := h.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	out, err := h.client.GetDirectoryInfo(ctx, &flightv1.GetDirectoryInfoRequest{})
	if err != nil {
		return nil, upstream.ToConnect(Service, err)
	}
	return connect.NewResponse(&bffflightv1.GetDirectoryInfoResponse{State: mapDirectoryState(out.GetState()), Info: mapDirectoryInfo(out.GetInfo())}), nil
}

func (h *DirectoryHandler) SearchDirectoryAirports(ctx context.Context, req *connect.Request[bffflightv1.SearchDirectoryAirportsRequest]) (*connect.Response[bffflightv1.SearchDirectoryAirportsResponse], error) {
	release, err := h.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	m := req.Msg
	in, err := h.client.SearchDirectoryAirports(ctx, &flightv1.SearchDirectoryAirportsRequest{
		Scope:        mapScope(m.GetScope()),
		Query:        m.GetQuery(),
		CountryCode:  m.GetCountryCode(),
		RegionCode:   m.GetRegionCode(),
		AirportTypes: m.GetAirportTypes(),
		Code:         m.GetCode(),
		CodeField:    mapCodeField(m.GetCodeField()),
		PageSize:     m.GetPageSize(),
		PageToken:    m.GetPageToken(),
	})
	if err != nil {
		return nil, h.searchError(ctx, m.GetPageToken() != "", err)
	}
	out := &bffflightv1.SearchDirectoryAirportsResponse{
		Airports:      make([]*bffflightv1.DirectoryAirport, 0, len(in.GetAirports())),
		TotalMatches:  in.GetTotalMatches(),
		NextPageToken: in.GetNextPageToken(),
		Info:          mapDirectoryInfo(in.GetInfo()),
	}
	for _, a := range in.GetAirports() {
		out.Airports = append(out.Airports, mapDirectoryAirport(a))
	}
	return connect.NewResponse(out), nil
}

// searchError separates the two meanings the internal service gives FAILED_PRECONDITION: the directory is not
// configured (nothing can be answered, a plain "not configured"), or the page token belongs to another snapshot or
// another query (the reader must start again from the first page). The internal answer is one code for both, so
// a request that carried a token is checked against the directory's own state instead of guessing from wording.
// The stale token is ABORTED on the browser contract; "not configured" stays FAILED_PRECONDITION.
func (h *DirectoryHandler) searchError(ctx context.Context, hadToken bool, err error) error {
	if status.Code(err) != codes.FailedPrecondition || !hadToken {
		return upstream.ToConnect(Service, err)
	}
	info, infoErr := h.client.GetDirectoryInfo(ctx, &flightv1.GetDirectoryInfoRequest{})
	if infoErr != nil {
		return upstream.ToConnect(Service, infoErr)
	}
	if info.GetState() == flightv1.DirectoryState_DIRECTORY_STATE_READY {
		return connect.NewError(connect.CodeAborted, errors.New("page_token belongs to another snapshot or query; start again from the first page without a page_token"))
	}
	return upstream.ToConnect(Service, err)
}

func (h *DirectoryHandler) GetDirectoryAirport(ctx context.Context, req *connect.Request[bffflightv1.GetDirectoryAirportRequest]) (*connect.Response[bffflightv1.GetDirectoryAirportResponse], error) {
	release, err := h.acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	out, err := h.client.GetDirectoryAirport(ctx, &flightv1.GetDirectoryAirportRequest{SourceId: req.Msg.GetSourceId()})
	if err != nil {
		return nil, upstream.ToConnect(Service, err)
	}
	return connect.NewResponse(&bffflightv1.GetDirectoryAirportResponse{Airport: mapDirectoryAirport(out.GetAirport()), Info: mapDirectoryInfo(out.GetInfo())}), nil
}

func mapDirectoryState(s flightv1.DirectoryState) bffflightv1.DirectoryState {
	switch s {
	case flightv1.DirectoryState_DIRECTORY_STATE_NOT_CONFIGURED:
		return bffflightv1.DirectoryState_DIRECTORY_STATE_NOT_CONFIGURED
	case flightv1.DirectoryState_DIRECTORY_STATE_UNAVAILABLE:
		return bffflightv1.DirectoryState_DIRECTORY_STATE_UNAVAILABLE
	case flightv1.DirectoryState_DIRECTORY_STATE_READY:
		return bffflightv1.DirectoryState_DIRECTORY_STATE_READY
	}
	return bffflightv1.DirectoryState_DIRECTORY_STATE_UNSPECIFIED
}

// mapScope and mapCodeField pass the browser's enum values on; unknown values are forwarded as unknown numbers so
// the internal service rejects them (INVALID_ARGUMENT) instead of the BFF silently widening the question.
func mapScope(s bffflightv1.DirectoryScope) flightv1.DirectoryScope {
	return flightv1.DirectoryScope(s)
}

func mapCodeField(f bffflightv1.DirectoryCodeField) flightv1.DirectoryCodeField {
	switch f {
	case bffflightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_UNSPECIFIED:
		return flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_UNSPECIFIED
	case bffflightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IATA:
		return flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IATA
	case bffflightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_ICAO:
		return flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_ICAO
	}
	// Not offered to browsers (the source ident, GPS and local codes): refused as an unknown value upstream.
	return flightv1.DirectoryCodeField(-1)
}

func mapDirectoryAirport(a *flightv1.DirectoryAirport) *bffflightv1.DirectoryAirport {
	if a == nil {
		return nil
	}
	return &bffflightv1.DirectoryAirport{
		SourceId: a.GetSourceId(), Ident: a.GetIdent(), Type: a.GetType(), Name: a.GetName(),
		LatitudeDeg: a.GetLatitudeDeg(), LongitudeDeg: a.GetLongitudeDeg(), ElevationFt: a.GetElevationFt(),
		Continent: a.GetContinent(), IsoCountry: a.GetIsoCountry(), IsoRegion: a.GetIsoRegion(), Municipality: a.GetMunicipality(),
		ScheduledService: a.GetScheduledService(), IcaoCode: a.GetIcaoCode(), IataCode: a.GetIataCode(),
		GpsCode: a.GetGpsCode(), LocalCode: a.GetLocalCode(), HomeLink: a.GetHomeLink(), WikipediaLink: a.GetWikipediaLink(),
		InDefaultScope: a.GetInDefaultScope(), CountryName: a.GetCountryName(), RegionName: a.GetRegionName(),
	}
}

func mapDirectoryInfo(i *flightv1.DirectoryInfo) *bffflightv1.DirectoryInfo {
	if i == nil {
		return nil
	}
	out := &bffflightv1.DirectoryInfo{
		Format: i.GetFormat(), SchemaVersion: i.GetSchemaVersion(), SnapshotId: i.GetSnapshotId(),
		DataDictionaryUrl: i.GetDataDictionaryUrl(), AirportCount: i.GetAirportCount(), DefaultScopeAirportCount: i.GetDefaultScopeAirportCount(),
	}
	for _, s := range i.GetSources() {
		out.Sources = append(out.Sources, &bffflightv1.DirectorySource{
			Table: s.GetTable(), Url: s.GetUrl(), License: s.GetLicense(), LicenseUrl: s.GetLicenseUrl(),
			RetrievedAt: s.GetRetrievedAt(), InputSha256: s.GetInputSha256(), Rows: s.GetRows(),
		})
	}
	return out
}
