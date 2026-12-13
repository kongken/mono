// Command flight-import-airports turns a local OurAirports airports.csv into the
// pilot airport catalog JSON of the flight business. It reads only the file it
// is given: no network, no database, no clock. See docs/flight/airport-catalog.md.
package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kongken/mono/internal/flight/catalog"
)

// defaultAirports is the pilot list used when no airports are selected: Hong
// Kong, Shenzhen and Guangzhou plus a few destinations (the "pilot" preset).
// Membership says nothing about whether any route to or from these airports exists.
var defaultAirports, _ = catalog.PresetAirports(catalog.PresetPilot)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns the process exit code: 0 on success, 1 when the import fails and
// 2 on a usage or input error.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("flight-import-airports", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "path of the local OurAirports airports.csv (required)")
	output := fs.String("output", "", "path of the JSON file to write (default: standard output)")
	preset := fs.String("preset", "", "named airport range: "+strings.Join(catalog.PresetNames(), " or ")+"; combined with -airports and -airports-file (default range: pilot, only when none of the three is given)")
	airports := fs.String("airports", "", "comma-separated IATA codes to import (default: "+strings.Join(defaultAirports, ",")+")")
	airportsFile := fs.String("airports-file", "", "file with one IATA code per line; blank lines and # comments are ignored; combined with -airports")
	version := fs.String("source-version", "", "upstream release identifier of the snapshot, only if there is evidence of one")
	snapshot := fs.String("snapshot-date", "", "date (YYYY-MM-DD) the snapshot represents, if known")
	retrieved := fs.String("retrieved-at", "", "date (YYYY-MM-DD) the file was downloaded, if you want it recorded")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "unexpected arguments: %s\n", strings.Join(fs.Args(), " "))
		return 2
	}
	if *input == "" {
		fmt.Fprintln(stderr, "-input is required")
		return 2
	}

	var codes []string
	if *preset != "" {
		presetCodes, ok := catalog.PresetAirports(*preset)
		if !ok {
			fmt.Fprintf(stderr, "unknown -preset %q (known: %s)\n", *preset, strings.Join(catalog.PresetNames(), ", "))
			return 2
		}
		codes = append(codes, presetCodes...)
	}
	if *airports != "" {
		codes = append(codes, strings.Split(*airports, ",")...)
	}
	if *airportsFile != "" {
		fromFile, err := readAirportsFile(*airportsFile)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		codes = append(codes, fromFile...)
	}
	if *preset == "" && *airports == "" && *airportsFile == "" {
		codes = defaultAirports
	}

	data, err := os.ReadFile(*input)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	result, err := catalog.Import(data, catalog.Options{
		Airports: codes, SourceVersion: *version, SnapshotDate: *snapshot, RetrievedAt: *retrieved,
	})
	if err != nil {
		var de *catalog.DiagnosticsError
		if errors.As(err, &de) {
			for _, d := range de.Diagnostics {
				fmt.Fprintf(stderr, "error: %s %s: %s\n", d.IATACode, d.Code, d.Message)
			}
			fmt.Fprintf(stderr, "no output written: %d airport error(s)\n", len(de.Diagnostics))
			return 1
		}
		fmt.Fprintln(stderr, err)
		return 2
	}
	out, err := result.Marshal()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	for _, d := range result.Warnings {
		fmt.Fprintf(stderr, "warning: %s %s: %s\n", d.IATACode, d.Code, d.Message)
	}
	if *output == "" {
		if _, err := stdout.Write(out); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if err := writeFileAtomic(*output, out); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// Seams for the failure tests; production uses the os functions.
var (
	writeTemp  = func(f *os.File, data []byte) error { _, err := f.Write(data); return err }
	renameFile = os.Rename
)

// writeFileAtomic replaces path with data without ever exposing a partial or
// truncated file: the bytes go to a temporary file in the same directory, are
// synced and closed, and only then renamed over path. On any failure the
// temporary file is removed and the previous file keeps its bytes.
func writeFileAtomic(path string, data []byte) (err error) {
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	// existing is the permission of the regular file being replaced, if any.
	var existing *os.FileMode
	if info, statErr := os.Stat(path); statErr == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s exists and is not a regular file", path)
		}
		perm := info.Mode().Perm()
		existing = &perm
	}
	// A replacement is created with the permissions of the file it replaces, which
	// the kernel filters through the umask: from the moment it exists it is no more
	// accessible than that file, so a private snapshot is never written into a
	// group- or world-readable temporary file. A new file is created as 0644.
	createMode := os.FileMode(0o644)
	if existing != nil {
		createMode = *existing
	}
	tmp, err := createTemp(dir, base, createMode)
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close() // already closed on most paths; the error is irrelevant here
			_ = os.Remove(tmpName)
		}
	}()
	if err = writeTemp(tmp, data); err != nil {
		return err
	}
	if existing != nil {
		// Replacing a file keeps its permissions: a restrictive umask may have made
		// the temporary file narrower than the original, so restore the original
		// before it takes the original's place. A new file keeps what creating it
		// gave it (0644 filtered by the caller's umask), so a restrictive umask is
		// never widened.
		if err = tmp.Chmod(*existing); err != nil {
			return err
		}
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return renameFile(tmpName, path)
}

// createTemp exclusively creates a uniquely named file next to the target with
// the given permissions. The kernel applies the process umask to them, as it
// would for a file created directly, so the file is never more accessible than
// mode; the process-wide umask is neither read nor changed.
func createTemp(dir, base string, mode os.FileMode) (*os.File, error) {
	for range 100 {
		var suffix [8]byte
		if _, err := rand.Read(suffix[:]); err != nil {
			return nil, err
		}
		name := filepath.Join(dir, "."+base+".tmp-"+hex.EncodeToString(suffix[:]))
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, mode)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		return f, err
	}
	return nil, fmt.Errorf("cannot create a temporary file next to %s", dir+base)
}

func readAirportsFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var codes []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		if line = strings.TrimSpace(line); line != "" {
			codes = append(codes, line)
		}
	}
	return codes, sc.Err()
}
