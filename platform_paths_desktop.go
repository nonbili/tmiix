//go:build !android && !ios

package main

import (
	"os"
	"path/filepath"
)

func appConfigDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tmiix"), nil
}

func sshDirectory() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".ssh"), nil
}

func appHomeDir() (string, error) { return os.UserHomeDir() }

func identityPath(path, _ string) string { return expandHome(path) }

// storedIdentityFile returns the form of an identity file to keep in servers.json.
func storedIdentityFile(path string) string { return path }

func appLogDir() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tmiix"), nil
}
