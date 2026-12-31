package osmgeo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
)

// Format and SchemaVersion identify the published package. The format string is
// what a consumer checks before reading anything else; the version changes when
// the shape of manifest.json or of a city file changes incompatibly.
const (
	Format        = "metro-osm-geo"
	SchemaVersion = 1
)

// File names at the root of a package. A city's document lives under the
// snapshot directory, never at the root, so publishing a new snapshot cannot
// overwrite a file a CDN is still serving.
const (
	ManifestFile = "manifest.json"
	NoticeFile   = "NOTICE"
	ReportFile   = "report.json"

	// MediaTypeGeoJSON and MediaTypeJSON are the Content-Type a publisher must
	// serve each file with. They are part of the contract because a bucket often
	// guesses application/octet-stream, which a browser will not parse.
	MediaTypeGeoJSON = "application/geo+json"
	MediaTypeJSON    = "application/json"
	MediaTypeText    = "text/plain; charset=utf-8"
)

// ErrIncomplete is returned when the extraction found errors. The Result still
// carries the diagnostics and the report, so a caller can print them; it carries
// no manifest and no files, because a partial package must never look
// publishable.
var ErrIncomplete = fmt.Errorf("incomplete OSM geographic package")

// Options is one build. Everything the output depends on is here: the build has
// no clock, no environment and no network.
type Options struct {
	// Bindings is the versioned table of (city, line) to relation IDs.
	Bindings *Bindings
	// Catalog is a metro-catalog/1 export the table is checked against.
	Catalog *Catalog
	// Extracts are the .osm.pbf inputs, read together as one stream.
	Extracts []Extract
	// BuiltAt is the RFC 3339 UTC timestamp the package records. The caller
	// supplies it because a reproducible build may not read the clock.
	BuiltAt string
	// BindingsSHA256 identifies the exact table the package was built from.
	BindingsSHA256 string
}

// Result is a build. On error it carries the diagnostics and the report only.
type Result struct {
	Manifest    *Manifest
	Files       map[string][]byte
	Diagnostics []Diagnostic
	Report      Report
	Cities      []cityOutput
}

// Manifest indexes a package. Every path is relative to the package root and is
// safe to concatenate onto a base URL.
type Manifest struct {
	Format        string          `json:"format"`
	SchemaVersion int             `json:"schema_version"`
	BuiltAt       string          `json:"built_at"`
	Snapshot      Snapshot        `json:"snapshot"`
	Source        ManifestSource  `json:"source"`
	License       License         `json:"license"`
	Bindings      BindingsSummary `json:"bindings"`
	Files         ManifestFiles   `json:"files"`
	Cities        []CityEntry     `json:"cities"`
	Totals        Totals          `json:"totals"`
}

// Snapshot names the directory every city document lives under. It is derived
// from the content of the package, so two builds of the same input share it and
// any change produces a new one.
type Snapshot struct {
	ID           string   `json:"id"`
	Directory    string   `json:"directory"`
	Extracts     []string `json:"extracts"`
	Replication  string   `json:"replication_timestamp"`
	WritingTools []string `json:"writing_tools"`
}

// ManifestSource records the upstream data the package derives from.
type ManifestSource struct {
	Provider     string `json:"provider"`
	CopyrightURL string `json:"copyright_url"`
}

// License states the terms the package is published under.
type License struct {
	ID              string `json:"id"`
	URL             string `json:"url"`
	ProducedWorkOf  string `json:"produced_work_of"`
	Notice          string `json:"notice"`
	AttributionText string `json:"attribution_text"`
}

// BindingsSummary identifies the table the package was built from.
type BindingsSummary struct {
	Format        string `json:"format"`
	GeneratedAt   string `json:"generated_at"`
	SHA256        string `json:"sha256"`
	Cities        int    `json:"cities"`
	Lines         int    `json:"lines"`
	WikidataLines int    `json:"wikidata_lines"`
}

// ManifestFiles lists the files a consumer may fetch, with the type and encoding
// a publisher must serve them with.
type ManifestFiles struct {
	Notice      FileEntry `json:"notice"`
	Report      FileEntry `json:"report"`
	CityPattern string    `json:"city_pattern"`
	CityType    string    `json:"city_content_type"`
	// Encoding describes what a publisher should do on the wire. The files are
	// stored uncompressed; a publisher that gzips them at the edge must keep the
	// manifest and NOTICE readable without it.
	Encoding FileEncoding `json:"encoding"`
}

