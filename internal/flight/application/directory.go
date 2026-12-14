package application

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"unicode/utf8"

	"github.com/kongken/mono/internal/flight/airportdir"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Limits of SearchDirectoryAirports.
const (
	DirectoryDefaultPageSize = 50
	DirectoryMaxPageSize     = 100
	maxDirectoryTypes        = 10
	maxDirectoryCodeLen      = 20
	maxPageTokenLen          = 256
)

var (
	countryCodeRE = regexp.MustCompile(`^[A-Za-z]{2}$`)
	regionCodeRE  = regexp.MustCompile(`^[A-Za-z0-9]{1,8}(-[A-Za-z0-9]{1,8}){1,2}$`)
	typeNameRE    = regexp.MustCompile(`^[A-Za-z_]{1,32}$`)
	codeRE        = regexp.MustCompile(`^[A-Za-z0-9-]{1,20}$`)
)

// DirectoryState is what the service currently has for the global directory.
type DirectoryState struct {
	// Directory is non-nil only when the configured version passed verification.
	Directory *airportdir.Directory
	// Configured is false when no version path is set.
	Configured bool
}

// AirportDirectoryService implements flight.v1.AirportDirectoryService. It is read-only and
// separate from AirportService: its state never changes the pilot catalog's answers.
type AirportDirectoryService struct {
	flightv1.UnimplementedAirportDirectoryServiceServer
	state func() DirectoryState
}

// NewAirportDirectoryService answers from whatever state returns at the time of each call.
func NewAirportDirectoryService(state func() DirectoryState) *AirportDirectoryService {
	return &AirportDirectoryService{state: state}
}

func (s *AirportDirectoryService) ready() (*airportdir.Directory, error) {
	st := s.state()
	switch {
	case st.Directory != nil:
		return st.Directory, nil
	case !st.Configured:
		return nil, status.Error(codes.FailedPrecondition, "the global airport directory is not configured")
	default:
		return nil, status.Error(codes.Unavailable, "the configured global airport directory failed verification and is not served")
	}
}

func (s *AirportDirectoryService) GetDirectoryInfo(context.Context, *flightv1.GetDirectoryInfoRequest) (*flightv1.GetDirectoryInfoResponse, error) {
	st := s.state()
	switch {
	case st.Directory != nil:
		return &flightv1.GetDirectoryInfoResponse{State: flightv1.DirectoryState_DIRECTORY_STATE_READY, Info: directoryInfo(st.Directory)}, nil
	case !st.Configured:
		return &flightv1.GetDirectoryInfoResponse{State: flightv1.DirectoryState_DIRECTORY_STATE_NOT_CONFIGURED}, nil
	default:
		return &flightv1.GetDirectoryInfoResponse{State: flightv1.DirectoryState_DIRECTORY_STATE_UNAVAILABLE}, nil
	}
}

func (s *AirportDirectoryService) SearchDirectoryAirports(_ context.Context, req *flightv1.SearchDirectoryAirportsRequest) (*flightv1.SearchDirectoryAirportsResponse, error) {
	q, limit, err := directoryQuery(req)
	if err != nil {
		return nil, err
	}
	token := req.GetPageToken()
	if len(token) > maxPageTokenLen {
		return nil, status.Error(codes.InvalidArgument, "page_token is malformed")
	}
	d, err := s.ready()
	if err != nil {
		return nil, err
	}
	after := -1
	if token != "" {
		after, err = d.ParsePageToken(q, token)
		switch {
		case errors.Is(err, airportdir.ErrBadToken):
			return nil, status.Error(codes.InvalidArgument, "page_token is malformed")
		case err != nil:
			return nil, status.Error(codes.FailedPrecondition, "page_token belongs to another snapshot or query; start again without a page_token")
		}
	}
	res := d.Search(q, after, limit)
	out := &flightv1.SearchDirectoryAirportsResponse{
		Airports:     make([]*flightv1.DirectoryAirport, 0, len(res.Matches)),
		TotalMatches: int32(res.Total),
		Info:         directoryInfo(d),
	}
	for _, m := range res.Matches {
		out.Airports = append(out.Airports, directoryAirport(m))
	}
	if res.More {
		out.NextPageToken = d.PageToken(q, res.NextAfter)
	}
	return out, nil
}

func (s *AirportDirectoryService) GetDirectoryAirport(_ context.Context, req *flightv1.GetDirectoryAirportRequest) (*flightv1.GetDirectoryAirportResponse, error) {
	id := req.GetSourceId()
	if n, err := strconv.ParseUint(id, 10, 64); err != nil || n == 0 || strconv.FormatUint(n, 10) != id {
		return nil, status.Error(codes.InvalidArgument, "source_id must be a canonical positive decimal integer")
	}
	d, err := s.ready()
	if err != nil {
		return nil, err
	}
	m, ok := d.ByID(id)
	if !ok {
		return nil, status.Error(codes.NotFound, "no airport with this source_id in the loaded directory")
	}
	return &flightv1.GetDirectoryAirportResponse{Airport: directoryAirport(m), Info: directoryInfo(d)}, nil
}

