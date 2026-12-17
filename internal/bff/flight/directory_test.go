package flight_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/bff/flight"
	"github.com/kongken/mono/internal/bff/ingress"
	"github.com/kongken/mono/internal/bff/session"
	"github.com/kongken/mono/internal/platform/rpcauth"
	bffv1 "github.com/kongken/mono/pkg/proto/bff/flight/v1"
	"github.com/kongken/mono/pkg/proto/bff/flight/v1/bffflightv1connect"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type directoryClient struct {
	flightv1.AirportDirectoryServiceClient
	info   func(context.Context) (*flightv1.GetDirectoryInfoResponse, error)
	search func(context.Context, *flightv1.SearchDirectoryAirportsRequest) (*flightv1.SearchDirectoryAirportsResponse, error)
	get    func(context.Context, *flightv1.GetDirectoryAirportRequest) (*flightv1.GetDirectoryAirportResponse, error)
}

func (d directoryClient) GetDirectoryInfo(ctx context.Context, _ *flightv1.GetDirectoryInfoRequest, _ ...grpc.CallOption) (*flightv1.GetDirectoryInfoResponse, error) {
	return d.info(ctx)
}

func (d directoryClient) SearchDirectoryAirports(ctx context.Context, in *flightv1.SearchDirectoryAirportsRequest, _ ...grpc.CallOption) (*flightv1.SearchDirectoryAirportsResponse, error) {
	return d.search(ctx, in)
}

func (d directoryClient) GetDirectoryAirport(ctx context.Context, in *flightv1.GetDirectoryAirportRequest, _ ...grpc.CallOption) (*flightv1.GetDirectoryAirportResponse, error) {
	return d.get(ctx, in)
}

func directoryServer(t *testing.T, up directoryClient) bffflightv1connect.AirportDirectoryServiceClient {
	t.Helper()
	_, h := bffflightv1connect.NewAirportDirectoryServiceHandler(flight.NewDirectory(up, nil), connect.WithInterceptors(ingress.Interceptor(ingress.Policy{
		Authenticate: func(context.Context, http.Header) (session.BrowserSession, error) {
			t.Error("directory read looked up a browser session")
			return session.BrowserSession{UserID: "u1"}, nil
		},
	})))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return bffflightv1connect.NewAirportDirectoryServiceClient(srv.Client(), srv.URL)
}

