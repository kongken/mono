package ourairports

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// Publish creates a new immutable version directory, never replacing a version.
// Cooperative writers serialize via an exclusive sibling lock directory. All
// files are synced and closed in a private staging directory before one rename
// exposes the version. No code in this package changes an active-version pointer.
func (r *Result) Publish(target string) error {
	if r.Report.Status != "ok" || len(r.Files) != 5 {
		return fmt.Errorf("cannot publish an incomplete or invalid import")
	}
	return publish(target, r.Files, writeSynced, os.Rename)
}

func publish(target string, files map[string][]byte, write func(string, []byte) error, rename func(string, string) error) error {
	target, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	parent, base := filepath.Dir(target), filepath.Base(target)
	lock := filepath.Join(parent, "."+base+".lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		return fmt.Errorf("reserve output version: %w", err)
	}
	defer os.Remove(lock)
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("output version already exists: %s", target)
	} else if !os.IsNotExist(err) {
		return err
	}
	stage, err := os.MkdirTemp(parent, "."+base+".tmp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if filepath.Base(name) != name {
			return fmt.Errorf("invalid output filename %q", name)
		}
		if err := write(filepath.Join(stage, name), files[name]); err != nil {
			return err
		}
	}
	dir, err := os.Open(stage)
	if err != nil {
		return err
	}
	syncErr, closeErr := dir.Sync(), dir.Close()
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	// This is the commit point. There are no fallible operations after it.
	return rename(stage, target)
}

func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return f.Close()
}
