package osmgeo

import (
	"math"

	"github.com/paulmach/osm"
)

// SimplifyToleranceM is the Douglas-Peucker tolerance of every track line, in
// metres. Ten metres is below the width a metro line is drawn at every zoom the
// city map offers, and it removes most of the points an extract carries.
const SimplifyToleranceM = 10.0

// CoordinateDecimals is how many decimal places a coordinate keeps. Five is
// about 1.1 m, which is finer than the tolerance and halves the bytes of the
// GeoJSON compared with the extract's own precision.
const CoordinateDecimals = 5

// coordinate is a lon/lat pair in degrees.
type coordinate struct {
	Lon float64
	Lat float64
}

const earthRadiusM = 6371008.8

func rad(d float64) float64 { return d * math.Pi / 180 }

// distanceM is the great-circle distance between two coordinates in metres.
func distanceM(a, b coordinate) float64 {
	dLat := rad(b.Lat - a.Lat)
	dLon := rad(b.Lon - a.Lon)
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(rad(a.Lat))*math.Cos(rad(b.Lat))*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusM * math.Asin(math.Min(1, math.Sqrt(h)))
}

// perpendicularM is the distance from p to the segment a-b in metres. The
// segment is projected onto a local equirectangular plane around its midpoint,
// which is exact enough for the tens of metres a simplification tolerance is
// measured in.
func perpendicularM(p, a, b coordinate) float64 {
	const metresPerDegree = 111320.0
	cosLat := math.Cos(rad((a.Lat + b.Lat) / 2))
	ax, ay := a.Lon*metresPerDegree*cosLat, a.Lat*metresPerDegree
	bx, by := b.Lon*metresPerDegree*cosLat, b.Lat*metresPerDegree
	px, py := p.Lon*metresPerDegree*cosLat, p.Lat*metresPerDegree
	dx, dy := bx-ax, by-ay
	if dx == 0 && dy == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*dx + (py-ay)*dy) / (dx*dx + dy*dy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}

// simplify applies Douglas-Peucker with a tolerance in metres. A tolerance of
// zero or a line of two points is returned unchanged. The endpoints are always
// kept, so neighbouring ways still meet.
func simplify(points []coordinate, toleranceM float64) []coordinate {
	if toleranceM <= 0 || len(points) <= 2 {
		return points
	}
	keep := make([]bool, len(points))
	keep[0], keep[len(points)-1] = true, true
	// An explicit stack rather than recursion: a way can carry thousands of
	// points and the recursion depth would follow them.
	type span struct{ first, last int }
	stack := []span{{0, len(points) - 1}}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if s.last-s.first < 2 {
			continue
		}
		worst, index := 0.0, -1
		for i := s.first + 1; i < s.last; i++ {
			if d := perpendicularM(points[i], points[s.first], points[s.last]); d > worst {
				worst, index = d, i
			}
		}
		if index >= 0 && worst > toleranceM {
			keep[index] = true
			stack = append(stack, span{s.first, index}, span{index, s.last})
		}
	}
	out := make([]coordinate, 0, len(points))
	for i, point := range points {
		if keep[i] {
			out = append(out, point)
		}
	}
	return out
}

// roundCoordinate rounds to CoordinateDecimals places. Rounding is done on the
// decimal text rather than with math.Round to avoid the -0 that JSON would print
// as -0 and a reader would see as a different number.
func roundCoordinate(v float64) float64 {
	scale := math.Pow(10, CoordinateDecimals)
	r := math.Round(v*scale) / scale
	if r == 0 {
		return 0
	}
	return r
}

// bbox accumulates the extent of a set of coordinates.
type bbox struct {
	MinLon, MinLat, MaxLon, MaxLat float64
	set                            bool
}

func (b *bbox) add(c coordinate) {
	if !b.set {
		b.MinLon, b.MinLat, b.MaxLon, b.MaxLat = c.Lon, c.Lat, c.Lon, c.Lat
		b.set = true
		return
	}
	b.MinLon = math.Min(b.MinLon, c.Lon)
	b.MinLat = math.Min(b.MinLat, c.Lat)
	b.MaxLon = math.Max(b.MaxLon, c.Lon)
	b.MaxLat = math.Max(b.MaxLat, c.Lat)
}

func (b *bbox) addBBox(o bbox) {
	if !o.set {
		return
	}
	b.add(coordinate{Lon: o.MinLon, Lat: o.MinLat})
	b.add(coordinate{Lon: o.MaxLon, Lat: o.MaxLat})
}

// array returns the extent as min lon, min lat, max lon, max lat, rounded.
func (b bbox) array() [4]float64 {
	return [4]float64{
		roundCoordinate(b.MinLon), roundCoordinate(b.MinLat),
		roundCoordinate(b.MaxLon), roundCoordinate(b.MaxLat),
	}
}

// center returns the middle of the extent.
func (b bbox) center() (lon, lat float64) {
	return roundCoordinate((b.MinLon + b.MaxLon) / 2), roundCoordinate((b.MinLat + b.MaxLat) / 2)
}

// closedWay reports whether a way's first and last node are the same, which is
// how OpenStreetMap marks a loop such as a circular line's track.
func closedWay(w *osm.Way) bool {
	return len(w.Nodes) > 2 && w.Nodes[0].ID == w.Nodes[len(w.Nodes)-1].ID
}
