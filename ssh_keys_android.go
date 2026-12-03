//go:build android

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
		application.Android.Share(string(payload))
	}
	return err
}

func cleanupPickedSSHKey(path string) error {
	dir, err := appConfigDir()
	if err != nil {
		return err
	}
	root := filepath.Join(filepath.Dir(dir), "cache", "wails-picker")
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return err
	}
	err = os.Remove(path)
	if parent := filepath.Dir(path); parent != root {
		_ = os.Remove(parent)
	}
	return err
}