// FileEntry is one file of the package.
type FileEntry struct {
	Path        string `json:"path"`
	ContentType string `json:"content_type"`
	SHA256      string `json:"sha256"`
	Bytes       int    `json:"bytes"`
}

// FileEncoding is the compression contract of the package.
type FileEncoding struct {
	// Stored is how the files are written: uncompressed, so any tool can read
	// them straight from the bucket.
	Stored string `json:"stored"`
	// Recommended is what a publisher should serve: gzip on the wire, because a
	// city document is JSON and compresses to about a fifth.
	Recommended string `json:"recommended"`
	// VaryHeader is required when the encoding is negotiated, so a cache never
	// hands a gzipped body to a client that did not ask for one.
	VaryHeader string `json:"vary_header"`
	// ETag is what a publisher should use, so a client can revalidate cheaply.
	ETag string `json:"etag"`
	// CacheControl is the recommended header per file kind. A city document's
	// path contains the content hash, so it may be cached for ever; the manifest
	// must be revalidated.
	CacheControl CacheControl `json:"cache_control"`
}

// CacheControl is the recommended Cache-Control per file kind.
type CacheControl struct {
	Manifest string `json:"manifest"`
	City     string `json:"city"`
	Notice   string `json:"notice"`
}

// CityEntry indexes one city document.
type CityEntry struct {
	Slug        string     `json:"slug"`
	Path        string     `json:"path"`
	ContentType string     `json:"content_type"`
	SHA256      string     `json:"sha256"`
	Bytes       int        `json:"bytes"`
	Lines       int        `json:"lines"`
	LineCodes   []string   `json:"line_codes"`
	Stations    int        `json:"stations"`
	Features    int        `json:"features"`
	BBox        [4]float64 `json:"bbox"`
	Center      [2]float64 `json:"center"`
}

// Totals sums the package.
type Totals struct {
	Cities   int `json:"cities"`
	Lines    int `json:"lines"`
	Stations int `json:"stations"`
	Bytes    int `json:"bytes"`
}

