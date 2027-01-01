package main

import "testing"

func TestWebURL(t *testing.T) {
	for _, url := range []string{"https://example.com/a?b=c&d=e#f", "http://localhost:8080", "HTTPS://example.com"} {
		if _, err := webURL(url); err != nil {
			t.Errorf("%q refused: %v", url, err)
		}
	}
	if got, err := webURL("https://example.com/a;b?c=$d|e`"); err != nil || got != "https://example.com/a%3Bb?c=%24d%7Ce%60" {
		t.Errorf("got %q, %v", got, err)
	}
	for _, url := range []string{"", "example.com", "javascript:alert(1)", "file:///etc/passwd", "intent://x#Intent;end", "tel:123", "https:", "--help"} {
		if got, err := webURL(url); err == nil {
			t.Errorf("%q accepted as %q", url, got)
		}
	}
}
