// Package application implements the flight gRPC services over the in-memory
// airport index.
package application

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/kongken/mono/internal/flight/catalog"
	"github.com/kongken/mono/internal/platform/health"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Result limits of ListAirports.
const (
	DefaultLimit = 50
	MaxLimit     = 100
	// MaxQueryRunes bounds the search text.
	MaxQueryRunes = 100
)

var (
	iataCode = regexp.MustCompile(`^[A-Z]{3}$`)
	icaoCode = regexp.MustCompile(`^[A-Z0-9]{3,4}$`)
)

// AirportService implements flight.v1.AirportService. It has no side effects.
type AirportService struct {
	flightv1.UnimplementedAirportServiceServer
	current func() *catalog.Index
}

// NewAirportService serves one fixed index.
func NewAirportService(index *catalog.Index) *AirportService {
	return &AirportService{current: func() *catalog.Index { return index }}
}

// NewLiveAirportService serves whichever index current returns at the time of each call, so a
// replaced snapshot is picked up atomically. While current returns nil (no valid snapshot yet)
// every call is UNAVAILABLE: there is no catalog to answer from.
func NewLiveAirportService(current func() *catalog.Index) *AirportService {
	return &AirportService{current: current}
}

var errNoCatalog = status.Error(codes.Unavailable, "airport catalog is not loaded")

func (s *AirportService) GetAirport(_ context.Context, req *flightv1.GetAirportRequest) (*flightv1.GetAirportResponse, error) {
	index := s.current()
	if index == nil {
		return nil, errNoCatalog
	}
	var (
		airport catalog.Airport
		found   bool
	)
	switch c := req.GetCode().(type) {
	case *flightv1.GetAirportRequest_IataCode:
		code := strings.ToUpper(strings.TrimSpace(c.IataCode))
		if !iataCode.MatchString(code) {
			return nil, status.Error(codes.InvalidArgument, "iata_code must be three letters")
		}
		airport, found = index.ByIATA(code)
	case *flightv1.GetAirportRequest_IcaoCode:
		code := strings.ToUpper(strings.TrimSpace(c.IcaoCode))
		if !icaoCode.MatchString(code) {
			return nil, status.Error(codes.InvalidArgument, "icao_code must be three or four letters or digits")
		}
		airport, found = index.ByICAO(code)
	default:
		return nil, status.Error(codes.InvalidArgument, "set iata_code or icao_code")
	}
	if !found {
		return nil, status.Error(codes.NotFound, "airport is not in the loaded catalog")
	}
	return &flightv1.GetAirportResponse{Airport: airportMessage(airport), Catalog: info(index)}, nil
}

func (s *AirportService) ListAirports(_ context.Context, req *flightv1.ListAirportsRequest) (*flightv1.ListAirportsResponse, error) {
	index := s.current()
	if index == nil {
		return nil, errNoCatalog
	}
	if utf8.RuneCountInString(req.GetQuery()) > MaxQueryRunes {
		return nil, status.Errorf(codes.InvalidArgument, "query is longer than %d characters", MaxQueryRunes)
	}
	limit := int(req.GetLimit())
	switch {
	case limit < 0:
		return nil, status.Error(codes.InvalidArgument, "limit must not be negative")
	case limit == 0:
		limit = DefaultLimit
	case limit > MaxLimit:
		limit = MaxLimit
	}
	matches, total := index.Search(req.GetQuery(), limit)
	out := &flightv1.ListAirportsResponse{
		Airports:     make([]*flightv1.Airport, 0, len(matches)),
		TotalMatches: int32(total),
		Truncated:    total > len(matches),
		Catalog:      info(index),
	}
	for _, a := range matches {
		out.Airports = append(out.Airports, airportMessage(a))
	}
	return out, nil
}

func airportMessage(a catalog.Airport) *flightv1.Airport {
	return &flightv1.Airport{
		SourceId: a.SourceID, IataCode: a.IATACode, IcaoCode: a.ICAOCode, Name: a.Name,
		ServiceCity: a.ServiceCity, CountryCode: a.CountryCode,
		LatitudeDeg: a.Latitude, LongitudeDeg: a.Longitude, Timezone: a.Timezone,
	}
}

func info(index *catalog.Index) *flightv1.CatalogInfo {
	c := index.Info()
	return &flightv1.CatalogInfo{
		SchemaVersion: int32(c.SchemaVersion),
		SourceName:    c.Source.Name, SourceUrl: c.Source.URL, License: c.Source.License,
		SourceVersion: c.Source.Version, SnapshotDate: c.Source.SnapshotDate, RetrievedAt: c.Source.RetrievedAt,
		InputSha256:           c.Source.InputSHA256,
		TimezoneSourceName:    c.TimezoneSource.Name,
		TimezoneSourceVersion: c.TimezoneSource.Version,
		AirportCount:          int32(index.Len()),
	}
}

// SystemService implements flight.v1.SystemService from the service's probes.
type SystemService struct {
	flightv1.UnimplementedSystemServiceServer
	check func(context.Context) []health.Status
}

func NewSystemService(check func(context.Context) []health.Status) *SystemService {
	return &SystemService{check: check}
}

func (s *SystemService) GetStatus(ctx context.Context, _ *flightv1.GetStatusRequest) (*flightv1.GetStatusResponse, error) {
	statuses := s.check(ctx)
	out := &flightv1.GetStatusResponse{Ready: health.Ready(statuses)}
	for _, st := range statuses {
		out.Dependencies = append(out.Dependencies, &flightv1.DependencyStatus{Name: st.Name, Ready: st.Ready})
	}
	return out, nil
}
