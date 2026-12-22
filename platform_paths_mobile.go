//go:build android || ios

package main

import (
	"errors"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func appConfigDir() (string, error) {
	if dir := application.Mobile.StoragePath(); dir != "" {
		return dir, nil
	}
	return "", errors.New("app files directory is unavailable")
}

func appHomeDir() (string, error) { return appConfigDir() }

func sshDirectory() (string, error) {
	dir, err := appConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ssh"), nil
}

func identityPath(path, sshDir string) string {
	path = expandHome(path)
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(sshDir, path)
}

// storedIdentityFile returns the form of an identity file to keep in servers.json.
func storedIdentityFile(path string) string {
	dir, err := sshDirectory()
	if err != nil {
		return path
	}
	return portableIdentityFile(path, dir)
}

func appLogDir() (string, error) { return appConfigDir() }
