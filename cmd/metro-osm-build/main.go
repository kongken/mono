// Command metro-osm-build turns explicit OpenStreetMap bindings of the Metro
// catalog into the geographic package the metro city map draws
// (docs/metro/osm-geo.md).
//
//	metro-osm-build -catalog <metro-catalog.json> -built-at <RFC3339> -output <dir> <extract.osm.pbf>...
//
// It is offline: it reads the binding table in the repository, one
// metro-catalog/1 export and one or more .osm.pbf extracts, and writes a
// self-contained directory. Nothing is uploaded and nothing is written to the
// Metro database. Give every province's extract of the same snapshot: a line that
// crosses a province boundary has its ways and nodes in more than one file, and
// the extracts are read together as one stream.
//
// Standard output carries the build report as JSON. Diagnostics go to standard
// error, one line each, so a log shows the warnings a package carries. Exit 0 on
// success, 2 for a usage or input error, 1 when the extraction is incomplete (a
// bound relation is missing, an anchor drifted, a line has no geometry): the
// output directory is then not written at all.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kongken/mono/internal/metro/osmgeo"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// bindingsPath is the versioned binding table, relative to the module root.
const bindingsPath = "internal/metro/osmgeo/bindings.json"

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("metro-osm-build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	catalogPath := fs.String("catalog", "", "metro-catalog/1 export to check the binding table against (required)")
	output := fs.String("output", "", "new package directory; must not exist (required)")
	bindings := fs.String("bindings", bindingsPath, "binding table to build from")
	builtAt := fs.String("built-at", "", "RFC 3339 UTC build time (required; the build never reads the clock)")
	quiet := fs.Bool("quiet", false, "write nothing to standard output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(stderr, "at least one .osm.pbf extract is required")
		return 2
	}
	if *catalogPath == "" || *output == "" {
		fmt.Fprintln(stderr, "-catalog and -output are required")
		return 2
	}
	stamp, err := parseBuiltAt(*builtAt)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	bindingsData, err := os.ReadFile(*bindings)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	table, err := osmgeo.LoadBindings(bindingsData)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	catalogData, err := os.ReadFile(*catalogPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	catalog, err := osmgeo.LoadCatalog(catalogData)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	extracts := make([]osmgeo.Extract, 0, fs.NArg())
	for _, path := range fs.Args() {
		extracts = append(extracts, osmgeo.Extract{Label: filepath.Base(path), Path: path})
	}
	result, buildErr := osmgeo.Build(osmgeo.Options{
		Bindings:       table,
		Catalog:        catalog,
		Extracts:       extracts,
		BuiltAt:        stamp,
		BindingsSHA256: osmgeo.DigestHex(bindingsData),
	})
	// The report is printed before the decision to publish: a run that fails
	// still says what it found.
	if result != nil && !*quiet {
		body, marshalErr := json.MarshalIndent(result.Report, "", "  ")
		if marshalErr != nil {
			fmt.Fprintln(stderr, marshalErr)
			return 1
		}
		if _, writeErr := stdout.Write(append(body, '\n')); writeErr != nil {
			fmt.Fprintln(stderr, writeErr)
			return 1
		}
	}
	if result != nil {
		for _, item := range result.Diagnostics {
			fmt.Fprintf(stderr, "%s %s %s %s: %s\n", item.Severity, item.Code, item.City, item.Line, item.Detail)
		}
	}
	if buildErr != nil {
		fmt.Fprintln(stderr, buildErr)
		if errors.Is(buildErr, osmgeo.ErrIncomplete) {
			return 1
		}
		return 2
	}
	if err := result.Publish(*output); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if !*quiet {
		summary := struct {
			Output   string `json:"output"`
			Snapshot string `json:"snapshot"`
			Cities   int    `json:"cities"`
			Lines    int    `json:"lines"`
			Stations int    `json:"stations"`
			Bytes    int    `json:"bytes"`
			Warnings int    `json:"warnings"`
		}{
			Output:   *output,
			Snapshot: result.Manifest.Snapshot.ID,
			Cities:   result.Manifest.Totals.Cities,
			Lines:    result.Manifest.Totals.Lines,
			Stations: result.Manifest.Totals.Stations,
			Bytes:    result.Manifest.Totals.Bytes,
			Warnings: countWarnings(result.Diagnostics),
		}
		body, marshalErr := json.MarshalIndent(summary, "", "  ")
		if marshalErr != nil {
			fmt.Fprintln(stderr, marshalErr)
			return 1
		}
		fmt.Fprintln(stdout, string(body))
	}
	return 0
}

func countWarnings(items []osmgeo.Diagnostic) int {
	n := 0
	for _, item := range items {
		if item.Severity == osmgeo.SeverityWarning {
			n++
		}
	}
	return n
}

// parseBuiltAt accepts only an explicit RFC 3339 UTC timestamp: the package
// records when it was built, and an inferred value would make two builds of the
// same input differ for no reason.
func parseBuiltAt(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", errors.New("-built-at is required, as RFC 3339 in UTC (for example 2026-12-31T09:00:00Z)")
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return "", fmt.Errorf("-built-at %q is not RFC 3339: %w", value, err)
	}
	if _, offset := t.Zone(); offset != 0 {
		return "", fmt.Errorf("-built-at %q is not UTC", value)
	}
	return t.UTC().Format(time.RFC3339), nil
}
