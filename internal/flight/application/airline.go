package application

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/kongken/mono/internal/flight/airlines"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	// An airline IATA designator is two letters or digits with at least one letter.
	airlineIATACode = regexp.MustCompile(`^[A-Z0-9]{2}$`)
	airlineICAOCode = regexp.MustCompile(`^[A-Z]{3}$`)
	hasLetter       = regexp.MustCompile(`[A-Z]`)
)

// AirlineService implements flight.v1.AirlineService over the optional airline
// seed. Without a seed (index == nil) every method is FAILED_PRECONDITION, so
// "not configured" is told apart from "not found" and from an outage. It has no
// side effects.
type AirlineService struct {
	flightv1.UnimplementedAirlineServiceServer
	index *airlines.Index
}

// NewAirlineService wraps an index; nil means no airline catalog is configured.
func NewAirlineService(index *airlines.Index) *AirlineService { return &AirlineService{index: index} }

var errNotConfigured = status.Error(codes.FailedPrecondition, "airline catalog is not configured")

func (s *AirlineService) GetAirline(_ context.Context, req *flightv1.GetAirlineRequest) (*flightv1.GetAirlineResponse, error) {
	var (
		airline airlines.Airline
		found   bool
	)
	switch c := req.GetCode().(type) {
	case *flightv1.GetAirlineRequest_IataCode:
		code := strings.ToUpper(strings.TrimSpace(c.IataCode))
		if !airlineIATACode.MatchString(code) || !hasLetter.MatchString(code) {
			return nil, status.Error(codes.InvalidArgument, "iata_code must be two letters or digits with at least one letter")
		}
		if s.index == nil {
			return nil, errNotConfigured
		}
		airline, found = s.index.ByIATA(code)
	case *flightv1.GetAirlineRequest_IcaoCode:
		code := strings.ToUpper(strings.TrimSpace(c.IcaoCode))
		if !airlineICAOCode.MatchString(code) {
			return nil, status.Error(codes.InvalidArgument, "icao_code must be three letters")
		}
		if s.index == nil {
			return nil, errNotConfigured
		}
		airline, found = s.index.ByICAO(code)
	default:
		return nil, status.Error(codes.InvalidArgument, "set iata_code or icao_code")
	}
	if !found {
		return nil, status.Error(codes.NotFound, "airline is not in the loaded catalog")
	}
	return &flightv1.GetAirlineResponse{Airline: airlineMessage(airline), Catalog: s.info()}, nil
}

func (s *AirlineService) ListAirlines(_ context.Context, req *flightv1.ListAirlinesRequest) (*flightv1.ListAirlinesResponse, error) {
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
	if s.index == nil {
		return nil, errNotConfigured
	}
	matches, total := s.index.Search(req.GetQuery(), limit)
	out := &flightv1.ListAirlinesResponse{
		Airlines:     make([]*flightv1.Airline, 0, len(matches)),
		TotalMatches: int32(total),
		Truncated:    total > len(matches),
		Catalog:      s.info(),
	}
	for _, a := range matches {
		out.Airlines = append(out.Airlines, airlineMessage(a))
	}
	return out, nil
}

func airlineMessage(a airlines.Airline) *flightv1.Airline {
	out := &flightv1.Airline{
		WikidataId: a.WikidataID, Name: a.Name, IataCode: a.IATACode, IcaoCode: a.ICAOCode,
		WikidataReviewedAt: a.WikidataReviewedAt,
		PilotBasis:         claimMessage(a.PilotBasis), OperatingModel: claimMessage(a.OperatingModel),
		Hubs: make([]*flightv1.Claim, 0, len(a.Hubs)),
	}
	if a.Group != nil {
		out.Group = claimMessage(*a.Group)
	}
	for _, h := range a.Hubs {
		out.Hubs = append(out.Hubs, claimMessage(h))
	}
	return out
}

func claimMessage(c airlines.Claim) *flightv1.Claim {
	out := &flightv1.Claim{Value: c.Value}
	if e := c.Evidence; e != nil {
		out.Evidence = &flightv1.Evidence{Kind: e.Kind, SourceUrl: e.SourceURL, AsOf: e.AsOf, ReviewedAt: e.ReviewedAt}
	}
	return out
}

func (s *AirlineService) info() *flightv1.AirlineCatalogInfo {
	c := s.index.Info()
	return &flightv1.AirlineCatalogInfo{
		SchemaVersion: int32(c.SchemaVersion),
		SourceName:    c.Source.Name, SourceUrl: c.Source.URL, License: c.Source.License, LicenseUrl: c.Source.LicenseURL,
		IataProperty: c.Source.IATAProperty, IcaoProperty: c.Source.ICAOProperty,
		ScopeStatus: c.Scope.Status, ScopeBasis: c.Scope.Basis, ScopeReviewedAt: c.Scope.ReviewedAt,
		InputSha256: s.index.SHA256(), AirlineCount: int32(s.index.Len()),
	}
}
