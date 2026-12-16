// Command flight-airportdb is the operator tool of the PostgreSQL airport directory
// (docs/flight/airport-directory-postgres.md). It never runs inside the flight service and never
// starts by itself: an operator imports a verified OurAirports version directory as an independent
// database version, then separately publishes it (or rolls back).
//
//	flight-airportdb import   -version <dir>        store a version directory; changes nothing that is served
//	flight-airportdb publish  -snapshot <sha256>    serve that stored version
//	flight-airportdb rollback                       serve the version published before the current one
//	flight-airportdb status                         list stored versions and mark the published one
//
// The connection string (an importer login, never the service's read-only login) comes from
// -dsn-file or the FLIGHT_DIRECTORY_IMPORT_DSN environment variable; it is not a flag, so it does not
// show in the process list. Results are JSON on standard output; errors go to standard error. Exit
// 0 on success, 2 for a usage error, 1 for any other failure.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/kongken/mono/internal/flight/airportdbimport"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

var snapshotRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "-help" || args[0] == "--help" {
		fmt.Fprintln(stderr, "usage: flight-airportdb import|publish|rollback|status [flags]")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	cmd := args[0]
	fs := flag.NewFlagSet("flight-airportdb "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	dsnFile := fs.String("dsn-file", "", "file holding the importer connection string (default: $FLIGHT_DIRECTORY_IMPORT_DSN)")
	timeout := fs.Duration("timeout", 30*time.Minute, "overall time limit of the command")
	var version, snapshot, actor *string
	var maxBytes *int64
	switch cmd {
	case "import":
		version = fs.String("version", "", "version directory written by flight-import-ourairports (required)")
		maxBytes = fs.Int64("max-bytes", 0, "bound of the bytes read from the version (0: the default 256 MiB)")
	case "publish":
		snapshot = fs.String("snapshot", "", "snapshot id (manifest SHA-256) of an imported version (required)")
		actor = fs.String("actor", "", "who is doing this, recorded in the publication log")
	case "rollback":
		actor = fs.String("actor", "", "who is doing this, recorded in the publication log")
	case "status":
	default:
		fmt.Fprintf(stderr, "unknown command %q; use import, publish, rollback or status\n", cmd)
		return 2
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "positional arguments are not accepted")
		return 2
	}
	switch {
	case cmd == "import" && *version == "":
		fmt.Fprintln(stderr, "-version is required")
		return 2
	case cmd == "publish" && !snapshotRE.MatchString(*snapshot):
		fmt.Fprintln(stderr, "-snapshot must be the 64-character lowercase SHA-256 of a manifest")
		return 2
	}
	dsn := getenv("FLIGHT_DIRECTORY_IMPORT_DSN")
	if *dsnFile != "" {
		b, err := os.ReadFile(*dsnFile)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		dsn = strings.TrimSpace(string(b))
	}
	if dsn == "" {
		fmt.Fprintln(stderr, "set -dsn-file or FLIGHT_DIRECTORY_IMPORT_DSN to the importer connection string")
		return 2
	}
	store, err := airportdbimport.Open(dsn)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()

	var result any
	switch cmd {
	case "import":
		result, err = store.Import(ctx, *version, *maxBytes)
	case "publish":
		result, err = store.Publish(ctx, *snapshot, *actor)
	case "rollback":
		result, err = store.Rollback(ctx, *actor)
	case "status":
		result, err = store.Status(ctx)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(result); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
