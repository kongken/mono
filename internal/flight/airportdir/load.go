// Package airportdir is the read-only global airport directory: it loads a
// version directory written by the offline OurAirports importer (format
// "ourairports_offline", see docs/flight/ourairports-offline.md), verifies it
// against its manifest and builds an in-memory index with bounded, stable
// pagination.
//
// The package consumes the published artifact only. It deliberately does not
// import the CSV importer: the file format below is the interface between them,
// and a drift in either direction fails loudly when a version is loaded.
//
// Nothing here says a route exists. "Scheduled service" is the upstream flag of
// the airport, not evidence of flights on any day.
package airportdir

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Artifact format identity. A different value is a different format and is rejected.
const (
	Format        = "ourairports_offline"
	SchemaVersion = 1
)

// DefaultMaxBytes bounds the total size of the files read from a version. The
// observed official artifact is about 36 MB; this is a safety cap for the
// service, not a pilot-artifact limit.
const DefaultMaxBytes int64 = 256 << 20

const maxManifestBytes = 1 << 20

var (
	tables = []string{"airports", "countries", "regions"}

	sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Airport is one OurAirports airport row. Every value is the source string:
// numbers stay text and empty means the source has no value. Nothing is
// guessed, normalised or derived.
type Airport struct {
	ID               string
	Ident            string
	Type             string
	Name             string
	LatitudeDeg      string
	LongitudeDeg     string
	ElevationFt      string
	Continent        string
	ISOCountry       string
	ISORegion        string
	Municipality     string
	ScheduledService string
	ICAOCode         string
	IATACode         string
	GPSCode          string
	LocalCode        string
	HomeLink         string
	WikipediaLink    string
	Keywords         string
}

// rawAirport mirrors the NDJSON object. Pointers make a missing or null key
// detectable; unknown keys are rejected by the decoder.
type rawAirport struct {
	ID               *string `json:"id"`
	Ident            *string `json:"ident"`
	Type             *string `json:"type"`
	Name             *string `json:"name"`
	LatitudeDeg      *string `json:"latitude_deg"`
	LongitudeDeg     *string `json:"longitude_deg"`
	ElevationFt      *string `json:"elevation_ft"`
	Continent        *string `json:"continent"`
	ISOCountry       *string `json:"iso_country"`
	ISORegion        *string `json:"iso_region"`
	Municipality     *string `json:"municipality"`
	ScheduledService *string `json:"scheduled_service"`
	ICAOCode         *string `json:"icao_code"`
	IATACode         *string `json:"iata_code"`
	GPSCode          *string `json:"gps_code"`
	LocalCode        *string `json:"local_code"`
	HomeLink         *string `json:"home_link"`
	WikipediaLink    *string `json:"wikipedia_link"`
	Keywords         *string `json:"keywords"`
}

func (r *rawAirport) airport() (Airport, bool) {
	fields := []*string{r.ID, r.Ident, r.Type, r.Name, r.LatitudeDeg, r.LongitudeDeg, r.ElevationFt, r.Continent,
		r.ISOCountry, r.ISORegion, r.Municipality, r.ScheduledService, r.ICAOCode, r.IATACode, r.GPSCode,
		r.LocalCode, r.HomeLink, r.WikipediaLink, r.Keywords}
	if slices.Contains(fields, nil) {
		return Airport{}, false
	}
	return Airport{
		ID: *r.ID, Ident: *r.Ident, Type: *r.Type, Name: *r.Name, LatitudeDeg: *r.LatitudeDeg,
		LongitudeDeg: *r.LongitudeDeg, ElevationFt: *r.ElevationFt, Continent: *r.Continent,
		ISOCountry: *r.ISOCountry, ISORegion: *r.ISORegion, Municipality: *r.Municipality,
		ScheduledService: *r.ScheduledService, ICAOCode: *r.ICAOCode, IATACode: *r.IATACode,
		GPSCode: *r.GPSCode, LocalCode: *r.LocalCode, HomeLink: *r.HomeLink,
		WikipediaLink: *r.WikipediaLink, Keywords: *r.Keywords,
	}, true
}

type rawCountry struct {
	ID            *string `json:"id"`
	Code          *string `json:"code"`
	Name          *string `json:"name"`
	Continent     *string `json:"continent"`
	WikipediaLink *string `json:"wikipedia_link"`
	Keywords      *string `json:"keywords"`
}

type rawRegion struct {
	ID            *string `json:"id"`
	Code          *string `json:"code"`
	LocalCode     *string `json:"local_code"`
	Name          *string `json:"name"`
	Continent     *string `json:"continent"`
	ISOCountry    *string `json:"iso_country"`
	WikipediaLink *string `json:"wikipedia_link"`
	Keywords      *string `json:"keywords"`
}

// Country and Region are the reference rows used to name an airport's country and region. All
// registered fields are kept as the source strings.
type Country struct{ ID, Code, Name, Continent, WikipediaLink, Keywords string }
type Region struct {
	ID, Code, LocalCode, Name, Continent, ISOCountry, WikipediaLink, Keywords string
}

// SourceInfo describes where one table came from, as recorded in the manifest.
type SourceInfo struct {
	Table        string
	File         string
	URL          string
	License      string
	LicenseURL   string
	RetrievedAt  string
	InputSHA256  string
	OutputSHA256 string
	Rows         int
}

// Info identifies the loaded snapshot.
type Info struct {
	Format        string
	SchemaVersion int
	// SnapshotID is the SHA-256 (hex) of the exact manifest.json bytes. The manifest
	// carries the digest of every other file, so it identifies the whole version.
	SnapshotID     string
	DataDictionary string
	// Sources are airports, countries, regions in that order.
	Sources []SourceInfo
}

type manifest struct {
	Format         string                    `json:"format"`
	SchemaVersion  int                       `json:"schema_version"`
	DataDictionary string                    `json:"data_dictionary"`
	Sources        map[string]manifestSource `json:"sources"`
	Outputs        map[string]string         `json:"outputs"`
}

type manifestSource struct {
	File         string `json:"file"`
	URL          string `json:"url"`
	License      string `json:"license"`
	LicenseURL   string `json:"license_url"`
	RetrievedAt  string `json:"retrieved_at"`
	InputSHA256  string `json:"input_sha256"`
	OutputFile   string `json:"output_file"`
	OutputSHA256 string `json:"output_sha256"`
}

type reportDoc struct {
	Format        string `json:"format"`
	SchemaVersion int    `json:"schema_version"`
	Status        string `json:"status"`
	Tables        map[string]struct {
		RowsRetained int  `json:"rows_retained"`
		BadRows      int  `json:"bad_rows"`
		Complete     bool `json:"complete"`
	} `json:"tables"`
}

// Load reads and verifies the version directory dir and returns a ready index.
//
// The version is used only when everything checks out: manifest identity, the
// SHA-256 of every output file against the manifest, a clean quality report
// whose row counts match the data, and strict schemas with canonical ascending
// unique ids. Any failure returns an error and no index, so a damaged version
// can never serve partial or empty data. maxBytes bounds the files read
// (0 means DefaultMaxBytes).
func Load(dir string, maxBytes int64) (*Directory, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if dir == "" {
		return nil, errors.New("airport directory path is empty")
	}
	if st, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("airport directory: %w", err)
	} else if !st.IsDir() {
		return nil, fmt.Errorf("airport directory %s is not a directory", dir)
	}
	// The directory itself may be a symlink the operator chose; the files inside may not.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("airport directory: %w", err)
	}
	defer root.Close()
	budget := maxBytes

	manifestBytes, err := readRegular(root, "manifest.json", min(budget, maxManifestBytes))
	if err != nil {
		return nil, err
	}
	budget -= int64(len(manifestBytes))
	var m manifest
	if err := strictJSON(manifestBytes, &m); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}

	files := map[string][]byte{}
	for _, name := range append(slices.Clone(tableFiles()), "report.json") {
		data, err := readRegular(root, name, budget)
		if err != nil {
			return nil, err
		}
		budget -= int64(len(data))
		if got := digest(data); got != m.Outputs[name] {
			return nil, fmt.Errorf("%s: sha256 %s does not match the manifest (%s)", name, got, m.Outputs[name])
		}
		files[name] = data
	}

	var report reportDoc
	if err := json.Unmarshal(files["report.json"], &report); err != nil {
		return nil, fmt.Errorf("report.json: %w", err)
	}
	if report.Format != Format || report.SchemaVersion != SchemaVersion || report.Status != "ok" {
		return nil, fmt.Errorf("report.json: format %q schema %d status %q is not an ok %s v%d report",
			report.Format, report.SchemaVersion, report.Status, Format, SchemaVersion)
	}

	d := &Directory{}
	d.info = Info{Format: m.Format, SchemaVersion: m.SchemaVersion, SnapshotID: digest(manifestBytes), DataDictionary: m.DataDictionary}

	airports, err := decodeTable(files["airports.ndjson"], "airports", func(r *rawAirport) (Airport, string, bool) {
		a, ok := r.airport()
		return a, a.ID, ok
	})
	if err != nil {
		return nil, err
	}
	countries, err := decodeTable(files["countries.ndjson"], "countries", func(r *rawCountry) (Country, string, bool) {
		if r.ID == nil || r.Code == nil || r.Name == nil || r.Continent == nil || r.WikipediaLink == nil || r.Keywords == nil {
			return Country{}, "", false
		}
		return Country{ID: *r.ID, Code: *r.Code, Name: *r.Name, Continent: *r.Continent,
			WikipediaLink: *r.WikipediaLink, Keywords: *r.Keywords}, *r.ID, true
	})
	if err != nil {
		return nil, err
	}
	regions, err := decodeTable(files["regions.ndjson"], "regions", func(r *rawRegion) (Region, string, bool) {
		if r.ID == nil || r.Code == nil || r.LocalCode == nil || r.Name == nil || r.Continent == nil ||
			r.ISOCountry == nil || r.WikipediaLink == nil || r.Keywords == nil {
			return Region{}, "", false
		}
		return Region{ID: *r.ID, Code: *r.Code, LocalCode: *r.LocalCode, Name: *r.Name, Continent: *r.Continent,
			ISOCountry: *r.ISOCountry, WikipediaLink: *r.WikipediaLink, Keywords: *r.Keywords}, *r.ID, true
	})
	if err != nil {
		return nil, err
	}
	counts := map[string]int{"airports": len(airports), "countries": len(countries), "regions": len(regions)}
	for _, t := range tables {
		rt, ok := report.Tables[t]
		if !ok || !rt.Complete || rt.BadRows != 0 || rt.RowsRetained != counts[t] {
			return nil, fmt.Errorf("report.json: table %s is incomplete or its row count does not match the data (%d rows)", t, counts[t])
		}
		src := m.Sources[t]
		d.info.Sources = append(d.info.Sources, SourceInfo{
			Table: t, File: src.File, URL: src.URL, License: src.License, LicenseURL: src.LicenseURL,
			RetrievedAt: src.RetrievedAt, InputSHA256: src.InputSHA256, OutputSHA256: src.OutputSHA256, Rows: counts[t],
		})
	}
	d.manifestJSON, d.reportJSON = manifestBytes, files["report.json"]
	d.countries, d.regions = countries, regions
	d.build(airports, countries, regions)
	return d, nil
}

