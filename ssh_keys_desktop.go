//go:build !android && !ios

package main

import "errors"

func cleanupPickedSSHKey(string) error { return nil }

func shareSSHKey(string) error { return errors.New("SSH public key sharing is available on Android") }
