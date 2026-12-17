package airportdir

import "iter"

// This file is the read-out of a verified version for tools that copy it into another store (the
// database importer, docs/flight/airport-directory-postgres.md). The directory itself keeps
// serving from memory; nothing here changes a loaded index.

// ManifestJSON is the exact manifest.json bytes whose SHA-256 is the snapshot identity.
func (d *Directory) ManifestJSON() []byte { return d.manifestJSON }

// ReportJSON is the verified quality report (status ok, complete tables).
func (d *Directory) ReportJSON() []byte { return d.reportJSON }

// Countries and Regions are the verified reference rows in ascending source id.
func (d *Directory) Countries() []Country { return d.countries }
func (d *Directory) Regions() []Region    { return d.regions }

// Airports yields every airport record in ascending source id with the derived facts of the
// snapshot: the default-scope flag, the resolved country and region names and the Rank (the
// position in the stable (folded name, id) order that pagination continues from).
func (d *Directory) Airports() iter.Seq[Match] {
	return func(yield func(Match) bool) {
		for i := range d.airports {
			if !yield(d.match(int32(i), int(d.rank[i]), &d.airports[i])) {
				return
			}
		}
	}
}

// InDefaultScope reports whether an airport belongs to the default passenger scope.
func InDefaultScope(a *Airport) bool { return inDefaultScope(a) }

// Fields lists the airport's registered text fields (its id first), in the source column order.
func (a *Airport) Fields() []string {
	return []string{a.ID, a.Ident, a.Type, a.Name, a.LatitudeDeg, a.LongitudeDeg, a.ElevationFt, a.Continent, a.ISOCountry,
		a.ISORegion, a.Municipality, a.ScheduledService, a.ICAOCode, a.IATACode, a.GPSCode, a.LocalCode, a.HomeLink,
		a.WikipediaLink, a.Keywords}
}
