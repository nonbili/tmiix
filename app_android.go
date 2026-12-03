//go:build android

package main

import "errors"

var errAndroidLocal = errors.New("local terminals are unavailable on Android")

func (a *App) startPlatform() {}

func (a *App) IsTmuxAvailable() bool { return false }

func (a *App) ListSessions() ([]string, error) { return []string{}, nil }

func (a *App) OpenShell(string) error { return errAndroidLocal }

func (a *App) AttachSession(string, string) error { return errAndroidLocal }

func (a *App) KillSession(string) error { return errAndroidLocal }

func detectLocalTabSession(string) (string, error) { return "", nil }

func resolveLocalDropCwd(string, int) (string, error) { return "", errAndroidLocal }

func readClipboardImage() ([]byte, string, error) { return nil, "", nil }

func openWithDefaultApp(string) error {
	return errors.New("opening local files is unavailable on Android")
}

func sshAgentSocket() string { return "" }

func (a *App) addKeyToAgent(string, string) {}

func shutdownSSHAgent() {}
