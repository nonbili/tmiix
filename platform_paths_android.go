//go:build android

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
	return "", errors.New("Android app files directory is unavailable")
}

func appHomeDir() (string, error) { return appConfigDir() }

func sshDirectory() (string, error) {
	dir, err := appConfigDir()
	if err != nil {
		return "", err
	}
	// TODO: Add in-app private key import and an explicit host trust prompt.
	return filepath.Join(dir, "ssh"), nil
}

func identityPath(path, sshDir string) string {
	path = expandHome(path)
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(sshDir, path)
}

func appLogDir() (string, error) { return appConfigDir() }
