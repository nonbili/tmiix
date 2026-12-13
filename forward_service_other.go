//go:build !android || !cgo

package main

// keepForwardsAlive does nothing here: a desktop app keeps running in the
// background, and iOS suspends it whatever it asks.
func keepForwardsAlive(int, string) {}

func requestForwardNotifications() {}