func TestDirectoryIngressIsAnonymousAndMapsEveryCondition(t *testing.T) {
	var got *flightv1.SearchDirectoryAirportsRequest
	up := directoryClient{
		search: func(ctx context.Context, in *flightv1.SearchDirectoryAirportsRequest) (*flightv1.SearchDirectoryAirportsResponse, error) {
			if call := rpcauth.CallFrom(ctx); call.UserID != "" || len(call.Roles) != 0 {
				t.Errorf("invented identity: %+v", call)
			}
			got = in
			return &flightv1.SearchDirectoryAirportsResponse{
				Airports:      []*flightv1.DirectoryAirport{{SourceId: "3", Type: "closed", Name: "Gamma Closed", IataCode: "CCC", Keywords: "dropped"}},
				TotalMatches:  7,
				NextPageToken: "next",
				Info:          &flightv1.DirectoryInfo{SnapshotId: "snap", AirportCount: 9, DefaultScopeAirportCount: 4, Sources: []*flightv1.DirectorySource{{Table: "airports", OutputSha256: "x", Rows: 9}}},
			}, nil
		},
	}
	c := directoryServer(t, up)
	req := connect.NewRequest(&bffv1.SearchDirectoryAirportsRequest{
		Scope: bffv1.DirectoryScope_DIRECTORY_SCOPE_ALL, Query: "gam", CountryCode: "ZZ", RegionCode: "ZZ-1", AirportTypes: []string{"closed"},
		Code: "CCC", CodeField: bffv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IATA, PageSize: 20, PageToken: "tok",
	})
	req.Header().Set("Cookie", "bff_session=invalid")
	req.Header().Set("Authorization", "Bearer browser-token")
	res, err := c.SearchDirectoryAirports(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	// Every condition reaches flight together: none is dropped, so the filters stay an intersection.
	if got.Scope != flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL || got.Query != "gam" || got.CountryCode != "ZZ" || got.RegionCode != "ZZ-1" ||
		len(got.AirportTypes) != 1 || got.AirportTypes[0] != "closed" || got.Code != "CCC" || got.CodeField != flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IATA ||
		got.PageSize != 20 || got.PageToken != "tok" {
		t.Fatalf("request = %v", got)
	}
	m := res.Msg
	if m.TotalMatches != 7 || m.NextPageToken != "next" || len(m.Airports) != 1 || m.Airports[0].Type != "closed" || m.Airports[0].IataCode != "CCC" ||
		m.Info.SnapshotId != "snap" || m.Info.DefaultScopeAirportCount != 4 || len(m.Info.Sources) != 1 || m.Info.Sources[0].Rows != 9 {
		t.Fatalf("response = %v", m)
	}
}

func TestDirectoryRefusesCodeFieldsBrowsersAreNotOffered(t *testing.T) {
	up := directoryClient{search: func(_ context.Context, in *flightv1.SearchDirectoryAirportsRequest) (*flightv1.SearchDirectoryAirportsResponse, error) {
		if in.CodeField == flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_UNSPECIFIED || in.CodeField == flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_IATA || in.CodeField == flightv1.DirectoryCodeField_DIRECTORY_CODE_FIELD_ICAO {
			return &flightv1.SearchDirectoryAirportsResponse{}, nil
		}
		return nil, status.Error(codes.InvalidArgument, "code_field is not a known value")
	}}
	c := directoryServer(t, up)
	// Wire value 3 is not part of the browser contract (the source ident is flight-internal): flight sees an unknown value.
	req := connect.NewRequest(&bffv1.SearchDirectoryAirportsRequest{Code: "ZAAA", CodeField: bffv1.DirectoryCodeField(3)})
	if _, err := c.SearchDirectoryAirports(context.Background(), req); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("code_field 3: %v", err)
	}
}

// FAILED_PRECONDITION means "not configured" or "stale page token" upstream; the browser contract separates them.
func TestDirectoryTellsNotConfiguredFromAnExpiredToken(t *testing.T) {
	stale := status.Error(codes.FailedPrecondition, "page_token belongs to another snapshot or query; start again without a page_token")
	for _, tc := range []struct {
		name  string
		token string
		state flightv1.DirectoryState
		infoE error
		want  connect.Code
	}{
		{"token, directory ready: expired token", "tok", flightv1.DirectoryState_DIRECTORY_STATE_READY, nil, connect.CodeAborted},
		{"token, directory no longer configured", "tok", flightv1.DirectoryState_DIRECTORY_STATE_NOT_CONFIGURED, nil, connect.CodeFailedPrecondition},
		{"no token: not configured", "", flightv1.DirectoryState_DIRECTORY_STATE_NOT_CONFIGURED, nil, connect.CodeFailedPrecondition},
		{"token, info cannot be read", "tok", 0, status.Error(codes.Unavailable, "boom"), connect.CodeUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			infoCalls := 0
			up := directoryClient{
				info: func(context.Context) (*flightv1.GetDirectoryInfoResponse, error) {
					infoCalls++
					return &flightv1.GetDirectoryInfoResponse{State: tc.state}, tc.infoE
				},
				search: func(context.Context, *flightv1.SearchDirectoryAirportsRequest) (*flightv1.SearchDirectoryAirportsResponse, error) {
					return nil, stale
				},
			}
			_, err := directoryServer(t, up).SearchDirectoryAirports(context.Background(), connect.NewRequest(&bffv1.SearchDirectoryAirportsRequest{PageToken: tc.token}))
			if connect.CodeOf(err) != tc.want {
				t.Fatalf("code = %v (%v), want %v", connect.CodeOf(err), err, tc.want)
			}
			if tc.token == "" && infoCalls != 0 {
				t.Fatal("a first-page request needs no extra state check")
			}
		})
	}
}

