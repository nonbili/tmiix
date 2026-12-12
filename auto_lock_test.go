package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAutoLockAfterBackgroundTime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	app := NewApp()
	var now time.Duration
	app.autoLock.now = func() time.Duration { return now }

	app.appHidden(now)
	now += 5*time.Minute - time.Second
	app.appShown()
	if got := app.CheckAutoLock(); got != 0 {
		t.Fatalf("locked before the limit: generation %d", got)
	}

	now += time.Hour
	if got := app.CheckAutoLock(); got != 0 {
		t.Fatalf("locked in the foreground: generation %d", got)
	}

	app.appHidden(now)
	now += 5 * time.Minute
	if got := app.CheckAutoLock(); got != 1 {
		t.Fatalf("generation = %d, want 1", got)
	}
	now += time.Hour
	app.appShown()
	if got := app.CheckAutoLock(); got != 1 {
		t.Fatalf("locked twice for one background period: generation %d", got)
	}
}

func TestAutoLockCountsTimeBeforeHiddenWasHandled(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	app := NewApp()
	now := time.Hour
	app.autoLock.now = func() time.Duration { return now }

	// The process froze before it handled the event, so both arrive together.
	app.appHidden(now - 10*time.Minute)
	app.appShown()
	if got := app.CheckAutoLock(); got != 1 {
		t.Fatalf("generation = %d, want 1", got)
	}
}

func TestLockForgetsKeysAndConnections(t *testing.T) {
	const passphrase = "correct horse"
	fixture := startNativeSSHFixture(t, passphrase)
	app := NewApp()
	defer app.nativeSSH.close()
	prompts := 0
	app.nativeSSH.prompt = func(_ context.Context, _, _ string, open func(string) error) error {
		prompts++
		return open(passphrase)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := app.nativeSSH.client(ctx, fixture.server, "tab", true)
	if err != nil {
		t.Fatal(err)
	}
	app.LockNow()
	if err := client.Wait(); err == nil {
		t.Fatal("connection ended cleanly, want it closed by the lock")
	}
	if _, err := app.nativeSSH.client(ctx, fixture.server, "", false); err == nil {
		t.Fatal("reconnected without a passphrase after locking")
	}
	if _, err := app.nativeSSH.client(ctx, fixture.server, "tab", true); err != nil {
		t.Fatal(err)
	}
	if prompts != 2 {
		t.Fatalf("prompts = %d, want 2", prompts)
	}
}

func TestLockDiscardsKeyUnlockedByInterruptedAttempt(t *testing.T) {
	const passphrase = "correct horse"
	fixture := startNativeSSHFixture(t, passphrase)
	app := NewApp()
	defer app.nativeSSH.close()
	app.nativeSSH.prompt = func(_ context.Context, _, _ string, open func(string) error) error {
		app.LockNow()
		return open(passphrase)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := app.nativeSSH.client(ctx, fixture.server, "tab", true); err == nil {
		t.Fatal("connected although the app was locked during the attempt")
	}
	if len(app.nativeSSH.signers) != 0 {
		t.Fatal("cached a key after locking")
	}
}

func TestUIRestartClosesTabsButKeepsConnection(t *testing.T) {
	const passphrase = "correct horse"
	fixture := startNativeSSHFixture(t, passphrase)
	app := NewApp()
	defer app.nativeSSH.close()
	prompts := 0
	app.nativeSSH.prompt = func(_ context.Context, _, _ string, open func(string) error) error {
		prompts++
		return open(passphrase)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	open := func(context.Context, *ptySession, terminalSize) (terminalStream, string, int, error) {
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

func TestOperationInterruptedByLockDoesNotReconnect(t *testing.T) {
	// The key has no passphrase, so only the lock can stop a reconnect.
	fixture := startNativeSSHFixture(t, "")
	app := NewApp()
	defer app.nativeSSH.close()
	before := app.sshContext()
	if _, err := app.nativeSSH.run(before, fixture.server, "test-command", true); err != nil {
		t.Fatal(err)
	}
	app.LockNow()
	if _, err := app.nativeSSH.run(before, fixture.server, "test-command", true); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted operation: err = %v, want canceled", err)
	}
	if _, err := app.nativeSSH.run(app.sshContext(), fixture.server, "test-command", true); err != nil {
		t.Fatalf("new operation after the lock: %v", err)
	}
}

func TestAutoLockTimerUsesRemainingTime(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	app := NewApp()
	start := time.Now()
	app.autoLock.now = func() time.Duration { return time.Hour + time.Since(start) }

	app.appHidden(time.Hour - 5*time.Minute + 50*time.Millisecond)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		app.autoLock.mu.Lock()
		generation := app.autoLock.generation
		app.autoLock.mu.Unlock()
		if generation == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("did not lock when the remaining time ran out")
}
