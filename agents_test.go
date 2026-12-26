package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testRule = "────────────────────────────────────────────\n"

func TestScreenState(t *testing.T) {
	claude := func(above, footer string) string {
		return above + "\n" + testRule + "❯ \n" + testRule + footer + "\n\n\n"
	}
	for _, c := range []struct {
		what, name, title, screen string
		want                      AgentState
	}{
		{"claude working", "claude", "✳ Task", claude("✽ Schlepping… (5s · ↓ 104 tokens)", "  ⏵⏵ auto mode on · esc to interrupt"), AgentWorking},
		{"claude working, footer cut off", "claude", "✳ Task", claude("* Improvising… (4s · ↓ 81 tokens)\n  ⎿  ☐ Next", "  ⏵⏵ auto mode"), AgentWorking},
		{"claude done", "claude", "✳ Task", claude("✻ Brewed for 14s · done 9:47 AM", "  ⏵⏵ auto mode on (shift+tab to cycle)"), AgentIdle},
		{"claude quoting others", "claude", "✳ Task", claude("● It shows \"esc to interrupt\" and then\n  ❯ 1. Yes\n  esc to cancel", "  ? for shortcuts"), AgentIdle},
		{"claude permission", "claude", "✳ Task", " Do you want to proceed?\n ❯ 1. Yes\n   2. No\n tab to amend · esc to cancel\n", AgentBlocked},
		{"claude question", "claude", "✳ Task", testRule + "  Red or blue?\n  ❯ 1. Red\n    2. Blue\n  ↑/↓ to navigate · enter to select · esc to cancel\n", AgentBlocked},
		{"codex working", "codex", "tmiix", claude("• Working (7s • esc to interrupt)\n  └ Tip: Start a fresh idea with /new.", "  GPT-6.2 Sol medium"), AgentWorking},
		{"codex working by title", "codex", "⠋ Task | tmiix", "", AgentWorking},
		{"codex approval", "codex", "[ ! ] Action Required | Task | tmiix", "", AgentBlocked},
		{"codex approval on screen", "codex", "tmiix", "› 1. Yes, proceed (y)\n  2. No\n  Press enter to confirm or esc to cancel\n", AgentBlocked},
		{"codex done", "codex", "Task | tmiix", claude("• The command completed successfully.", "  GPT-6.2 Sol medium"), AgentIdle},
		{"agy working", "agy", "fedora", claude("⣾ Running command... 4s", "esc to cancel    auto · Gemini Neon · medium"), AgentWorking},
		{"agy question", "agy", "fedora", "Question 1/1: Red or blue?\n> 1. Red\n  2. Blue\n  ↑/↓ Navigate · enter Select · esc Skip\nesc to cancel    auto\n", AgentBlocked},
		{"agy question by title", "agy", "⚑ 1 needs you · Antigravity CLI", "esc to cancel", AgentBlocked},
		{"agy done", "agy", "Antigravity CLI · Task", claude("  Got it — red.", "? for shortcuts    auto"), AgentIdle},
	} {
		if got := screenState(c.name, c.title, c.screen); got != c.want {
			t.Errorf("%s: got %s, want %s", c.what, got, c.want)
		}
	}
}

