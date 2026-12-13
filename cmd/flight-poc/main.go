// Command flight-poc runs the offline route-resilience analysis of the flight
// business on one input file and prints the report. It reads only that file: no
// network, no database, no clock. See docs/flight/poc.md.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/kongken/mono/internal/flight/poc"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns the process exit code: 0 when a report was written (routes with too
// little data are reported as undetermined and are not failures) and 2 on a usage,
// file or input error. Errors go to stderr; nothing is written to stdout then.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("flight-poc", flag.ContinueOnError)
	fs.SetOutput(stderr)
	in := fs.String("in", "", "path of the input JSON (required)")
	format := fs.String("format", "json", "report format: json or text")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 || *in == "" || (*format != "json" && *format != "text") {
		fmt.Fprintln(stderr, "usage: flight-poc -in input.json [-format json|text]")
		return 2
	}
	data, err := os.ReadFile(*in)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	input, err := poc.ParseInput(data)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", *in, err)
		return 2
	}
	report := poc.Analyze(input)
	var out []byte
	if *format == "text" {
		out = []byte(report.Text())
	} else if out, err = report.JSON(); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if _, err := stdout.Write(out); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	return 0
}
