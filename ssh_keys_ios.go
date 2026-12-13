//go:build ios

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func shareSSHKey(line string) error {
	payload, err := json.Marshal(map[string]string{"text": line})
	if err == nil {
		application.IOS.Share(string(payload))
	}
	return err
}

// cleanupPickedSSHKey removes the copy the document picker made in the app's
// temporary directory.
func cleanupPickedSSHKey(path string) error {
	root := filepath.Clean(os.TempDir())
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return err
	}
	return os.Remove(path)
}
