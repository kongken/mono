package airportdir_test

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/kongken/mono/internal/flight/airportdir"
	"github.com/kongken/mono/internal/flight/application"
	flightv1 "github.com/kongken/mono/pkg/proto/flight/v1"
	"google.golang.org/protobuf/proto"
)

// The scale checks need a real version directory written by the importer from the three official
// OurAirports tables (docs/flight/airport-directory.md). They are skipped when it is not given,
// so CI never needs the data and no full-size file is committed:
//
//	AIRPORTDIR_VERSION=~/data/ourairports-versions/2026-12-14-v1 \
//	  go test ./internal/flight/airportdir -run TestScaleReport -v
//	AIRPORTDIR_VERSION=... go test ./internal/flight/airportdir -run xxx -bench . -benchmem
func officialVersion(t testing.TB) string {
	t.Helper()
	dir := os.Getenv("AIRPORTDIR_VERSION")
	if dir == "" {
		t.Skip("AIRPORTDIR_VERSION is not set; skipping the official-size check")
	}
	return dir
}

func heap() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func TestScaleReport(t *testing.T) {
	dir := officialVersion(t)
	before := heap()
	start := time.Now()
	d, err := airportdir.Load(dir, 0)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	after := heap()
	t.Logf("snapshot %s", d.Info().SnapshotID)
	t.Logf("records %d, default scope %d", d.Len(), d.DefaultScopeLen())
	t.Logf("load+verify+index: %s, resident heap +%.1f MiB", elapsed, float64(after-before)/(1<<20))
	runtime.KeepAlive(d)

	svc := application.NewAirportDirectoryService(func() application.DirectoryState {
		return application.DirectoryState{Directory: d, Configured: true}
	})
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		req  *flightv1.SearchDirectoryAirportsRequest
	}{
		{"default scope, first page", &flightv1.SearchDirectoryAirportsRequest{}},
		{"default scope, max page", &flightv1.SearchDirectoryAirportsRequest{PageSize: 100}},
		{"full scope, max page", &flightv1.SearchDirectoryAirportsRequest{Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL, PageSize: 100}},
		{"IATA HKG", &flightv1.SearchDirectoryAirportsRequest{Code: "HKG"}},
		{"name/city 'tokyo'", &flightv1.SearchDirectoryAirportsRequest{Query: "tokyo"}},
		{"name/city 'tokyo', full scope", &flightv1.SearchDirectoryAirportsRequest{Query: "tokyo", Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL}},
		{"country JP", &flightv1.SearchDirectoryAirportsRequest{CountryCode: "JP"}},
		{"region US-CA, full scope", &flightv1.SearchDirectoryAirportsRequest{RegionCode: "US-CA", Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL}},
		{"no result", &flightv1.SearchDirectoryAirportsRequest{Query: "zzzzzz nothing", Scope: flightv1.DirectoryScope_DIRECTORY_SCOPE_ALL}},
	} {
		start := time.Now()
		resp, err := svc.SearchDirectoryAirports(ctx, tc.req)
		took := time.Since(start)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		t.Logf("%-32s total %5d, returned %3d, response %6d bytes, %s", tc.name, resp.GetTotalMatches(), len(resp.GetAirports()), proto.Size(resp), took)
	}
}

func BenchmarkLoad(b *testing.B) {
	dir := officialVersion(b)
	for b.Loop() {
		if _, err := airportdir.Load(dir, 0); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSearch(b *testing.B) {
	d, err := airportdir.Load(officialVersion(b), 0)
	if err != nil {
		b.Fatal(err)
	}
	all := airportdir.ScopeAll
	for _, tc := range []struct {
		name string
		q    airportdir.Query
	}{
		{"default_scope_all_records", airportdir.Query{}},
		{"full_scope_all_records", airportdir.Query{Scope: all}},
		{"text_default", airportdir.Query{Text: "international"}},
		{"text_full", airportdir.Query{Text: "tokyo", Scope: all}},
		{"text_miss_full", airportdir.Query{Text: "zzzzzz nothing", Scope: all}},
		{"code_iata", airportdir.Query{Code: "HKG"}},
		{"country", airportdir.Query{Country: "US", Scope: all}},
		{"region", airportdir.Query{Region: "US-CA", Scope: all}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				d.Search(tc.q, -1, 50)
			}
		})
	}
	b.Run("by_id", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			d.ByID("3375")
		}
	})
	b.Run("page_walk_default_scope_size_100", func(b *testing.B) {
		for b.Loop() {
			after := -1
			for {
				r := d.Search(airportdir.Query{}, after, 100)
				if !r.More {
					break
				}
				after = r.NextAfter
			}
		}
	})
}
