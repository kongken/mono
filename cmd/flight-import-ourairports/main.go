// Command flight-import-ourairports imports three explicit local CSV files into
// a new independent offline version. It never downloads data or calls a service.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/kongken/mono/internal/flight/ourairports"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("flight-import-ourairports", flag.ContinueOnError)
	fs.SetOutput(stderr)
	paths := map[string]*string{}
	dates := map[string]*string{}
	for _, name := range []string{"airports", "countries", "regions"} {
		paths[name] = fs.String(name, "", "local "+name+".csv (required)")
		dates[name] = fs.String(name+"-retrieved-at", "", "explicit download date for "+name+" (overrides -retrieved-at)")
	}
	retrieved := fs.String("retrieved-at", "", "explicit download date YYYY-MM-DD for all three tables")
	output := fs.String("output", "", "new version directory; parent must exist (required)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 || *output == "" {
		fmt.Fprintln(stderr, "-output is required; positional arguments are not accepted")
		return 2
	}
	inputs := map[string]ourairports.Input{}
	for _, name := range []string{"airports", "countries", "regions"} {
		if *paths[name] == "" {
			fmt.Fprintf(stderr, "-%s is required\n", name)
			return 2
		}
		data, err := os.ReadFile(*paths[name])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		date := *dates[name]
		if date == "" {
			date = *retrieved
		}
		inputs[name] = ourairports.Input{CSV: data, RetrievedAt: date}
	}
	result, err := ourairports.Build(inputs)
	if result != nil {
		report, marshalErr := result.Report.JSON()
		if marshalErr != nil {
			fmt.Fprintln(stderr, marshalErr)
			return 1
		}
		// Emit the report before publishing: a broken report sink must not
		// produce a version while the process reports failure.
		if _, writeErr := stdout.Write(report); writeErr != nil {
			fmt.Fprintln(stderr, writeErr)
			return 1
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if err := result.Publish(*output); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
