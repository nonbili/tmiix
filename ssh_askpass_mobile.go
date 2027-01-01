//go:build android || ios

package main

// Mobile apps only have the native client.
type askpassServer struct{}

func (*askpassServer) close() {}

func (a *App) usesAskpass() bool { return false }

func runAskpass() bool { return false }
