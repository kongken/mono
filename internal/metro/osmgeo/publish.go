package osmgeo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Publish writes the package into target, which must not exist yet. The files are
// written and synced in a private staging directory next to it, then one rename
// exposes the whole package, so a reader never sees half a build.
//
// The directory is self-contained and content-addressed: syncing it to an S3
// compatible bucket with any tool (rclone, the AWS CLI, a CI step) is the whole
// publication. This code holds no bucket name, no domain and no credential.
func (r *Result) Publish(target string) error {
	if r.Manifest == nil || len(r.Files) == 0 {
		return fmt.Errorf("%w: nothing to publish", ErrIncomplete)
	}
	return publishDir(target, r.Files)
}

func publishDir(target string, files map[string][]byte) error {
	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	parent, base := filepath.Dir(abs), filepath.Base(abs)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err == nil {
		return fmt.Errorf("output directory already exists: %s", abs)
	} else if !errors.Is(err, os.ErrNotExist) {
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
		// A package path is always relative and never escapes the directory; a
		// path that did would write outside the staging area.
		clean := filepath.Clean(filepath.FromSlash(name))
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			return fmt.Errorf("invalid package path %q", name)
		}
		full := filepath.Join(stage, clean)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := writeSynced(full, files[name]); err != nil {
			return err
		}
	}
	if err := syncTree(stage); err != nil {
		return err
	}
	// This is the commit point. Nothing fallible may follow it.
	return os.Rename(stage, abs)
}

func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// syncTree syncs every directory the package created, deepest first, so the
// rename cannot commit a directory whose entries are not on disk yet.
func syncTree(root string) error {
	var dirs []string
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	slices.Sort(dirs)
	slices.Reverse(dirs)
	for _, dir := range dirs {
		d, err := os.Open(dir)
		if err != nil {
			return err
		}
		syncErr := d.Sync()
		closeErr := d.Close()
		if syncErr != nil {
			return syncErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