func tableFiles() []string {
	out := make([]string, 0, len(tables))
	for _, t := range tables {
		out = append(out, t+".ndjson")
	}
	return out
}

func (m *manifest) validate() error {
	if m.Format != Format || m.SchemaVersion != SchemaVersion {
		return fmt.Errorf("format %q schema_version %d is not %s v%d", m.Format, m.SchemaVersion, Format, SchemaVersion)
	}
	if len(m.Sources) != len(tables) {
		return fmt.Errorf("sources must be exactly %s", strings.Join(tables, ", "))
	}
	wantOutputs := map[string]bool{"report.json": true}
	for _, t := range tables {
		src, ok := m.Sources[t]
		if !ok {
			return fmt.Errorf("sources.%s is missing", t)
		}
		file := t + ".ndjson"
		wantOutputs[file] = true
		if src.OutputFile != file {
			return fmt.Errorf("sources.%s.output_file is %q, want %q", t, src.OutputFile, file)
		}
		if !sha256Hex.MatchString(src.InputSHA256) {
			return fmt.Errorf("sources.%s.input_sha256 is not a lowercase sha256", t)
		}
		if src.OutputSHA256 != m.Outputs[file] {
			return fmt.Errorf("sources.%s.output_sha256 does not match outputs.%s", t, file)
		}
		if d, err := time.Parse("2006-01-02", src.RetrievedAt); err != nil || d.Format("2006-01-02") != src.RetrievedAt {
			return fmt.Errorf("sources.%s.retrieved_at %q is not YYYY-MM-DD", t, src.RetrievedAt)
		}
	}
	if len(m.Outputs) != len(wantOutputs) {
		return errors.New("outputs must be exactly the three tables and report.json")
	}
	for name, sum := range m.Outputs {
		if !wantOutputs[name] || !sha256Hex.MatchString(sum) {
			return fmt.Errorf("outputs.%s is unexpected or not a lowercase sha256", name)
		}
	}
	return nil
}

