package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// startTestTmux makes plain tmux commands use a server of their own.
func startTestTmux(t *testing.T) func(args ...string) string {
	t.Helper()
	bin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	dir := t.TempDir()
	wrapper := fmt.Sprintf("#!/bin/sh\nexec %s -S %s/socket -f /dev/null \"$@\"\n", bin, dir)
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(wrapper), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("TMUX", "")
	tmux := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() { _ = exec.Command(filepath.Join(dir, "tmux"), "kill-server").Run() })
	return tmux
}

// attachTestTmux runs a tmux client in a terminal and returns that and its tty.
func attachTestTmux(t *testing.T, tmux func(args ...string) string, session string, cols uint16) (*os.File, string) {
	t.Helper()
	before := tmux("list-clients", "-F", "#{client_tty}")
	cmd := exec.Command("tmux", "attach-session", "-t", "="+session+":")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = terminal.Close()
	})
	go func() { _, _ = io.Copy(io.Discard, terminal) }()
	tty := ""
	eventually(t, "tmux did not attach", func() bool {
		for _, name := range strings.Fields(tmux("list-clients", "-F", "#{client_tty}")) {
			if !strings.Contains(before+"\n", name+"\n") {
				tty = name
			}
		}
		return tty != ""
	})
	return terminal, tty
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

func TestTmuxWindowActions(t *testing.T) {
	tmux := startTestTmux(t)
	const session = "work/it's a-b"
	tmux("new-session", "-d", "-s", session, "-x", "200", "-y", "50", "-n", "two words", "cat")
	tmux("set-option", "-g", "prefix", "C-g")
	tmux("split-window", "-h", "-t", "="+session+":", "cat")
	tmux("split-window", "-h", "-t", "="+session+":", "cat")
	tmux("new-window", "-t", "="+session+":", "-n", "single", "cat")

	_, tty1 := attachTestTmux(t, tmux, session, 200)
	_, tty2 := attachTestTmux(t, tmux, session, 200)

	// The command passes through a login shell, as it does with sshd.
	do := func(tty, action, arg string, zoom bool) *TmuxState {
		t.Helper()
		out, err := exec.Command("/bin/sh", "-c", tmuxActionCommand(tty, action, arg, zoom)).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", action, err, out)
		}
		state, err := parseTmuxState(string(out))
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	mark := func() string {
		return tmux("display-message", "-p", "-t", "="+session+":", "#{"+tmuxZoomMark+"}")
	}

	state := do(tty1, "", "", true)
	if len(state.Windows) != 2 || state.Prefix != "C-g" || state.Windows[0].Name != "two words" ||
		state.Windows[0].Panes != 3 || !state.Windows[1].Active || state.Windows[1].Zoomed {
		t.Fatalf("initial state = %+v", state)
	}
	first := state.Windows[0].ID
	if got := do(tty1, "window", first, true).Windows[0]; !got.Active || got.Last || !got.Zoomed || got.Pane != 2 || mark() != tty1 {
		t.Fatalf("selected window = %+v, mark %q", got, mark())
	}
	if got := do(tty1, "", "", false).Windows[1]; !got.Last || got.Name != "single" || got.Command != "cat" {
		t.Fatalf("last window = %+v", got)
	}
	for _, want := range []int{0, 1} {
		if got := do(tty1, "next", first, true).Windows[0]; got.Pane != want || !got.Zoomed {
			t.Fatalf("next pane = %+v, want pane %d zoomed", got, want)
		}
	}
	if got := do(tty2, "prev", first, true).Windows[0]; got.Pane != 0 || !got.Zoomed || mark() != tty2 {
		t.Fatalf("a new connection did not take over the zoom: %+v, mark %q", got, mark())
	}
	for _, stale := range [][2]string{{"unzoom", state.Windows[1].ID}, {"zoom", first}} {
		if got := do(tty2, stale[0], stale[1], false).Windows[0]; !got.Zoomed {
			t.Fatalf("stale %v changed the zoom: %+v", stale, got)
		}
	}
	if got := do(tty2, "unzoom", first, false).Windows[0]; got.Zoomed || mark() != "" {
		t.Fatalf("unzoomed = %+v, mark %q", got, mark())
	}
	// A zoom made by the user stays theirs.
	tmux("resize-pane", "-Z", "-t", "="+session+":")
	if got := do(tty2, "", "", true).Windows[0]; !got.Zoomed || mark() != "" {
		t.Fatalf("claimed the user's zoom: %+v, mark %q", got, mark())
	}
	tmux("resize-pane", "-Z", "-t", "="+session+":")
	// A swipe meant for another window, or in one with a single pane.
	second := state.Windows[1].ID
	pane := tmux("display-message", "-p", "-t", "="+session+":", "#{pane_id}")
	if got := do(tty2, "next", second, false); got.Switched || tmux("display-message", "-p", "-t", "="+session+":", "#{pane_id}") != pane {
		t.Fatalf("changed panes in the wrong window: %+v", got)
	}
	if got := do(tty2, "next", first, false); !got.Switched {
		t.Fatalf("did not report the pane switch: %+v", got)
	}
	if got := do(tty2, "window", second, false); !got.Switched || !got.Windows[1].Active {
		t.Fatalf("did not report the window switch: %+v", got)
	}
	if got := do(tty2, "next", second, false); got.Switched {
		t.Fatalf("reported a switch in a window with one pane: %+v", got)
	}
	if got := do(tty2, "window", first, false); got.Windows[0].Zoomed {
		t.Fatalf("expected an unzoomed window: %+v", got)
	}
	if got := do(tty2, "next", second, true); got.Switched || got.Windows[0].Zoomed {
		t.Fatalf("zoomed although the switch failed: %+v", got)
	}
	do(tty2, "window", second, false)
	if got := do(tty2, "window", "@999", true); got.Switched || !got.Windows[1].Active {
		t.Fatalf("reported a switch to a missing window: %+v", got)
	}

	// Zoomed here, then unzoomed and zoomed again with tmux itself: no longer ours.
	do(tty2, "window", first, true)
	if mark() != tty2 {
		t.Fatalf("mark = %q", mark())
	}
	tmux("resize-pane", "-Z", "-t", "="+session+":")
	eventually(t, "still marked", func() bool { return mark() == "" })
	tmux("resize-pane", "-Z", "-t", "="+session+":")
	if got := do(tty2, "", "", true).Windows[0]; !got.Zoomed || mark() != "" {
		t.Fatalf("kept the zoom after the user changed it: %+v, mark %q", got, mark())
	}

	// Back in the shell below tmux, the session is out of reach.
	tmux("detach-client", "-t", tty2)
	for _, action := range []string{"", "unzoom"} {
		if got := do(tty2, action, first, false); len(got.Windows) != 0 {
			t.Fatalf("%q without a client returned %+v", action, got)
		}
	}
	if got := do(tty1, "", "", false).Windows[0]; !got.Zoomed {
		t.Fatal("changed a session that the terminal has left")
	}
}

