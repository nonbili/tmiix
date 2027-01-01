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

// sshContext returns a context that locking the app cancels. An operation must
// take it once at its start, so no part of it can reconnect after a lock.
func (a *App) sshContext() context.Context {
	a.sshCtxMu.Lock()
	defer a.sshCtxMu.Unlock()
	if a.sshCtx == nil {
		parent := a.ctx
		if parent == nil {
			parent = context.Background()
		}
		a.sshCtx, a.cancelSSHCtx = context.WithCancel(parent)
	}
	return a.sshCtx
}

func (a *App) cancelSSHOperations() {
	a.sshCtxMu.Lock()
	defer a.sshCtxMu.Unlock()
	if a.cancelSSHCtx != nil {
		a.cancelSSHCtx()
	}
	a.sshCtx, a.cancelSSHCtx = nil, nil
}

func (a *App) remoteTransport() remoteTransport {
	a.sshBackendOnce.Do(func() {
		settings, _ := effectiveSettings()
		a.sshBackend = a.platformSSHTransport()
		if a.sshBackend == nil || settings.SSHBackend == "native" {
			a.sshBackend = &a.nativeSSH
			a.nativeSSH.prompt = a.unlockSSHKey
			a.nativeSSH.unlocked = a.startWaitingForwards
			a.nativeSSH.trust = a.passphrases.requestHostTrust
		}
	})
	return a.sshBackend
}

func (a *App) IsNativeSSH() bool { return a.remoteTransport() == &a.nativeSSH }
