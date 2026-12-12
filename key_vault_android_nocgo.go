//go:build android && !cgo

package main

// Bindings are generated without cgo.
func newKeyVault() keyVault { return nil }
