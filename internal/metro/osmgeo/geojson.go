package osmgeo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"

	"github.com/paulmach/osm"
)

// Feature kinds and property names of the city GeoJSON. The front end joins the
// geometry to the catalog by line_code; a station names every line that calls at
// it.
const (
	KindLine    = "line"
	KindStation = "station"

	PropKind      = "kind"
	PropLineCode  = "line_code"
	PropLineCodes = "line_codes"
	PropName      = "name"
	PropStationID = "station_id"
)

// StationMergeM is how close two stations with the same name must be to be one
// station. A station's stops for opposite directions, or for several lines, sit
// a few tens of metres apart; two different stations with one name are far
// apart.
const StationMergeM = 150.0

type feature struct {
	Type       string         `json:"type"`
	Properties map[string]any `json:"properties"`
	Geometry   geometry       `json:"geometry"`
}

type geometry struct {
	Type        string `json:"type"`
	Coordinates any    `json:"coordinates"`
}

type featureCollection struct {
	Type     string    `json:"type"`
	Features []feature `json:"features"`
}

// stationAccumulator merges station observations by name and position.
type stationAccumulator struct {
	items []*stationItem
	index map[string][]int
}

type stationItem struct {
	Name  string
	Point coordinate
	Lines map[string]bool
	// IDs are the OpenStreetMap stop node IDs merged into this station, sorted.
	// They let a later package be joined to an earlier one without a name.
	IDs []int64
}

func newStationAccumulator() *stationAccumulator {
	return &stationAccumulator{index: map[string][]int{}}
}

// add records one observation. The same name within StationMergeM joins an
// existing station; otherwise it starts a new one.
func (a *stationAccumulator) add(name string, point coordinate, lineCode string, id int64) {
	for _, i := range a.index[name] {
		item := a.items[i]
		if distanceM(item.Point, point) <= StationMergeM {
			item.Lines[lineCode] = true
			if id != 0 && !slices.Contains(item.IDs, id) {
				item.IDs = append(item.IDs, id)
				slices.Sort(item.IDs)
			}
			return
		}
	}
	item := &stationItem{Name: name, Point: point, Lines: map[string]bool{lineCode: true}}
	if id != 0 {
		item.IDs = []int64{id}
	}
	a.index[name] = append(a.index[name], len(a.items))
	a.items = append(a.items, item)
}

// sorted returns the stations by name, then by position, so the document is
// stable.
func (a *stationAccumulator) sorted() []*stationItem {
	out := slices.Clone(a.items)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		if out[i].Point.Lon != out[j].Point.Lon {
			return out[i].Point.Lon < out[j].Point.Lon
		}
		return out[i].Point.Lat < out[j].Point.Lat
	})
	return out
}

// stationID is a stable identifier for a station: the smallest OpenStreetMap
// stop node merged into it, or 0 when it was mapped as a platform way only.
func stationID(item *stationItem) int64 {
	if len(item.IDs) == 0 {
		return 0
	}
	return item.IDs[0]
}

// addStations records the stations of one line from the given node members and
// returns how many distinct names it added. A member whose node is missing from
// the extracts, has no name, or is named after a platform number contributes no
// station and is reported.
func addStations(line *resolvedLine, members []osm.Member, nodes map[osm.NodeID]nodePoint, stations *stationAccumulator, inLine map[string]bool, d *Diagnostics) int {
	added := 0
	for _, member := range members {
		point, ok := nodes[osm.NodeID(member.Ref)]
		if !ok {
			continue
		}
		name, usable := stationName(point.Name)
		if !usable {
			if point.Name != "" {
				d.WarnFor(line.bound.City, line.bound.Code, CodePlatformDesignator,
					"%s node %d is named %q, which is a platform designator", roleKind(member.Role), member.Ref, point.Name)
			} else {
				d.WarnFor(line.bound.City, line.bound.Code, CodeUnnamedStation,
					"%s node %d has no name", roleKind(member.Role), member.Ref)
			}
			continue
		}
		stations.add(name, coordinate{Lon: point.Lon, Lat: point.Lat}, line.bound.Code, int64(member.Ref))
		if !inLine[name] {
			inLine[name] = true
			added++
		}
	}
	return added
}

