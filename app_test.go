//go:build !android && !ios

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestExtendPathAppendsMissingDirsOnly(t *testing.T) {
	sep := string(os.PathListSeparator)
	t.Setenv("PATH", "/usr/bin"+sep+"/opt/homebrew/bin")

	extendPath([]string{"/opt/homebrew/bin", "/usr/local/bin"})

	want := "/usr/bin" + sep + "/opt/homebrew/bin" + sep + "/usr/local/bin"
	if got := os.Getenv("PATH"); got != want {
		t.Fatalf("PATH = %q, want %q", got, want)
	}
}

func TestStartTabReplacesExistingSessionForSameTabID(t *testing.T) {
	app := NewApp()
	cmd1 := longRunningShell()
	if err := app.startTab("tab-1", cmd1, false, "", false); err != nil {
		t.Fatal(err)
	}

	app.mu.Lock()
	first := app.tabs["tab-1"]
	firstGen := first.gen
	app.mu.Unlock()

	cmd2 := longRunningShell()
	if err := app.startTab("tab-1", cmd2, false, "", false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		app.CloseTab("tab-1")
	})

	if !waitForProcessExit(cmd1, time.Second) {
		t.Fatal("expected replaced tab process to exit")
	}

	app.mu.Lock()
	current := app.tabs["tab-1"]
	app.mu.Unlock()
	if current == nil {
		t.Fatal("expected replacement session to remain registered")
	}
	if current.gen == firstGen {
		t.Fatalf("expected replacement generation to change, got %d", current.gen)
	}
	if current.pid != cmd2.Process.Pid {
		t.Fatal("expected registered session to be the replacement command")
	}
}

func TestDetectTabSessionUnknownTab(t *testing.T) {
	app := NewApp()

	name, err := app.DetectTabSession("does-not-exist")
	if err != nil {
		t.Fatal(err)
	}
	if name != "" {
		t.Fatalf("DetectTabSession = %q, want empty", name)
	}
}

func TestDetectTabSessionPlainShellReturnsEmpty(t *testing.T) {
	app := NewApp()
	if err := app.startTab("tab-shell", longRunningShell(), false, "", false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.CloseTab("tab-shell") })

	name, err := app.DetectTabSession("tab-shell")
	if err != nil {
		t.Fatal(err)
	}
	if name != "" {
		t.Fatalf("DetectTabSession = %q, want empty for a tab with no tmux client", name)
	}
}