func TestAttachZooms(t *testing.T) {
	tmux := startTestTmux(t)
	tmux("new-session", "-d", "-s", "work", "-x", "200", "-y", "50", "cat")
	tmux("split-window", "-h", "-t", "=work:", "cat")
	attach := func(zoom bool) string {
		t.Helper()
		cmd := exec.Command("/bin/sh", "-c", unzoomAfter(remoteAttachCommand("work", zoom)))
		cmd.Env = append(os.Environ(), "TERM=xterm-256color")
		before := tmux("list-clients", "-F", "#{client_tty}")
		terminal, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 60, Rows: 30})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = terminal.Close()
			_ = cmd.Wait()
		})
		go func() { _, _ = io.Copy(io.Discard, terminal) }()
		tty := ""
		eventually(t, "tmux did not attach", func() bool {
			for _, name := range strings.Fields(tmux("list-clients", "-F", "#{client_tty}")) {
				if !strings.Contains(before+"\n", name+"\n") {
					tty = name
				}
			}
			return tty != ""
		})
		return tty
	}
	state := func() string {
		return tmux("display-message", "-p", "-t", "=work:", "#{window_zoomed_flag} #{"+tmuxZoomMark+"}")
	}

	plain := attach(false)
	if got := state(); got != "0" {
		t.Fatalf("zoomed without being asked: %q", got)
	}
	tmux("detach-client", "-t", plain)
	lost := attach(true)
	if got := state(); got != "1 "+lost {
		t.Fatalf("state = %q, want a zoom by %s", got, lost)
	}
	// Reconnected before the server noticed the lost connection.
	tty := attach(true)
	if got := state(); got != "1 "+tty {
		t.Fatalf("state = %q, want the zoom taken over by %s", got, tty)
	}
	tmux("detach-client", "-t", lost)
	time.Sleep(300 * time.Millisecond)
	if got := state(); got != "1 "+tty {
		t.Fatalf("state = %q after the lost connection ended", got)
	}
	tmux("detach-client", "-t", tty)
	eventually(t, "still zoomed", func() bool { return state() == "0" })
}

