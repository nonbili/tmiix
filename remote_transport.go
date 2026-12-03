package main

import (
	"context"
	"io"
)

type remoteTransport interface {
	run(ctx context.Context, server SSHServer, command string, prompt bool) ([]byte, error)
	open(ctx context.Context, server SSHServer, command string, owner string, size terminalSize) (terminalStream, error)
	// stream runs a shell script and feeds its stdin. OpenSSH uses a canonical
	// PTY, so callers send base64 text for binary payloads.
	stream(ctx context.Context, server SSHServer, script string, input io.Reader) ([]byte, error)
}

func (a *App) sshContext() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) remoteTransport() remoteTransport {
	a.sshBackendOnce.Do(func() {
		settings, _ := effectiveSettings()
		a.sshBackend = a.platformSSHTransport()
		if a.sshBackend == nil || settings.SSHBackend == "native" {
			a.sshBackend = &a.nativeSSH
			a.nativeSSH.prompt = a.passphrases.requestNative
			a.nativeSSH.trust = a.passphrases.requestHostTrust
		}
	})
	return a.sshBackend
}

func (a *App) IsNativeSSH() bool { return a.remoteTransport() == &a.nativeSSH }
