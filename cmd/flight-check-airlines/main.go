// Command flight-check-airlines validates a pilot airline seed file of the
// flight business and optionally prints it in canonical form. It reads only the
// file it is given: no network, no database, no clock. See docs/flight/airline-catalog.md.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/kongken/mono/internal/flight/airlines"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns the process exit code: 0 when the seed is valid, 1 when it breaks
// a rule and 2 on a usage, file or JSON error. Diagnostics go to stderr; with
// -canonical a valid seed is written to stdout in canonical form.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("flight-check-airlines", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "path of the airline seed JSON (required)")
	canonical := fs.Bool("canonical", false, "on success, write the canonical form of the seed to standard output")
	strict := fs.Bool("strict", false, "treat warnings (including a non-canonical file) as failures")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 || *input == "" {
		fmt.Fprintln(stderr, "usage: flight-check-airlines -input airlines.json [-canonical] [-strict]")
		return 2
	}
	data, err := os.ReadFile(*input)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	cat, warnings, err := airlines.Parse(data)
	var diag *airlines.DiagnosticsError
	switch {
	case errors.As(err, &diag):
		for _, d := range diag.Diagnostics {
			fmt.Fprintf(stderr, "error: %s: %s: %s\n", d.Path, d.Code, d.Message)
		}
		return 1
	case err != nil:
		var syn *json.SyntaxError
		if errors.As(err, &syn) {
			fmt.Fprintf(stderr, "%s: %v\n", *input, err)
		} else {
			fmt.Fprintln(stderr, err)
		}
		return 2
	}
	for _, w := range warnings {
		fmt.Fprintf(stderr, "warning: %s: %s: %s\n", w.Path, w.Code, w.Message)
	}
	if *canonical {
		out, err := airlines.Marshal(cat)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		if _, err := stdout.Write(out); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if *strict && len(warnings) > 0 {
		return 1
	}
	return 0
}
