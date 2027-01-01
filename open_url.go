package main

import (
	"errors"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// OpenURL opens a web page in the system browser. The URL can come from
// terminal output, so anything but http and https is refused.
func (a *App) OpenURL(url string) error {
	url, err := webURL(url)
	if err != nil {
		return err
	}
	return openURL(url)
}

// urlEscaper encodes characters that web pages use in addresses, but that
// ValidateAndSanitizeURL refuses.
var urlEscaper = strings.NewReplacer(";", "%3B", "$", "%24", "|", "%7C", "`", "%60")

func webURL(url string) (string, error) {
	url = urlEscaper.Replace(url)
	url, err := application.ValidateAndSanitizeURL(url)
	if err != nil {
		return "", err
	}
	lower := strings.ToLower(url)
	if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
		return "", errors.New("only http and https links can be opened")
	}
	return url, nil
}