// openTimeout bounds how long one file may take to open and read. It is a variable for tests only.
var openTimeout = 30 * time.Second

// readRegular reads name inside the version directory root. The entry must be a regular file: a
// symlink (even one to a regular file elsewhere), FIFO, socket, device or directory is refused
// before it is opened, and again on the opened handle, so a swap between the two cannot be used.
// The open itself never blocks on a FIFO (non-blocking where the platform has it) and the whole
// read is bounded by openTimeout. The root also keeps every access inside the version directory.
func readRegular(root *os.Root, name string, limit int64) ([]byte, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file (a link, pipe, device or directory is refused)", name)
	}
	if limit < 0 || before.Size() > limit {
		return nil, fmt.Errorf("%s: %d bytes exceeds the remaining %d-byte load limit", name, before.Size(), max(limit, 0))
	}
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		data, err := readOpened(root, name, before, limit)
		done <- result{data, err}
	}()
	timer := time.NewTimer(openTimeout)
	defer timer.Stop()
	select {
	case r := <-done:
		return r.data, r.err
	case <-timer.C:
		return nil, fmt.Errorf("%s: not readable within %s", name, openTimeout)
	}
}

// testHookBeforeOpen, when set by a test, runs between the pre-open type check and the open.
var testHookBeforeOpen atomic.Pointer[func(name string)]

