//go:build !linux || android

package main

func platformAppIcon() []byte {
	return nil
}
