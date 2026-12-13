//go:build android || ios

package main

func (a *App) platformSSHTransport() remoteTransport { return nil }
