//go:build !android && !ios

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	goruntime "runtime"
	"strings"
)

func (a *App) startPlatform() {
	loadLoginShellPath()
	installDesktopEntry()
	if a.remoteTransport() != &a.nativeSSH {
		ensureSSHAgent()
	}
	a.startAutoForwards()
}

// IsTmuxAvailable reports whether `tmux` is on PATH. Used by the frontend to
// surface a one-time toast when missing — tmiix still works as a plain
// terminal without tmux, so we don't block startup.
func (a *App) IsTmuxAvailable() bool {
	_, err := exec.LookPath("tmux")
	return err == nil
}

// termEnv returns a copy of the current environment with TERM forced to a
// value the embedded xterm.js frontend understands. When launched from a GUI,
// TERM is typically unset, which breaks tmux ("terminal does not support
// clear") and other curses programs.
func termEnv() []string {
	env := os.Environ()
	found := false
	for i, kv := range env {
		if strings.HasPrefix(kv, "TERM=") {
			env[i] = "TERM=" + terminalType
			found = true
			break
		}
	}
	if !found {
		env = append(env, "TERM="+terminalType)
	}

	// Advertise truecolor support and program identity for modern terminal apps.
	env = append(env, "COLORTERM=truecolor")
	env = append(env, "TERM_PROGRAM=tmiix")
	return removeEnv(env, "TMUX", "TMUX_PANE")
}

func removeEnv(env []string, names ...string) []string {
	if len(names) == 0 {
		return env
	}
	blocked := map[string]bool{}
	for _, name := range names {
		blocked[name] = true
	}
	out := env[:0]
	for _, kv := range env {
		name, _, ok := strings.Cut(kv, "=")
		if ok && blocked[name] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// loadLoginShellPath ensures PATH includes common macOS tool locations.
// When launched from a GUI (not a terminal), the process inherits a minimal
// PATH that typically excludes /usr/local/bin and /opt/homebrew/bin, so tools
// like tmux cannot be found.
func loadLoginShellPath() {
	extendPath(commonToolDirs())
}

func commonToolDirs() []string {
	if goruntime.GOOS != "darwin" {
		return nil
	}
	return []string{
		"/opt/homebrew/bin",
		"/usr/local/bin",
	}
}

func extendPath(dirs []string) {
	if len(dirs) == 0 {
		return
	}
	path := os.Getenv("PATH")
	seen := map[string]bool{}
	for _, dir := range strings.Split(path, string(os.PathListSeparator)) {
		seen[dir] = true
	}
	for _, dir := range dirs {
		if dir == "" || seen[dir] {
			continue
		}
		if path == "" {
			path = dir
		} else {
			path += string(os.PathListSeparator) + dir
		}
		seen[dir] = true
	}
	_ = os.Setenv("PATH", path)
}

func (a *App) ListSessions() ([]string, error) {
	out, err := exec.Command("tmux", "list-sessions", "-F", "#{session_name}").Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return []string{}, nil
		}
		return nil, err
	}

	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return []string{}, nil
	}

	return strings.Split(trimmed, "\n"), nil
}

func runLocalScript(ctx context.Context, script string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", script)
	cmd.Env = termEnv()
	return cmd.Output()
}

func (a *App) OpenShell(tabId string) error {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	cmd := exec.Command(shell, "-l")
	cmd.Env = termEnv()
	return a.startTab(tabId, cmd, false, "", false)
}

func (a *App) AttachSession(tabId, sessionName string) error {
	cmd := exec.Command("tmux", "-u", "-T", tmuxClientFeatures, "attach-session", "-t", exactSession(sessionName))
	cmd.Env = termEnv()
	return a.startTab(tabId, cmd, false, "", false)
}

func detectLocalTabSession(tty string) (string, error) {
	if tty == "" {
		return "", nil
	}

	out, err := exec.Command("tmux", "list-clients", "-F", clientTTYFormat).Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", nil
		}
		return "", err
	}

	return sessionForClientTTY(string(out), tty), nil
}

func (a *App) KillSession(sessionName string) error {
	sessionName = strings.TrimSpace(sessionName)
	if sessionName == "" {
		return errors.New("session name is required")
	}
	cmd := exec.Command("tmux", "kill-session", "-t", exactSession(sessionName))
	cmd.Env = termEnv()
	return cmd.Run()
}

// expectTTYMarker is set for tabs whose command reports the remote tty via
// remoteTTYReport, so readTab knows to scan for (and strip) that marker.
func (a *App) startTab(tabId string, cmd *exec.Cmd, watchPassphrase bool, serverName string, expectTTYMarker bool) error {
	return a.openTab(tabId, serverName, watchPassphrase, expectTTYMarker, func(_ context.Context, _ *ptySession, size terminalSize) (terminalStream, string, int, error) {
		stream, tty, err := openProcessTerminal(cmd, size)
		if err != nil {
			return nil, "", 0, err
		}
		return stream, tty, cmd.Process.Pid, nil
	})
}