// Report is the per-line account of the extraction: what was found, what was
// skipped and where the numbers differ from the catalog. It is published next to
// the manifest so a reviewer can see why a line looks the way it does.
type Report struct {
	Format      string       `json:"format"`
	BuiltAt     string       `json:"built_at"`
	Cities      []CityReport `json:"cities"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// CityReport is one city's extraction account.
type CityReport struct {
	City         string       `json:"city"`
	LineCount    int          `json:"line_count"`
	StationCount int          `json:"station_count"`
	Bytes        int          `json:"bytes"`
	BBox         [4]float64   `json:"bbox"`
	Lines        []LineReport `json:"lines"`
}

// LineReport is one line's extraction account.
type LineReport struct {
	Code     string     `json:"code"`
	Mode     string     `json:"mode"`
	Routes   int        `json:"routes"`
	Segments int        `json:"segments"`
	Stations int        `json:"stations"`
	Stops    int        `json:"stops"`
	Catalog  int        `json:"catalog_stations"`
	BBox     [4]float64 `json:"bbox"`
	Status   string     `json:"binding_status"`
	// ClosedWays counts the track ways that end where they start: a circular
	// line's loop. It is reported so a loop can be drawn closed without the
	// reader having to test the coordinates itself.
	ClosedWays int      `json:"closed_ways"`
	Skipped    []string `json:"skipped_routes,omitempty"`
}

// assemblePackage writes the manifest, NOTICE and report around the city files.
// The snapshot directory is the first eight bytes of the digest over every city
// document, so it changes exactly when the published geometry changes.
func assemblePackage(opts Options, extracts []Extract, headers []extractHeader, cities []cityOutput, report Report) (*Manifest, map[string][]byte, error) {
	snapshotID := snapshotDigest(cities)
	dir := snapshotID

	files := map[string][]byte{}
	manifest := &Manifest{
		Format:        Format,
		SchemaVersion: SchemaVersion,
		BuiltAt:       opts.BuiltAt,
		Snapshot: Snapshot{
			ID:           snapshotID,
			Directory:    dir,
			Extracts:     extractLabels(extracts),
			Replication:  headers[0].ReplicationTimestamp,
			WritingTools: distinctWritingTools(headers),
		},
		Source: ManifestSource{
			Provider:     opts.Bindings.Source.Provider,
			CopyrightURL: opts.Bindings.Source.CopyrightURL,
		},
		License: License{
			ID:              opts.Bindings.Source.License,
			URL:             opts.Bindings.Source.LicenseURL,
			ProducedWorkOf:  "OpenStreetMap",
			Notice:          NoticeFile,
			AttributionText: AttributionText,
		},
		Bindings: BindingsSummary{
			Format:        opts.Bindings.Format,
			GeneratedAt:   opts.Bindings.GeneratedAt,
			SHA256:        opts.BindingsSHA256,
			Cities:        len(opts.Bindings.Cities),
			Lines:         len(opts.Bindings.Lines()),
			WikidataLines: countWikidata(opts.Bindings),
		},
		Files: ManifestFiles{
			Report:      FileEntry{Path: ReportFile, ContentType: MediaTypeJSON},
			CityPattern: path.Join(dir, "{city_slug}.geojson"),
			CityType:    MediaTypeGeoJSON,
			Encoding: FileEncoding{
				Stored:      "identity",
				Recommended: "gzip",
				VaryHeader:  "Accept-Encoding",
				ETag:        "strong sha256 of the stored file",
				CacheControl: CacheControl{
					Manifest: "public, max-age=300, must-revalidate",
					City:     "public, max-age=31536000, immutable",
					Notice:   "public, max-age=86400",
				},
			},
		},
	}
	for _, city := range cities {
		p := path.Join(dir, city.Slug+".geojson")
		files[p] = city.GeoJSON
		manifest.Cities = append(manifest.Cities, CityEntry{
			Slug:        city.Slug,
			Path:        p,
			ContentType: MediaTypeGeoJSON,
			SHA256:      digestHex(city.GeoJSON),
			Bytes:       len(city.GeoJSON),
			Lines:       city.Lines,
			LineCodes:   city.LineCodes,
			Stations:    city.Stations,
			Features:    city.Features,
			BBox:        city.BBox,
			Center:      city.Center,
		})
		manifest.Totals.Cities++
		manifest.Totals.Lines += city.Lines
		manifest.Totals.Stations += city.Stations
		manifest.Totals.Bytes += len(city.GeoJSON)
	}

	notice := noticeText(opts, headers[0].ReplicationTimestamp, len(extracts))
	files[NoticeFile] = notice
	manifest.Files.Notice = FileEntry{
		Path:        NoticeFile,
		ContentType: MediaTypeText,
		SHA256:      digestHex(notice),
		Bytes:       len(notice),
	}

	reportBody, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("encode report: %w", err)
	}
	reportBody = append(reportBody, '\n')
	files[ReportFile] = reportBody
	manifest.Files.Report.SHA256 = digestHex(reportBody)
	manifest.Files.Report.Bytes = len(reportBody)

	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("encode manifest: %w", err)
	}
	files[ManifestFile] = append(body, '\n')
	return manifest, files, nil
}

// snapshotDigest hashes the city documents in slug order and returns the first
// eight bytes in hex. Sixteen hex characters are short enough for a path and
// wide enough that two different packages do not collide.
func snapshotDigest(cities []cityOutput) string {
	h := sha256.New()
	sorted := slices.Clone(cities)
	slices.SortFunc(sorted, func(a, b cityOutput) int { return strings.Compare(a.Slug, b.Slug) })
	for _, city := range sorted {
		fmt.Fprintf(h, "%s\x00%d\x00", city.Slug, len(city.GeoJSON))
		h.Write(city.GeoJSON)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func digestHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// DigestHex is digestHex for callers outside the package: the CLI records the
// exact binding table it read.
func DigestHex(data []byte) string { return digestHex(data) }

// extractLabels names the extracts the package was built from, in input order.
func extractLabels(extracts []Extract) []string {
	out := make([]string, 0, len(extracts))
	for _, e := range extracts {
		label := e.Label
		if label == "" {
			label = e.Path
		}
		out = append(out, label)
	}
	slices.Sort(out)
	return out
}

func distinctWritingTools(headers []extractHeader) []string {
	seen := map[string]bool{}
	var out []string
	for _, h := range headers {
		if h.WritingProgram == "" || seen[h.WritingProgram] {
			continue
		}
		seen[h.WritingProgram] = true
		out = append(out, h.WritingProgram)
	}
	slices.Sort(out)
	return out
}

func countWikidata(b *Bindings) int {
	n := 0
	for _, l := range b.Lines() {
		if l.Wikidata != nil && *l.Wikidata != "" {
			n++
		}
	}
	return n
}
