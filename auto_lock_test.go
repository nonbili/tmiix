package main

import (
	"context"
	"testing"
	"time"
)

func TestUIRestartClosesTabsButKeepsConnection(t *testing.T) {
	const passphrase = "correct horse"
	fixture := startNativeSSHFixture(t, passphrase)
	app := NewApp()
	defer app.nativeSSH.close()
	prompts := 0
	app.nativeSSH.prompt = func(context.Context, string, string) (string, error) {
		prompts++
		return passphrase, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	open := func(context.Context, terminalSize) (terminalStream, string, int, error) {
		stream, err := app.nativeSSH.open(ctx, fixture.server, "interactive", "tab", terminalSize{cols: 102, rows: 33})
		return stream, "", 0, err
	}
	if err := app.openTab("tab", "alias", false, false, open); err != nil {
		t.Fatal(err)
	}
	stream := app.tabs["tab"].stream

	app.uiRestarted()
	if len(app.tabs) != 0 {
		t.Fatalf("%d tabs left after the UI restarted", len(app.tabs))
	}
	if _, err := stream.Write([]byte("x")); err == nil {
		t.Fatal("the old tab's terminal is still open")
	}
	if err := app.openTab("tab", "alias", false, false, open); err != nil {
		t.Fatal(err)
	}
	if prompts != 1 {
		t.Fatalf("prompts = %d, want 1", prompts)
	}
}
