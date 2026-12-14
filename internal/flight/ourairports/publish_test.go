package ourairports

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func assertVersion(t *testing.T, path string, expected *Result) {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil || len(entries) != len(expected.Files) {
		t.Fatalf("incomplete version: %v %v", entries, err)
	}
	for name, want := range expected.Files {
		got, err := os.ReadFile(filepath.Join(path, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("changed or missing %s: %v", name, err)
		}
	}
}

func TestPublishFailureAndRetry(t *testing.T) {
	r := buildFixture(t)
	root := t.TempDir()
	old := filepath.Join(root, "old")
	if err := r.Publish(old); err != nil {
		t.Fatal(err)
	}
	for _, failure := range []string{"write", "rename"} {
		t.Run(failure, func(t *testing.T) {
			target := filepath.Join(root, "next-"+failure)
			write := writeSynced
			rename := os.Rename
			if failure == "write" {
				count := 0
				write = func(path string, data []byte) error {
					count++
					if count == 2 {
						return errors.New("injected disk full after first file")
					}
					return writeSynced(path, data)
				}
			} else {
				rename = func(string, string) error { return errors.New("injected rename failure") }
			}
			if err := publish(target, r.Files, write, rename); err == nil {
				t.Fatal("failure ignored")
			}
			if _, err := os.Lstat(target); !os.IsNotExist(err) {
				t.Fatal("partial version exposed", err)
			}
			assertVersion(t, old, r)
			entries, err := os.ReadDir(root)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), ".") {
					t.Fatal("stale lock or staging directory", entry.Name())
				}
			}
			if err := r.Publish(target); err != nil {
				t.Fatal("failed import could not be retried", err)
			}
			assertVersion(t, target, r)
		})
	}
	if err := r.Publish(old); err == nil {
		t.Fatal("existing version overwritten")
	}
	assertVersion(t, old, r)
	bad, err := Build(mapWithDamagedAirports(t))
	if err == nil {
		t.Fatal("bad input accepted")
	}
	if err := bad.Publish(old); err == nil {
		t.Fatal("rejected input published")
	}
	assertVersion(t, old, r)
}

func mapWithDamagedAirports(t *testing.T) map[string]Input {
	inputs := fixture(t)
	in := inputs["airports"]
	in.CSV = append(in.CSV, []byte("broken,row\n")...)
	inputs["airports"] = in
	return inputs
}

func TestPublishConcurrentProcesses(t *testing.T) {
	r := buildFixture(t)
	target := filepath.Join(t.TempDir(), "version")
	const count = 6
	var wg sync.WaitGroup
	errs := make(chan error, count)
	start := make(chan struct{})
	for range count {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			cmd := exec.Command(os.Args[0], "-test.run=^TestPublishChild$")
			cmd.Env = append(os.Environ(), "OURAIRPORTS_TEST_TARGET="+target)
			errs <- cmd.Run()
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("%d processes succeeded, want exactly one", success)
	}
	assertVersion(t, target, r)
}

func TestPublishChild(t *testing.T) {
	target := os.Getenv("OURAIRPORTS_TEST_TARGET")
	if target == "" {
		return
	}
	if err := buildFixture(t).Publish(target); err != nil {
		os.Exit(1)
	}
}

func TestPublishRefusesExistingPathsAndLock(t *testing.T) {
	r := buildFixture(t)
	root := t.TempDir()
	for _, kind := range []string{"file", "directory", "symlink", "lock"} {
		t.Run(kind, func(t *testing.T) {
			target := filepath.Join(root, kind)
			var err error
			switch kind {
			case "file":
				err = os.WriteFile(target, []byte("original"), 0o600)
			case "directory":
				err = os.Mkdir(target, 0o700)
			case "symlink":
				err = os.Symlink("absent", target)
			case "lock":
				err = os.Mkdir(filepath.Join(root, ".lock.lock"), 0o700)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Publish(target); err == nil {
				t.Fatal("existing output/reservation accepted")
			}
			if kind == "file" {
				b, _ := os.ReadFile(target)
				if string(b) != "original" {
					t.Fatal("old file changed")
				}
			}
		})
	}
}
