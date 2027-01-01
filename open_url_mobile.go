//go:build android || ios

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// The Browser API of Wails runs xdg-open or open, which mobile apps cannot.
func openURL(url string) error {
	application.Mobile.OpenURL(url)
	return nil
}
