package main

import (
	"path/filepath"
	"regexp"
	"strings"
)

var iosContainer = regexp.MustCompile(`^.*/Containers/Data/Application/[^/]+/`)

// portableIdentityFile returns only the name of a key in sshDir, the app's own
// key directory on mobile. iOS can move the app's data to another container,
// for example when the app is updated, so a full path may stop working. path
// may be from an earlier container.
func portableIdentityFile(path, sshDir string) string {
	if !filepath.IsAbs(path) {
		return path
	}
	current := path
	if old, now := iosContainer.FindString(path), iosContainer.FindString(sshDir); old != "" && now != "" {
		current = now + strings.TrimPrefix(path, old)
	}
	dir, name := filepath.Split(filepath.Clean(current))
	if filepath.Clean(dir) != filepath.Clean(sshDir) {
		return path
	}
	// On its own, "none" means no key.
	if strings.EqualFold(name, "none") {
		return current
	}
	return name
}
