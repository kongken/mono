package artifacts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
)

// TypeFlightAirportCatalog is the only artifact type of the first release: the processed open
// airport catalog JSON written by flight's offline importer. Restricted supplier data is never
// published here.
const TypeFlightAirportCatalog = "flight_airport_catalog"

// flightCatalogSchemaVersion is the schema_version of the catalog document filesrv accepts. It
// mirrors flight's own constant: filesrv must not import the flight tree, so this module checks
// the envelope only (enough to refuse a wrong or truncated upload early) and flight's
// catalog.Parse remains the authority that every airport row goes through before it is served.
const flightCatalogSchemaVersion = 1

var (
	hexSHA256   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	isoDatePatt = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// FlightCatalogMeta is what a catalog document declares about itself. Unknown optional facts stay
// nil; nothing is invented.
type FlightCatalogMeta struct {
	SchemaVersion int
	SourceName    string
	SourceURL     *string
	SourceVersion *string
	SnapshotDate  *string
	RetrievedAt   *string
	License       string
	LicenseNote   *string
	InputSHA256   string
	AirportCount  int
}

type flightCatalogEnvelope struct {
	SchemaVersion *int `json:"schema_version"`
	Source        *struct {
		Name         string  `json:"name"`
		URL          *string `json:"url"`
		License      string  `json:"license"`
		LicenseNote  *string `json:"license_note"`
		Version      *string `json:"version"`
		SnapshotDate *string `json:"snapshot_date"`
		RetrievedAt  *string `json:"retrieved_at"`
		InputSHA256  string  `json:"input_sha256"`
	} `json:"source"`
	Airports []struct {
		IATACode string `json:"iata_code"`
	} `json:"airports"`
}

// ValidateFlightCatalog checks that data is one JSON document with the catalog envelope: a
// supported schema version, a named source with a license and an input hash, optional dates in
// YYYY-MM-DD form, and at least one airport. Problems are returned in InvalidContentError.
func ValidateFlightCatalog(data []byte) (*FlightCatalogMeta, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var doc flightCatalogEnvelope
	if err := dec.Decode(&doc); err != nil {
		return nil, &InvalidContentError{Reason: "not a JSON catalog document: " + err.Error()}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, &InvalidContentError{Reason: "unexpected data after the JSON document"}
	}
	var problems []string
	if doc.SchemaVersion == nil || *doc.SchemaVersion != flightCatalogSchemaVersion {
		problems = append(problems, fmt.Sprintf("schema_version must be %d", flightCatalogSchemaVersion))
	}
	meta := &FlightCatalogMeta{SchemaVersion: flightCatalogSchemaVersion, AirportCount: len(doc.Airports)}
	if doc.Source == nil {
		problems = append(problems, "source is missing")
	} else {
		src := doc.Source
		if strings.TrimSpace(src.Name) == "" {
			problems = append(problems, "source.name is empty")
		}
		if strings.TrimSpace(src.License) == "" {
			problems = append(problems, "source.license is empty")
		}
		if !hexSHA256.MatchString(src.InputSHA256) {
			problems = append(problems, "source.input_sha256 is not a lowercase hex SHA-256")
		}
		for _, d := range []struct {
			name  string
			value *string
		}{{"source.snapshot_date", src.SnapshotDate}, {"source.retrieved_at", src.RetrievedAt}} {
			if d.value == nil {
				continue
			}
			if _, err := time.Parse("2006-01-02", *d.value); err != nil || !isoDatePatt.MatchString(*d.value) {
				problems = append(problems, d.name+" is not YYYY-MM-DD")
			}
		}
		meta.SourceName, meta.SourceURL, meta.SourceVersion = src.Name, src.URL, src.Version
		meta.SnapshotDate, meta.RetrievedAt = src.SnapshotDate, src.RetrievedAt
		meta.License, meta.LicenseNote, meta.InputSHA256 = src.License, src.LicenseNote, src.InputSHA256
	}
	if len(doc.Airports) == 0 {
		problems = append(problems, "airports is empty")
	}
	for i, a := range doc.Airports {
		if a.IATACode == "" {
			problems = append(problems, fmt.Sprintf("airports[%d] has no iata_code", i))
			break
		}
	}
	if len(problems) > 0 {
		return nil, &InvalidContentError{Reason: strings.Join(problems, "; ")}
	}
	return meta, nil
}
