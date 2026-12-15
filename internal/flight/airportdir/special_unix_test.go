//go:build unix

package airportdir_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kongken/mono/internal/flight/airportdir"
	"github.com/kongken/mono/internal/flight/airportdir/airportdirtest"
)

// loadBounded fails the test when Load does not return, instead of hanging the whole run.
func loadBounded(t *testing.T, dir string) (*airportdir.Directory, error) {
	t.Helper()
	type res struct {
		d   *airportdir.Directory
		err error
	}
	ch := make(chan res, 1)
	go func() { d, err := airportdir.Load(dir, 0); ch <- res{d, err} }()
	select {
	case r := <-ch:
		return r.d, r.err
	case <-time.After(10 * time.Second):
		t.Fatal("Load hangs")
		return nil, nil
	}
}

func TestLoadRefusesFIFOsWithoutHanging(t *testing.T) {
	for _, name := range []string{"report.json", "manifest.json", "airports.ndjson", "countries.ndjson", "regions.ndjson"} {
		t.Run(name, func(t *testing.T) {
			dir := airportdirtest.Write(t, small())
			path := filepath.Join(dir, name)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(path, 0o600); err != nil { // no writer will ever open it
				t.Skipf("mkfifo: %v", err)
			}
			d, err := loadBounded(t, dir)
			if err == nil || d != nil || !strings.Contains(err.Error(), "not a regular file") {
				t.Fatalf("Load = %v, %v", d, err)
			}
		})
	}
}

// A regular file swapped for a FIFO or an outside symlink after the type check but before the open
// is still refused, and still cannot block.
func TestLoadSurvivesAFileSwappedAfterTheCheck(t *testing.T) {
	outside := airportdirtest.Write(t, small())
	for name, swap := range map[string]func(path string) error{
		"fifo":    func(path string) error { return syscall.Mkfifo(path, 0o600) },
		"symlink": func(path string) error { return os.Symlink(filepath.Join(outside, "report.json"), path) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := airportdirtest.Write(t, small())
			restore := airportdir.SetBeforeOpenHook(func(file string) {
				if file != "report.json" {
					return
				}
				path := filepath.Join(dir, file)
				_ = os.Remove(path)
				if err := swap(path); err != nil {
					t.Error(err)
				}
			})
			defer restore()
			d, err := loadBounded(t, dir)
			if err == nil || d != nil {
				t.Fatalf("Load = %v, %v", d, err)
			}
		})
	}
}