func TestDirectoryErrorsAreMappedAndOutagesAreMasked(t *testing.T) {
	for _, tc := range []struct {
		up   error
		want connect.Code
	}{
		{status.Error(codes.NotFound, "no airport with this source_id"), connect.CodeNotFound},
		{status.Error(codes.InvalidArgument, "source_id must be a canonical positive decimal integer"), connect.CodeInvalidArgument},
		{status.Error(codes.FailedPrecondition, "the global airport directory is not configured"), connect.CodeFailedPrecondition},
		{status.Error(codes.Unavailable, "the configured global airport directory failed verification at /secret/path"), connect.CodeUnavailable},
		{errors.New("raw failure"), connect.CodeInternal},
	} {
		up := directoryClient{get: func(context.Context, *flightv1.GetDirectoryAirportRequest) (*flightv1.GetDirectoryAirportResponse, error) {
			return nil, tc.up
		}}
		_, err := directoryServer(t, up).GetDirectoryAirport(context.Background(), connect.NewRequest(&bffv1.GetDirectoryAirportRequest{SourceId: "1"}))
		if connect.CodeOf(err) != tc.want {
			t.Fatalf("%v: %v, want %v", tc.up, err, tc.want)
		}
		if tc.want == connect.CodeUnavailable && err != nil && strings.Contains(err.Error(), "/secret/path") {
			t.Fatalf("an outage leaks the upstream message: %v", err)
		}
	}
}

func TestDirectoryInfoStatesAndDetail(t *testing.T) {
	state := flightv1.DirectoryState_DIRECTORY_STATE_NOT_CONFIGURED
	up := directoryClient{
		info: func(context.Context) (*flightv1.GetDirectoryInfoResponse, error) {
			return &flightv1.GetDirectoryInfoResponse{State: state}, nil
		},
		get: func(_ context.Context, in *flightv1.GetDirectoryAirportRequest) (*flightv1.GetDirectoryAirportResponse, error) {
			return &flightv1.GetDirectoryAirportResponse{
				Airport: &flightv1.DirectoryAirport{SourceId: in.SourceId, Type: "heliport", Name: "Delta Heliport", HomeLink: "https://example.test/h", InDefaultScope: false, CountryName: "Zedland"},
				Info:    &flightv1.DirectoryInfo{SnapshotId: "snap"},
			}, nil
		},
	}
	c := directoryServer(t, up)
	for _, tc := range []struct {
		in   flightv1.DirectoryState
		want bffv1.DirectoryState
	}{
		{flightv1.DirectoryState_DIRECTORY_STATE_NOT_CONFIGURED, bffv1.DirectoryState_DIRECTORY_STATE_NOT_CONFIGURED},
		{flightv1.DirectoryState_DIRECTORY_STATE_UNAVAILABLE, bffv1.DirectoryState_DIRECTORY_STATE_UNAVAILABLE},
		{flightv1.DirectoryState_DIRECTORY_STATE_READY, bffv1.DirectoryState_DIRECTORY_STATE_READY},
	} {
		state = tc.in
		res, err := c.GetDirectoryInfo(context.Background(), connect.NewRequest(&bffv1.GetDirectoryInfoRequest{}))
		if err != nil || res.Msg.State != tc.want {
			t.Fatalf("%v: %v %v", tc.in, res, err)
		}
	}
	res, err := c.GetDirectoryAirport(context.Background(), connect.NewRequest(&bffv1.GetDirectoryAirportRequest{SourceId: "4"}))
	if err != nil || res.Msg.Airport.SourceId != "4" || res.Msg.Airport.Type != "heliport" || res.Msg.Airport.InDefaultScope || res.Msg.Airport.CountryName != "Zedland" || res.Msg.Info.SnapshotId != "snap" {
		t.Fatalf("detail: %v %v", res, err)
	}
}
