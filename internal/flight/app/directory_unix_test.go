//go:build unix

package app_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/kongken/mono/internal/flight/airportdir/airportdirtest"
)

// fifoVersion is a valid version whose report.json is a FIFO that no process will ever write to.
func fifoVersion(t *testing.T) string {
	t.Helper()
	dir := airportdirtest.Write(t, airportdirtest.Standard())
	path := filepath.Join(dir, "report.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	return dir
}