func directoryQuery(req *flightv1.SearchDirectoryAirportsRequest) (airportdir.Query, int, error) {
	bad := func(msg string) (airportdir.Query, int, error) {
		return airportdir.Query{}, 0, status.Error(codes.InvalidArgument, msg)
	}
	var q airportdir.Query
	switch req.GetScope() {
	case flightv1.DirectoryScope_DIRECTORY_SCOPE_UNSPECIFIED, flightv1.DirectoryScope_DIRECTORY_SCOPE_PASSENGER:
		q.Scope = airportdir.ScopePassenger
	case flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL:
		q.Scope = airportdir.ScopeAll
	default:
		return bad("scope is not a known value")
	}
	if utf8.RuneCountInString(req.GetQuery()) > MaxQueryRunes {
		return bad("query is longer than 100 characters")
	}
	q.Text = req.GetQuery()
	if c := req.GetCountryCode(); c != "" {
		if !countryCodeRE.MatchString(c) {
			return bad("country_code must be two letters")
		}
		q.Country = c
	}
	if r := req.GetRegionCode(); r != "" {
		if !regionCodeRE.MatchString(r) {
			return bad("region_code must look like US-CA")
		}
		q.Region = r
	}
	if len(req.GetAirportTypes()) > maxDirectoryTypes {
		return bad("at most 10 airport_types")
	}
	for _, t := range req.GetAirportTypes() {
		if !typeNameRE.MatchString(t) {
			return bad("airport_types entries must be source type names such as large_airport")
		}
	}
	q.Types = req.GetAirportTypes()
	if c := req.GetCode(); c != "" {
		if len(c) > maxDirectoryCodeLen || !codeRE.MatchString(c) {
			return bad("code must be at most 20 letters, digits or hyphens")
		}
		q.Code = c
	}
	switch req.GetCodeField() {
	case flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_UNSPECIFIED:
		q.CodeField = airportdir.CodeAny
	case flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IATA:
		q.CodeField = airportdir.CodeIATA
	case flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_ICAO:
		q.CodeField = airportdir.CodeICAO
	case flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IDENT:
		q.CodeField = airportdir.CodeIdent
	case flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_GPS:
		q.CodeField = airportdir.CodeGPS
	case flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_LOCAL:
		q.CodeField = airportdir.CodeLocal
	default:
		return bad("code_field is not a known value")
	}
	if q.CodeField != airportdir.CodeAny && q.Code == "" {
		return bad("code_field needs a code")
	}
	limit := int(req.GetPageSize())
	switch {
	case limit < 0:
		return bad("page_size must not be negative")
	case limit == 0:
		limit = DirectoryDefaultPageSize
	case limit > DirectoryMaxPageSize:
		limit = DirectoryMaxPageSize
	}
	return q.Normalize(), limit, nil
}

func directoryAirport(m airportdir.Match) *flightv1.DirectoryAirport {
	a := m.Airport
	return &flightv1.DirectoryAirport{
		SourceId: a.ID, Ident: a.Ident, Type: a.Type, Name: a.Name,
		LatitudeDeg: a.LatitudeDeg, LongitudeDeg: a.LongitudeDeg, ElevationFt: a.ElevationFt,
		Continent: a.Continent, IsoCountry: a.ISOCountry, IsoRegion: a.ISORegion, Municipality: a.Municipality,
		ScheduledService: a.ScheduledService, IcaoCode: a.ICAOCode, IataCode: a.IATACode,
		GpsCode: a.GPSCode, LocalCode: a.LocalCode, HomeLink: a.HomeLink,
		WikipediaLink: a.WikipediaLink, Keywords: a.Keywords,
		InDefaultScope: m.InDefaultScope, CountryName: m.CountryName, RegionName: m.RegionName,
	}
}

func directoryInfo(d *airportdir.Directory) *flightv1.DirectoryInfo {
	i := d.Info()
	out := &flightv1.DirectoryInfo{
		Format: i.Format, SchemaVersion: int32(i.SchemaVersion), SnapshotId: i.SnapshotID,
		DataDictionaryUrl: i.DataDictionary, AirportCount: int32(d.Len()), DefaultScopeAirportCount: int32(d.DefaultScopeLen()),
	}
	for _, s := range i.Sources {
		out.Sources = append(out.Sources, &flightv1.DirectorySource{
			Table: s.Table, Url: s.URL, License: s.License, LicenseUrl: s.LicenseURL, RetrievedAt: s.RetrievedAt,
			InputSha256: s.InputSHA256, OutputSha256: s.OutputSHA256, Rows: int32(s.Rows),
		})
	}
	return out
}