func TestUnzoomWhenTerminalEnds(t *testing.T) {
	for _, hangup := range []bool{false, true} {
		t.Run(fmt.Sprintf("hangup=%t", hangup), func(t *testing.T) {
			tmux := startTestTmux(t)
			tmux("new-session", "-d", "-s", "work", "-x", "200", "-y", "50", "cat")
			tmux("split-window", "-t", "=work:", "cat")
			tmux("new-window", "-t", "=work:", "cat")
			tmux("split-window", "-t", "=work:", "cat")
			tmux("resize-pane", "-Z", "-t", "=work:") // by the user
			tmux("select-window", "-t", "=work:0")
			tmux("new-session", "-d", "-s", "grouped", "-t", "=work")
			tmux("set-hook", "-gw", "window-layout-changed", "set-option -g @user hit")

			cmd := exec.Command("/bin/sh", "-c", unzoomAfter(remoteAttachCommand("work", false)))
			cmd.Env = append(os.Environ(), "TERM=xterm-256color")
			terminal, err := pty.Start(cmd)
			if err != nil {
				t.Fatal(err)
			}
			go func() {
				buf := make([]byte, 4096)
				for {
					if _, err := terminal.Read(buf); err != nil {
						return
					}
				}
			}()
			eventually(t, "tmux did not attach", func() bool { return tmux("list-clients", "-F", "#{client_tty}") != "" })
			tty := tmux("list-clients", "-F", "#{client_tty}")
			if out, err := exec.Command("/bin/sh", "-c", tmuxActionCommand(tty, "", "", true)).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			zooms := func() string {
				return tmux("list-windows", "-t", "=work:", "-F", "#{window_zoomed_flag}#{"+tmuxZoomMark+"}")
			}
			if got := zooms(); got != "1"+tty+"\n1" {
				t.Fatalf("zooms = %q", got)
			}
			if hangup {
				_ = terminal.Close()
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
			} else {
				tmux("detach-client", "-s", "=work")
			}
			err = cmd.Wait()
			if !hangup && err != nil {
				t.Errorf("clean detach: %v", err)
			}
			_ = terminal.Close()
			eventually(t, "still zoomed: "+zooms(), func() bool { return zooms() == "0\n1" })
			eventually(t, "left a hook behind", func() bool {
				return !strings.Contains(tmux("show-hooks", "-gw"), "tmiix")
			})
			tmux("set-option", "-g", "@user", "")
			tmux("split-window", "-t", "=work:", "cat")
			eventually(t, "broke the user's hook", func() bool { return tmux("show-options", "-gqv", "@user") == "hit" })
		})
	}
}

func TestActionsFitWindowToTerminal(t *testing.T) {
	tmux := startTestTmux(t)
	tmux("new-session", "-d", "-s", "work", "cat")
	tmux("new-window", "-t", "=work:", "cat")
	tmux("new-session", "-d", "-s", "other", "cat")

	desktop, _ := attachTestTmux(t, tmux, "work", 200)
	_, phone := attachTestTmux(t, tmux, "work", 50)
	width := func(window string) string {
		return tmux("display-message", "-p", "-t", "=work:"+window, "#{window_width}")
	}
	useDesktop := func() {
		t.Helper()
		for _, window := range []string{"1", "0"} {
			tmux("select-window", "-t", "=work:"+window)
			eventually(t, "the desktop did not take the window", func() bool {
				_, _ = desktop.WriteString("x")
				return width(window) == "200"
			})
		}
	}
	do := func(tty, action, arg string) {
		t.Helper()
		if out, err := exec.Command("/bin/sh", "-c", tmuxActionCommand(tty, action, arg, false)).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", action, err, out)
		}
	}

	useDesktop()
	do(phone, "", "") // polling leaves the desktop alone
	time.Sleep(200 * time.Millisecond)
	if got := width("0"); got != "200" {
		t.Fatalf("polling changed the width to %s", got)
	}
	do(phone, "fit", "")
	eventually(t, "coming into view did not fit the window", func() bool { return width("0") == "50" })
	useDesktop()
	do(phone, "window", tmux("display-message", "-p", "-t", "=work:1", "#{window_id}"))
	eventually(t, "selecting a window did not fit it", func() bool { return width("1") == "50" })

	// A terminal that went to another session stays there, and controls that one.
	tmux("switch-client", "-c", phone, "-t", "=other:")
	tmux("split-window", "-t", "=other:", "cat")
	tmux("split-window", "-t", "=work:", "cat")
	do(phone, "zoom", tmux("display-message", "-p", "-t", "=other:", "#{window_id}"))
	zoomed := func(session string) string {
		return tmux("display-message", "-p", "-t", "="+session+":", "#{window_zoomed_flag}")
	}
	if zoomed("other") != "1" || zoomed("work") != "0" {
		t.Errorf("zoomed other = %s, work = %s", zoomed("other"), zoomed("work"))
	}
	if got := tmux("list-clients", "-t", "=other:", "-F", "#{client_tty}"); got != phone {
		t.Fatalf("the terminal was moved back; clients of the other session: %q", got)
	}
}

func TestTmuxScriptsSurviveCsh(t *testing.T) {
	for _, script := range []string{tmuxActionScript, tmuxUnzoomScript, tmuxWindowFormat, remoteAttachCommand("x", false)} {
		if strings.ContainsAny(script, "!\n") {
			t.Errorf("script has a newline or exclamation mark: %s", script)
		}
	}
}

func TestExactSession(t *testing.T) {
	tmux := startTestTmux(t)
	tmux("new-session", "-d", "-s", "a.b", "cat")
	// Some versions of tmux replace the dot.
	session := tmux("list-sessions", "-F", "#{session_name}")
	tmux("new-session", "-d", "-s", session+"-other", "cat")
	tmux("has-session", "-t", exactSession(session))
	tmux("kill-session", "-t", exactSession(session))
	if out, err := exec.Command("tmux", "kill-session", "-t", exactSession(session)).CombinedOutput(); err == nil {
		t.Fatalf("killed another session: %s", out)
	}
	if got := tmux("list-sessions", "-F", "#{session_name}"); got != session+"-other" {
		t.Fatalf("sessions = %q", got)
	}
}