func readOpened(root *os.Root, name string, before os.FileInfo, limit int64) ([]byte, error) {
	if hook := testHookBeforeOpen.Load(); hook != nil {
		(*hook)(name)
	}
	f, err := root.OpenFile(name, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if !st.Mode().IsRegular() || !os.SameFile(before, st) {
		return nil, fmt.Errorf("%s changed while it was being opened or is not a regular file", name)
	}
	if st.Size() > limit {
		return nil, fmt.Errorf("%s: %d bytes exceeds the remaining %d-byte load limit", name, st.Size(), limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s grew beyond the %d-byte load limit while reading", name, limit)
	}
	return data, nil
}

func strictJSON(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("unexpected data after the JSON document")
	}
	return nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// decodeTable parses one NDJSON table. Every line must be a complete object
// with exactly the registered keys, and ids must be canonical decimal uint64
// strings in strictly ascending order (unique), as the importer writes them.
func decodeTable[R any, T any](data []byte, table string, conv func(*R) (T, string, bool)) ([]T, error) {
	var out []T
	var last uint64
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for line := 1; sc.Scan(); line++ {
		var raw R
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&raw); err != nil {
			return nil, fmt.Errorf("%s.ndjson line %d: %w", table, line, err)
		}
		if _, err := dec.Token(); err != io.EOF {
			return nil, fmt.Errorf("%s.ndjson line %d: more than one JSON value", table, line)
		}
		rec, id, ok := conv(&raw)
		if !ok {
			return nil, fmt.Errorf("%s.ndjson line %d: a registered field is missing or null", table, line)
		}
		n, err := strconv.ParseUint(id, 10, 64)
		if err != nil || n == 0 || strconv.FormatUint(n, 10) != id {
			return nil, fmt.Errorf("%s.ndjson line %d: id %q is not a canonical positive integer", table, line, id)
		}
		if n <= last {
			return nil, fmt.Errorf("%s.ndjson line %d: id %s is duplicated or out of order", table, line, id)
		}
		last = n
		out = append(out, rec)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s.ndjson: %w", table, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s.ndjson is empty", table)
	}
	return out, nil
}
