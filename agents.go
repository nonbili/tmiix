package main

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Agent is a coding agent in a tmux pane.
type Agent struct {
	Session string     `json:"session"`
	Window  int        `json:"window"`
	Pane    int        `json:"pane"`
	Name    string     `json:"name"`
	State   AgentState `json:"state"`
}

type AgentState string

const (
	AgentWorking AgentState = "working"
	AgentBlocked AgentState = "blocked" // needs the user to go on
	AgentIdle    AgentState = "idle"    // waits for the next prompt
)

// Agents can report their state with OSC 7501. tmux keeps that since 3.9. For an
// older tmux, which drops it, or an agent that did not report anything, this
// looks at the screen. Neither needs any setup on the server.
//
// Prints each candidate pane after a \001, with the screen if it is needed. The
// output is in base64 as it can have anything on the screen, such as a
// passphrase prompt that we would answer. Like the scripts in tmux_bar.go, this
// must not contain a newline or an exclamation mark. Without -u, tmux replaces
// the symbols on the screen.
const listAgentsScript = `echo "tmiix-agents<"; ` +
	`tmux -u list-panes -a -F "#{pane_id} #{s/ /_/:pane_current_command} #{window_index} #{pane_index} s=#{pane_program_state} a=#{s/ /_/:pane_program_name} t=#{s/ /_/:pane_title} #{session_name}" 2>/dev/null | ` +
	`while read -r id c rest; do case $c in claude|codex|agy|node|[0-9]*.[0-9]*.[0-9]*) ` +
	`printf "\001%s\n" "$c $rest"; case $rest in *" s= a="*) tmux -u capture-pane -p -t "$id" 2>/dev/null;; esac;; esac; done | base64; echo ">"`

// ListAgents lists the agents in all tmux sessions of a server, or of this
// machine if serverName is empty. It never prompts, as it runs in the background.
func (a *App) ListAgents(serverName string) ([]Agent, error) {
	var out []byte
	var err error
	if serverName == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err = runLocalScript(ctx, listAgentsScript)
	} else {
		server, findErr := a.findServer(serverName)
		if findErr != nil {
			return nil, findErr
		}
		ctx, cancel := context.WithTimeout(a.sshContext(), 15*time.Second)
		defer cancel()
		out, err = a.remoteTransport().run(ctx, *server, remoteCommand("/bin/sh", "-c", listAgentsScript), false)
	}
	if err != nil {
		return nil, err
	}
	return parseAgents(string(out))
}

func parseAgents(out string) ([]Agent, error) {
	// A login shell or ssh can print something of its own around it.
	_, out, ok := strings.Cut(out, "tmiix-agents<")
	encoded, _, ended := strings.Cut(out, ">")
	if !ok || !ended {
		return nil, errors.New("unexpected output while listing agents")
	}
	screens, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, err
	}
	agents := []Agent{}
	for _, pane := range strings.Split(string(screens), "\001")[1:] {
		header, screen, _ := strings.Cut(pane, "\n")
		fields := strings.SplitN(header, " ", 7)
		if len(fields) != 7 {
			continue
		}
		title := strings.ReplaceAll(strings.TrimPrefix(fields[5], "t="), "_", " ")
		name := agentName(fields[0], strings.TrimPrefix(fields[4], "a="), title)
		if name == "" {
			continue
		}
		state, ok := reportedState(strings.TrimPrefix(fields[3], "s="))
		if !ok {
			state = screenState(name, title, screen)
		}
		window, _ := strconv.Atoi(fields[1])
		index, _ := strconv.Atoi(fields[2])
		agents = append(agents, Agent{Session: fields[6], Window: window, Pane: index, Name: name, State: state})
	}
	return agents, nil
}

var (
	versionCommand = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	// Older versions of Claude Code animate the symbol while working.
	claudeTitle = regexp.MustCompile(`^[✳⠂⠐] `)
)

