// Package airportdb is the read-only PostgreSQL implementation of the global airport directory
// (docs/flight/airport-directory-postgres.md): it answers the same queries as the in-memory
// airportdir.Directory from the version the database currently publishes.
//
// The package only ever reads. Everything that writes (import, publish, rollback) lives in
// internal/flight/airportdbimport, which the flight service does not link, so the privileges of the
// two roles (migrations/flight/roles.sql.example) match the code that uses them.
//
// Nothing here says a route exists: the scheduled-service flag is the upstream claim of the source.
package airportdb

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/kongken/mono/internal/flight/airportdir"
)

// Source describes one input table of a stored version, as recorded in its manifest. It is the JSON
// stored in flight_directory_versions.sources.
type Source struct {
	Table        string `json:"table"`
	File         string `json:"file"`
	URL          string `json:"url"`
	License      string `json:"license"`
	LicenseURL   string `json:"license_url"`
	RetrievedAt  string `json:"retrieved_at"`
	InputSHA256  string `json:"input_sha256"`
	OutputSHA256 string `json:"output_sha256"`
	Rows         int    `json:"rows"`
}

// SourcesFrom converts the sources of a verified snapshot to the stored form.
func SourcesFrom(info airportdir.Info) []Source {
	out := make([]Source, 0, len(info.Sources))
	for _, s := range info.Sources {
		out = append(out, Source{Table: s.Table, File: s.File, URL: s.URL, License: s.License, LicenseURL: s.LicenseURL,
			RetrievedAt: s.RetrievedAt, InputSHA256: s.InputSHA256, OutputSHA256: s.OutputSHA256, Rows: s.Rows})
	}
	return out
}

// ErrNoActiveVersion means the database is reachable but no version has been published: nothing is
// served, never an empty answer.
var ErrNoActiveVersion = errors.New("airportdb: no airport directory version is published")

func infoFrom(format string, schemaVersion int, snapshotID, dictionary string, sourcesJSON []byte) (airportdir.Info, error) {
	var sources []Source
	if err := json.Unmarshal(sourcesJSON, &sources); err != nil {
		return airportdir.Info{}, fmt.Errorf("airportdb: stored sources are damaged: %w", err)
	}
	info := airportdir.Info{Format: format, SchemaVersion: schemaVersion, SnapshotID: snapshotID, DataDictionary: dictionary}
	for _, s := range sources {
		info.Sources = append(info.Sources, airportdir.SourceInfo{
			Table: s.Table, File: s.File, URL: s.URL, License: s.License, LicenseURL: s.LicenseURL,
			RetrievedAt: s.RetrievedAt, InputSHA256: s.InputSHA256, OutputSHA256: s.OutputSHA256, Rows: s.Rows,
		})
	}
	return info, nil
}
