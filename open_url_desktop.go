//go:build !android && !ios

package main

import "github.com/wailsapp/wails/v3/pkg/application"

func openURL(url string) error {
	return application.Get().Browser.OpenURL(url)
}
