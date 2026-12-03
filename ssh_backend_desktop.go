//go:build !android

package main

func (a *App) platformSSHTransport() remoteTransport { return openSSHTransport{app: a} }