// addPlatformWayStations is the last fallback: a route that names neither a stop
// nor a platform node may still carry platform ways, whose own name is the station
// name and whose middle is the station position. A way whose name is a platform
// designator, or that no extract provides, contributes nothing.
func addPlatformWayStations(line *resolvedLine, ways []osm.WayID, byID map[osm.WayID]*osm.Way, nodes map[osm.NodeID]nodePoint, stations *stationAccumulator, inLine map[string]bool, d *Diagnostics) {
	for _, id := range ways {
		w, ok := byID[id]
		if !ok {
			continue
		}
		name, usable := stationName(w.Tags.Find("name"))
		if !usable {
			continue
		}
		point, ok := wayCenter(w, nodes)
		if !ok {
			continue
		}
		stations.add(name, point, line.bound.Code, 0)
		inLine[name] = true
	}
}

// buildCity writes one city's FeatureCollection and the numbers the manifest and
// report record about it.
func buildCity(slug string, lines []*resolvedLine, ways map[osm.WayID]*osm.Way, nodes map[osm.NodeID]nodePoint, d *Diagnostics) (cityOutput, CityReport, error) {
	stations := newStationAccumulator()
	cityBox := bbox{}
	var features []feature
	stats := CityReport{City: slug}
	for _, line := range lines {
		lineBox := bbox{}
		lineFeature := feature{
			Type: "Feature",
			Properties: map[string]any{
				PropKind:     KindLine,
				PropLineCode: line.bound.Code,
			},
		}
		var segments [][][]float64
		closedWays := 0
		seenWay := map[osm.WayID]bool{}
		stationsInLine := map[string]bool{}
		stopCount := 0
		// The stations of one line are read in two passes. A route's stop members
		// are the stops it calls at and are preferred; platform members are only
		// used when the route has no usable stop at all, because a platform is a
		// boarding position that may be unnamed or named after its number. A
		// station can also be a platform way; its name comes from the way's own
		// name tag and its position from the middle of the platform.
		var stopMembers, platformMembers []osm.Member
		var platformWays []osm.WayID
		for _, rel := range line.routes {
			for _, member := range rel.Members {
				switch member.Type {
				case osm.TypeWay:
					if roleKind(member.Role) != "" {
						// A platform way: its name is a station name, not track.
						platformWays = append(platformWays, osm.WayID(member.Ref))
						continue
					}
					wayID := osm.WayID(member.Ref)
					if seenWay[wayID] {
						continue
					}
					seenWay[wayID] = true
					w, ok := ways[wayID]
					if !ok {
						d.WarnFor(line.bound.City, line.bound.Code, CodeWayWithoutGeometry,
							"route %d refers to way %d, which no extract provides", rel.ID, wayID)
						continue
					}
					points := wayGeometry(w, nodes)
					if len(points) < 2 {
						continue
					}
					if closedWay(w) {
						closedWays++
					}
					seg := make([][]float64, 0, len(points))
					for _, p := range points {
						lon, lat := roundCoordinate(p.Lon), roundCoordinate(p.Lat)
						seg = append(seg, []float64{lon, lat})
						lineBox.add(coordinate{Lon: lon, Lat: lat})
					}
					segments = append(segments, seg)
				case osm.TypeNode:
					switch roleKind(member.Role) {
					case roleStop:
						stopMembers = append(stopMembers, member)
					case rolePlatform:
						platformMembers = append(platformMembers, member)
					}
				}
			}
		}
		// The stop members first; platform members only fill in when the route
		// names no usable stop.
		stopCount = len(stopMembers) + len(platformMembers)
		named := addStations(line, stopMembers, nodes, stations, stationsInLine, d)
		if named == 0 && len(platformMembers) > 0 {
			named = addStations(line, platformMembers, nodes, stations, stationsInLine, d)
		}
		if named == 0 && len(platformWays) > 0 {
			addPlatformWayStations(line, platformWays, ways, nodes, stations, stationsInLine, d)
		}
		if len(segments) == 0 {
			d.ErrorFor(line.bound.City, line.bound.Code, CodeLineWithoutGeometry,
				"none of its route relations has a way with coordinates in the extracts")
			continue
		}
		slices.SortFunc(segments, func(a, b [][]float64) int {
			return compareSegments(a, b)
		})
		lineFeature.Geometry = geometry{Type: "MultiLineString", Coordinates: segments}
		features = append(features, lineFeature)
		cityBox.addBBox(lineBox)

		lineStat := LineReport{
			Code:     line.bound.Code,
			Mode:     line.bound.Mode,
			Routes:   len(line.routes),
			Segments: len(segments),
			Stations: len(stationsInLine),
			Stops:    stopCount,
			Catalog:  line.bound.Stations,
			BBox:     lineBox.array(),
			Status:   line.bound.Status,
		}
		lineStat.ClosedWays = closedWays
		if len(line.skipped) > 0 {
			lineStat.Skipped = slices.Clone(line.skipped)
		}
		stats.Lines = append(stats.Lines, lineStat)
		if lineStat.Stations == 0 {
			d.ErrorFor(line.bound.City, line.bound.Code, CodeLineWithoutStations,
				"no station could be named from its route relations")
		} else if lineStat.Stations != line.bound.Stations {
			d.WarnFor(line.bound.City, line.bound.Code, CodeStationCountDiffers,
				"%d station(s) extracted, the catalog has %d", lineStat.Stations, line.bound.Stations)
		}
	}

	// Stations come after the lines, sorted, so a reader can stream the document
	// and draw the track before the points on it.
	for _, item := range stations.sorted() {
		codes := make([]string, 0, len(item.Lines))
		for code := range item.Lines {
			codes = append(codes, code)
		}
		slices.Sort(codes)
		lon, lat := roundCoordinate(item.Point.Lon), roundCoordinate(item.Point.Lat)
		props := map[string]any{
			PropKind:      KindStation,
			PropName:      item.Name,
			PropLineCodes: codes,
		}
		if id := stationID(item); id != 0 {
			props[PropStationID] = id
		}
		features = append(features, feature{
			Type:       "Feature",
			Properties: props,
			Geometry:   geometry{Type: "Point", Coordinates: []float64{lon, lat}},
		})
		cityBox.add(coordinate{Lon: lon, Lat: lat})
	}

	if len(features) == 0 {
		d.Errorf(CodeCityWithoutLines, "city %q has no drawable line", slug)
	}
	doc := featureCollection{Type: "FeatureCollection", Features: features}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return cityOutput{}, CityReport{}, fmt.Errorf("encode %s: %w", slug, err)
	}
	out := cityOutput{
		Slug:     slug,
		GeoJSON:  buf.Bytes(),
		Lines:    len(stats.Lines),
		Stations: len(stations.items),
		Features: len(features),
	}
	if cityBox.set {
		out.BBox = cityBox.array()
		lon, lat := cityBox.center()
		out.Center = [2]float64{lon, lat}
	}
	for _, l := range stats.Lines {
		out.LineCodes = append(out.LineCodes, l.Code)
	}
	stats.BBox = out.BBox
	stats.LineCount = out.Lines
	stats.StationCount = out.Stations
	stats.Bytes = len(out.GeoJSON)
	return out, stats, nil
}

func compareSegments(a, b [][]float64) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		for j := 0; j < len(a[i]) && j < len(b[i]); j++ {
			if a[i][j] != b[i][j] {
				if a[i][j] < b[i][j] {
					return -1
				}
				return 1
			}
		}
		if len(a[i]) != len(b[i]) {
			return len(a[i]) - len(b[i])
		}
	}
	return len(a) - len(b)
}
