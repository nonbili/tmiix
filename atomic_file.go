package main

import (
	"os"
	"path/filepath"
)

// writeFileAtomic replaces the contents of path in one step, so a crash or a
// full disk leaves the old file. It follows symlinks, for people who keep their
// config elsewhere, and keeps the permissions of an existing file.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	// The dot hides it from the lists of snippets.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmiix-tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(perm)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