// TestDetectTabSessionMatchesAttachedClient covers the bug this method fixes:
// a shell tab where the user (or an external script) ran `tmux new-session`
// directly, rather than through tmiix's own attach flow, must still be
// recognized as carrying that session so actions like "kill session" work.
//
// This registers the ptySession directly (skipping startTab's `go
// a.readTab(...)`) because that reader goroutine calls into the Wails
// runtime's EventsEmit on process exit, which calls log.Fatal (aborting the
// whole test binary) when App.ctx hasn't been wired up by a real Wails
// lifecycle — as it isn't in these unit tests. DetectTabSession itself only
// reads from a.tabs, so it doesn't need the reader goroutine running.
func TestDetectTabSessionMatchesAttachedClient(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not available")
	}

	app := NewApp()
	sessionName := fmt.Sprintf("tmiix-test-%d", time.Now().UnixNano())
	cmd := exec.Command("tmux", "new-session", "-s", sessionName)
	cmd.Env = termEnv()
	stream, ttyName, err := openProcessTerminal(cmd, terminalSize{})
	if err != nil {
		t.Fatal(err)
	}

	app.mu.Lock()
	app.tabs["tab-tmux"] = &ptySession{stream: stream, ttyName: ttyName, pid: cmd.Process.Pid}
	app.mu.Unlock()
	t.Cleanup(func() {
		_ = exec.Command("tmux", "kill-session", "-t", sessionName).Run()
		_ = stream.Close()
	})

	deadline := time.Now().Add(2 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		name, err := app.DetectTabSession("tab-tmux")
		if err != nil {
			t.Fatal(err)
		}
		if name == sessionName {
			got = name
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got != sessionName {
		t.Fatalf("DetectTabSession = %q, want %q", got, sessionName)
	}
}

func longRunningShell() *exec.Cmd {
	return exec.Command("sh", "-c", "trap 'exit 0' TERM; while :; do sleep 1; done")
}

// waitForProcessExit polls for the process's death via a signal-0 liveness
// check rather than cmd.ProcessState, which is only populated when the test
// itself calls exec.Cmd's Wait().
func waitForProcessExit(cmd *exec.Cmd, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cmd.Process.Signal(syscall.Signal(0)) != nil {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cmd.Process.Signal(syscall.Signal(0)) != nil
}

// TestFilterRemoteTTYMarker covers the handshake that makes "kill session"
// work on ssh tabs: the remote login shell reports its tty in an OSC marker,
// which must be recorded and stripped from what the terminal view sees, even
// when it arrives split across pty reads.
func TestFilterRemoteTTYMarker(t *testing.T) {
	app := NewApp()
	s := &ptySession{serverName: "box"}

	marker := "\033]1337;tmiix-tty=/dev/pts/7\007"
	chunks := []string{"before" + marker[:10], marker[10:] + "after"}
	var out []byte
	for _, chunk := range chunks {
		out = append(out, app.filterRemoteTTYMarker(s, []byte(chunk))...)
	}

	if string(out) != "beforeafter" {
		t.Fatalf("forwarded output = %q, want %q", string(out), "beforeafter")
	}
	if s.remoteTTY != "/dev/pts/7" {
		t.Fatalf("remoteTTY = %q, want /dev/pts/7", s.remoteTTY)
	}
	if !s.ttyDone {
		t.Fatal("expected scanning to stop once the marker was found")
	}
}

func TestFilterRemoteTTYMarkerGivesUpAfterLimit(t *testing.T) {
	app := NewApp()
	s := &ptySession{serverName: "box"}

	noise := strings.Repeat("x", remoteTTYScanLimit+1)
	out, _ := app.filterTabOutput("tab1", s, []byte(noise))
	if string(out) != noise {
		t.Fatalf("forwarded %d bytes, want all %d passed through", len(out), len(noise))
	}
	if !s.ttyDone {
		t.Fatal("expected scanning to stop once past the byte limit")
	}
}

func TestSessionForClientTTY(t *testing.T) {
	out := "/dev/pts/1 other\n/dev/pts/7 repo/hibi\n"
	if got := sessionForClientTTY(out, "/dev/pts/7"); got != "repo/hibi" {
		t.Fatalf("sessionForClientTTY = %q, want repo/hibi", got)
	}
	if got := sessionForClientTTY(out, "/dev/pts/9"); got != "" {
		t.Fatalf("sessionForClientTTY = %q, want empty for an unattached tty", got)
	}
}

func TestNewTabStartsWithTheSizeOfOtherTabs(t *testing.T) {
	app := NewApp()
	if err := app.ResizeTab("old", 52, 30); err != nil {
		t.Fatal(err)
	}
	var got terminalSize
	failed := errors.New("stop here")
	err := app.openTab("new", "", false, false, func(_ context.Context, _ *ptySession, size terminalSize) (terminalStream, string, int, error) {
		got = size
		return nil, "", 0, failed
	})
	if !errors.Is(err, failed) || got != (terminalSize{cols: 52, rows: 30}) {
		t.Fatalf("size = %+v, error = %v", got, err)
	}
	if len(app.tabSizes) != 0 {
		t.Fatalf("kept sizes of tabs that never opened: %v", app.tabSizes)
	}
}

func TestEndedSessionDoesNotMatchAnother(t *testing.T) {
	tmux := startTestTmux(t)
	tmux("new-session", "-d", "-s", "dev-2")
	if err := (&App{}).KillSession("dev"); err == nil {
		t.Error("KillSession of an ended session succeeded")
	}
	if got := tmux("list-sessions", "-F", "#{session_name}"); !strings.Contains(got, "dev-2") {
		t.Fatalf("dev-2 was killed, sessions: %q", got)
	}
	if out, err := exec.Command("/bin/sh", "-c", remoteAttachCommand("dev", false)).CombinedOutput(); err == nil || strings.Contains(string(out), "tmiix-tty") {
		t.Errorf("attached to another session: %v %q", err, out)
	}
	if err := (&App{}).KillSession("dev-2"); err != nil {
		t.Errorf("KillSession: %v", err)
	}
}