// The command is checked even if app is set, as tmux keeps the last report of an
// agent that was killed.
func agentName(command, app, title string) string {
	switch {
	case command == "claude" || command == "codex" || command == "agy":
		return command
	// The native build of Claude Code is a file named after its version, which is
	// what macOS reports. Other installations can show up as node.
	case (command == "node" || versionCommand.MatchString(command)) && (claudeTitle.MatchString(title) || strings.HasPrefix(app, "claude")):
		return "claude"
	case command == "node" && app == "codex":
		return app
	}
	return ""
}

// reportedState maps a state of OSC 7501.
func reportedState(state string) (AgentState, bool) {
	switch state {
	case "working":
		return AgentWorking, true
	case "blocked", "error":
		return AgentBlocked, true
	case "idle", "done":
		return AgentIdle, true
	}
	return "", false
}

var (
	// "✽ Schlepping… (5s · ↓ 104 tokens)", but not "✻ Brewed for 14s".
	claudeSpinner = regexp.MustCompile(`^[·*✢✳✶✻✽] \S.*…( \(|$)`)
	// "❯ 1. Yes"
	selectedOption = regexp.MustCompile(`^\s*[❯›>] \d+\. `)
	codexWorking   = regexp.MustCompile(`^• .*\besc to interrupt\)`)
	codexSpinner   = regexp.MustCompile(`^[⠁-⣿] `)
)

// screenState goes by the fixed parts at the bottom of the screen. The
// conversation above can contain the same words.
func screenState(name, title, screen string) AgentState {
	var lines []string
	for _, line := range strings.Split(screen, "\n") {
		if line = strings.TrimRight(line, " \r"); line != "" {
			lines = append(lines, line)
		}
	}
	last := func(n int) []string { return lines[max(0, len(lines)-n):] }
	matches := func(lines []string, ok func(string) bool) bool {
		for _, line := range lines {
			if ok(line) {
				return true
			}
		}
		return false
	}
	contains := func(text string) func(string) bool {
		return func(line string) bool { return strings.Contains(strings.ToLower(line), text) }
	}

	switch name {
	case "claude":
		// The input box is replaced by the question.
		if matches(last(3), contains("esc to cancel")) && matches(last(30), selectedOption.MatchString) {
			return AgentBlocked
		}
		if matches(belowInput(lines), contains("esc to interrupt")) || matches(aboveInput(lines, 12), claudeSpinner.MatchString) {
			return AgentWorking
		}
	case "codex":
		if strings.Contains(title, "Action Required") || matches(last(2), contains("enter to confirm or esc to cancel")) {
			return AgentBlocked
		}
		if codexSpinner.MatchString(title) || matches(aboveInput(lines, 8), codexWorking.MatchString) {
			return AgentWorking
		}
	case "agy":
		footer := last(2)
		if strings.Contains(title, "needs you") || matches(footer, contains("needs you")) ||
			matches(last(4), contains("enter select")) && matches(last(30), selectedOption.MatchString) {
			return AgentBlocked
		}
		if matches(footer, func(line string) bool { return strings.HasPrefix(line, "esc to cancel") }) {
			return AgentWorking
		}
	}
	return AgentIdle
}

// inputBox finds the two rules around the input at the bottom of the screen.
func inputBox(lines []string) (top, bottom int, ok bool) {
	top, bottom = -1, -1
	for i := len(lines) - 1; i >= 0; i-- {
		if !strings.HasPrefix(lines[i], "────") {
			continue
		}
		if bottom >= 0 {
			return i, bottom, true
		}
		bottom = i
	}
	return 0, 0, false
}

func belowInput(lines []string) []string {
	if _, bottom, ok := inputBox(lines); ok {
		return lines[bottom+1:]
	}
	return nil
}

func aboveInput(lines []string, n int) []string {
	if top, _, ok := inputBox(lines); ok {
		return lines[max(0, top-n):top]
	}
	return nil
}
