//go:build !android && !ios

package main

import (
	"fmt"
	"os"
	"os/exec"
	goruntime "runtime"
	"strings"
)

func resolveLocalDropCwd(sessionName string, pid int) (string, error) {
	if sessionName != "" {
		// The "=" prefix forces an exact session-name match; the trailing
		// ":" makes the target parse as a session (resolving to its active
		// pane) — without it, tmux 3.6a expands all format variables to
		// empty for "="-prefixed targets.
		cmd := exec.Command("tmux", "display-message", "-p", "-t", "="+sessionName+":", "#{pane_current_path}")
		cmd.Env = termEnv()
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("tmux pane cwd lookup failed: %w", err)
		}
		dir := strings.TrimSpace(string(out))
		if dir == "" {
			return "", fmt.Errorf("tmux reported no cwd for session %q", sessionName)
		}
		return dir, nil
	}
	if dir := localShellCwd(pid); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return home, nil
}

// localShellCwd returns the current working directory of the local shell
// process, or "" when it cannot be determined.
func localShellCwd(pid int) string {
	if pid <= 0 {
		return ""
	}
	if goruntime.GOOS == "linux" {
		dir, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
		if err != nil {
			return ""
		}
		return dir
	}
	if goruntime.GOOS == "darwin" {
		out, err := exec.Command("lsof", "-a", "-p", fmt.Sprintf("%d", pid), "-d", "cwd", "-Fn").Output()
		if err != nil {
			return ""
		}
		for _, line := range strings.Split(string(out), "\n") {
			if rest, ok := strings.CutPrefix(line, "n"); ok {
				return strings.TrimSpace(rest)
			}
		}
	}
	return ""
}
