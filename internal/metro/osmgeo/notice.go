package osmgeo

import (
	"fmt"
	"strings"
)

// AttributionText is the credit a display must show wherever the package is
// drawn. It is short on purpose: it goes on a map, not in a footer.
const AttributionText = "© OpenStreetMap contributors · ODbL 1.0"

// noticeTemplate is the NOTICE file. It is written from the build's own facts so
// the licence text can never describe a different snapshot than the manifest.
const noticeTemplate = `Metro geographic package (OpenStreetMap extract)

This package is a Produced Work of the OpenStreetMap database. It contains the
geographic line network and the station points of the Metro catalog's operating
lines, extracted from OpenStreetMap data.

Attribution
    %s

    Display this credit wherever the package is drawn, on every state of the
    map, including while it loads and when it fails.

Copyright and licence
    OpenStreetMap data: %s
    Licence: %s (ODbL 1.0)
    Licence text: %s
    Copyright and attribution requirements: %s

What this package is
    Extracted from: %s
    Replication timestamp: %s
    Extracts: %d
    Binding table: %s (generated %s)
    Built at: %s

What this package is not
    It is not the OpenStreetMap database or a copy of it. Only the relations the
    binding table names, the ways their members reference and the stop nodes
    those ways and relations carry are included. Names, colours and numbers of
    lines are the Metro catalog's, not OpenStreetMap's; no OpenStreetMap tag is
    displayed as a line's identity.
    It is not in the Metro catalog database. Nothing in this package is stored in
    PostgreSQL or in metro-catalog/1; the only link is the pair of keys
    (city slug, line code) a client joins on.
    Station coordinates are the positions of the stop nodes the extracts carry.
    A station the extracts do not name is not in this package, so a line may show
    fewer stations than the catalog counts.

Reuse
    If you publicly use this package, or a work derived from it, you must keep
    this notice, credit OpenStreetMap as above, and offer any derived database
    under ODbL 1.0. A map that only draws these lines is a Produced Work and needs
    the attribution, not the share-alike.
`

// noticeText renders the NOTICE file for one build. The replication stamp comes
// from the extracts' own headers, so the file describes the snapshot it was built
// from rather than a date someone typed.
func noticeText(opts Options, replication string, extractCount int) []byte {
	source := opts.Bindings.Source
	provider := source.Provider
	if provider == "" {
		provider = "OpenStreetMap"
	}
	if replication == "" {
		replication = "not stated by the extracts"
	}
	text := fmt.Sprintf(noticeTemplate,
		AttributionText,
		source.CopyrightURL,
		source.License,
		source.LicenseURL,
		source.CopyrightURL,
		provider,
		replication,
		extractCount,
		opts.Bindings.Format,
		opts.Bindings.GeneratedAt,
		opts.BuiltAt,
	)
	return []byte(strings.TrimRight(text, "\n") + "\n")
}