func TestAgentName(t *testing.T) {
	for _, c := range []struct{ command, app, title, want string }{
		{"claude", "", "", "claude"},
		{"2.1.358", "", "✳ Claude Code", "claude"},
		{"node", "", "✳ Claude Code", "claude"},
		{"2.1.100", "", "⠂ Task", "claude"},
		{"node", "", "⠐ Task", "claude"},
		{"node", "claude-code", "", "claude"},
		{"node", "codex", "", "codex"},
		{"node", "", "server", ""},
		{"zsh", "codex", "", ""},
	} {
		if got := agentName(c.command, c.app, c.title); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}

func TestListAgents(t *testing.T) {
	tmux := startTestTmux(t)
	list := func() []Agent {
		t.Helper()
		agents, err := (&App{}).ListAgents("")
		if err != nil {
			t.Fatal(err)
		}
		return agents
	}
	if agents := list(); len(agents) != 0 {
		t.Fatalf("without a server: %+v", agents)
	}

	// tmux goes by the name of the program.
	shell, err := filepath.EvalSymlinks("/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(shell)
	if err != nil {
		t.Fatal(err)
	}
	codex := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(codex, program, 0o700); err != nil {
		t.Fatal(err)
	}
	run := func(output string) string {
		return codex + ` -c 'printf "` + output + `"; read -r x'`
	}
	tmux("new-session", "-d", "-s", "work/it's a:b", "-x", "80", "-y", "20", "cat")
	// Before 3.9, tmux replaces the colon.
	session := tmux("list-sessions", "-F", "#{session_name}")
	tmux("split-window", "-t", "$0:", run(`› 1. Yes\nPress enter to confirm or esc to cancel\n`))
	ids := strings.Split(tmux("display-message", "-p", "-t", "$0:0.1", "#{session_id} #{window_id} #{pane_id}"), " ")
	sessionID, windowID, paneID := ids[0], ids[1], ids[2]
	want := Agent{
		Session:   session,
		SessionID: sessionID,
		Window:    0,
		WindowID:  windowID,
		Pane:      1,
		PaneID:    paneID,
		Name:      "codex",
		State:     AgentBlocked,
	}
	eventually(t, "no agent waiting on the screen", func() bool {
		agents := list()
		return len(agents) == 1 && agents[0] == want
	})

	// Move to pane 0.0 and another window, then verify SelectTmuxPane switches both window and pane.
	tmux("select-pane", "-t", "$0:0.0")
	tmux("new-window", "-t", "$0:")
	if got := tmux("display-message", "-p", "-t", "$0:", "#{window_index}.#{pane_index}"); got == "0.1" {
		t.Fatalf("expected to be on new window, got %s", got)
	}
	if err := (&App{}).SelectTmuxPane("", "", sessionID, windowID, paneID); err != nil {
		t.Fatalf("SelectTmuxPane: %v", err)
	}
	if got := tmux("display-message", "-p", "-t", "$0:", "#{window_index}.#{pane_index}"); got != "0.1" {
		t.Fatalf("after SelectTmuxPane: got %s, want 0.1", got)
	}

	// Verify zoom is preserved when switching panes (tmux 3.1+).
	var major, minor int
	version := strings.TrimPrefix(tmux("-V"), "tmux ")
	_, _ = fmt.Sscanf(strings.TrimPrefix(version, "next-"), "%d.%d", &major, &minor)
	if major > 3 || (major == 3 && minor >= 1) {
		tmux("select-pane", "-t", "$0:0.0")
		tmux("resize-pane", "-Z", "-t", "$0:0.0")
		if err := (&App{}).SelectTmuxPane("", "", sessionID, windowID, paneID); err != nil {
			t.Fatalf("SelectTmuxPane (zoomed): %v", err)
		}
		if got := tmux("display-message", "-p", "-t", "$0:", "#{window_index}.#{pane_index} #{window_zoomed_flag}"); got != "0.1 1" {
			t.Fatalf("after zoomed SelectTmuxPane: got %q, want %q", got, "0.1 1")
		}
		tmux("resize-pane", "-Z", "-t", "$0:0.1")
	}

	// Verify a grouped session switches only itself, not the original session.
	tmux("new-session", "-d", "-t", sessionID, "-s", "grouped")
	groupedID := tmux("display-message", "-p", "-t", "=grouped:", "#{session_id}")
	tmux("select-window", "-t", sessionID+":1")
	tmux("select-window", "-t", groupedID+":1")
	if err := (&App{}).SelectTmuxPane("", "", groupedID, windowID, paneID); err != nil {
		t.Fatalf("SelectTmuxPane (grouped): %v", err)
	}
	if got := tmux("display-message", "-p", "-t", groupedID+":", "#{window_index}.#{pane_index}"); got != "0.1" {
		t.Fatalf("grouped session after SelectTmuxPane: got %s, want 0.1", got)
	}
	if got := tmux("display-message", "-p", "-t", sessionID+":", "#{window_index}"); got != "1" {
		t.Fatalf("original session switched unexpectedly to window %s", got)
	}

	// Verify that passing the tab's tty sizes the target window to that client,
	// not a smaller client that used the window last.
	_, wideTTY := attachTestTmux(t, tmux, "grouped", 160)
	_, narrowTTY := attachTestTmux(t, tmux, session, 80)
	tmux("switch-client", "-E", "-c", narrowTTY, "-t", sessionID+":")
	tmux("select-window", "-t", sessionID+":0")
	tmux("switch-client", "-E", "-c", narrowTTY, "-t", sessionID+":")
	tmux("select-window", "-t", groupedID+":1")
	tmux("switch-client", "-E", "-c", wideTTY, "-t", groupedID+":")
	appWithTab := &App{tabs: map[string]*ptySession{"tab-wide": {ttyName: wideTTY}}}
	if err := appWithTab.SelectTmuxPane("", "tab-wide", groupedID, windowID, paneID); err != nil {
		t.Fatalf("SelectTmuxPane (client resize): %v", err)
	}
	if got := tmux("display-message", "-p", "-t", groupedID+":", "#{window_width}"); got != "160" {
		t.Fatalf("window width after SelectTmuxPane: got %s, want 160", got)
	}

	// Verify that if the tab's client switched to another session inside tmux,
	// SelectTmuxPane brings that client back to the target session.
	tmux("switch-client", "-E", "-c", wideTTY, "-t", sessionID+":")
	if err := appWithTab.SelectTmuxPane("", "tab-wide", groupedID, windowID, paneID); err != nil {
		t.Fatalf("SelectTmuxPane (client session switch): %v", err)
	}
	if got := tmux("display-message", "-p", "-c", wideTTY, "#{session_id}"); got != groupedID {
		t.Fatalf("client session after SelectTmuxPane: got %s, want %s", got, groupedID)
	}

	// Verify SelectTmuxPane fails if the pane moved to a different window or
	// if the tab's tty no longer has an attached tmux client.
	if err := (&App{}).SelectTmuxPane("", "", sessionID, "@999", paneID); err == nil {
		t.Fatal("expected error when pane window does not match")
	}
	detachedApp := &App{tabs: map[string]*ptySession{"tab-detached": {ttyName: "/dev/null"}}}
	if err := detachedApp.SelectTmuxPane("", "tab-detached", sessionID, windowID, paneID); err == nil {
		t.Fatal("expected error when tab tty has no attached tmux client")
	}

	for _, bad := range [][3]string{
		{"bad", windowID, paneID},
		{sessionID, "bad", paneID},
		{sessionID, windowID, "bad"},
	} {
		if err := (&App{}).SelectTmuxPane("", "", bad[0], bad[1], bad[2]); err == nil {
			t.Fatalf("expected error for invalid target %v", bad)
		}
	}

	// The report wins over the screen, which looks idle here.
	if major < 3 || major == 3 && minor < 9 {
		t.Skip("this tmux does not keep OSC 7501 reports")
	}
	tmux("new-session", "-d", "-s", "osc", run(`\033]7501;state=working:app=codex\007`))
	eventually(t, "report not used", func() bool {
		for _, agent := range list() {
			if agent.Session == "osc" {
				return agent.State == AgentWorking
			}
		}
		return false
	})
}
