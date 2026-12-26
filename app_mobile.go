//go:build android || ios

package main

import (
	"context"
	"errors"
	"time"
)

var errMobileLocal = errors.New("local terminals are unavailable on mobile")

// resumeCheckTimeout leaves time for a phone to wake its network, but finds a
// lost connection well before the regular keepalive does.
const resumeCheckTimeout = 4 * time.Second

func (a *App) IsTmuxAvailable() bool { return false }

func (a *App) ListSessions() ([]string, error) { return []string{}, nil }

func runLocalScript(context.Context, string) ([]byte, error) { return nil, errMobileLocal }

func (a *App) OpenShell(string) error { return errMobileLocal }

func (a *App) AttachSession(string, string) error { return errMobileLocal }

func (a *App) KillSession(string) error { return errMobileLocal }

func detectLocalTabSession(string) (string, error) { return "", nil }

func resolveLocalDropCwd(string, int) (string, error) { return "", errMobileLocal }

func readClipboardImage() ([]byte, string, error) { return nil, "", nil }

func openWithDefaultApp(string) error {
	return errors.New("opening local files is unavailable on mobile")
}

func sshAgentSocket() string { return "" }

func (a *App) addKeyToAgent(string, string) {}

func shutdownSSHAgent() {}
