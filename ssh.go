package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/crypto/ssh"
)

type SSHServer struct {
	Name         string `json:"name"`
	Host         string `json:"host"`
	User         string `json:"user,omitempty"`
	Port         int    `json:"port,omitempty"`
	IdentityFile string `json:"identityFile,omitempty"`
	Color        string `json:"color,omitempty"`
	AutoConnect  bool   `json:"autoConnect,omitempty"`
	// FromConfig marks entries parsed from ~/.ssh/config. For these we pass
	// only the Host alias to ssh so that all ssh_config directives apply.
	FromConfig bool `json:"fromConfig,omitempty"`
}

func serversConfigPath() (string, error) {
	dir, err := appConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "servers.json"), nil
}

// serversFileMu is held from loading the servers to saving the changed list.
var serversFileMu sync.Mutex

func loadServers() ([]SSHServer, error) {
	path, err := serversConfigPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []SSHServer{}, nil
		}
		return nil, err
	}
	var servers []SSHServer
	if err := json.Unmarshal(data, &servers); err != nil {
		return nil, err
	}
	if servers == nil {
		servers = []SSHServer{}
	}
	for i := range servers {
		servers[i].IdentityFile = storedIdentityFile(servers[i].IdentityFile)
	}
	return servers, nil
}

func saveServers(servers []SSHServer) error {
	path, err := serversConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(servers, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, 0o644)
}

func (a *App) ListSSHServers() ([]SSHServer, error) {
	servers, err := loadServers()
	if err != nil {
		return nil, err
	}
	sort.Slice(servers, func(i, j int) bool { return servers[i].Name < servers[j].Name })
	return servers, nil
}

func (a *App) AddSSHServer(s SSHServer) error {
	s.Name = strings.TrimSpace(s.Name)
	s.Host = strings.TrimSpace(s.Host)
	s.User = strings.TrimSpace(s.User)
	s.IdentityFile = storedIdentityFile(strings.TrimSpace(s.IdentityFile))
	if s.Name == "" {
		return errors.New("name is required")
	}
	if s.Host == "" {
		return errors.New("host is required")
	}
	if s.Port < 0 || s.Port > 65535 {
		return errors.New("invalid port")
	}
	serversFileMu.Lock()
	defer serversFileMu.Unlock()
	servers, err := loadServers()
	if err != nil {
		return err
	}
	for i, existing := range servers {
		if existing.Name == s.Name {
			servers[i] = s
			return saveServers(servers)
		}
	}
	servers = append(servers, s)
	return saveServers(servers)
}

func (a *App) RemoveSSHServer(name string) error {
	if err := a.removeForwardsOf(name); err != nil {
		return err
	}
	serversFileMu.Lock()
	defer serversFileMu.Unlock()
	servers, err := loadServers()
	if err != nil {
		return err
	}
	filtered := servers[:0]
	for _, s := range servers {
		if s.Name != name {
			filtered = append(filtered, s)
		}
	}
	return saveServers(filtered)
}

// DisconnectServer closes the connection that native SSH shares between the
// requests to a server. Open tabs still need it, so it stays until they close.
func (a *App) DisconnectServer(name string) {
	a.mu.Lock()
	if a.disconnecting == nil {
		a.disconnecting = map[string]bool{}
	}
	a.disconnecting[name] = true
	a.mu.Unlock()
	a.disconnectUnused(name)
}

// disconnectUnused finishes DisconnectServer if no tab needs the server anymore.
func (a *App) disconnectUnused(name string) {
	a.mu.Lock()
	unused := a.disconnecting[name]
	for _, tab := range a.tabs {
		unused = unused && tab.serverName != name
	}
	if unused {
		delete(a.disconnecting, name)
	}
	a.mu.Unlock()
	if unused {
		a.nativeSSH.disconnect(name)
	}
}

func (a *App) findServer(name string) (*SSHServer, error) {
	servers, err := loadServers()
	if err != nil {
		return nil, err
	}
	for _, s := range servers {
		if s.Name == name {
			sc := s
			return &sc, nil
		}
	}
	// Fall back to ~/.ssh/config entries.
	if cfgHosts, _ := a.ListSSHConfigHosts(); cfgHosts != nil {
		for _, s := range cfgHosts {
			if s.Name == name {
				sc := s
				return &sc, nil
			}
		}
	}
	return nil, fmt.Errorf("server %q not found", name)
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// shellQuotePath quotes a remote path for use in a shell script, leaving a
// leading ~/ unquoted so the remote shell still expands it to $HOME.
func shellQuotePath(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return "~/" + shellQuote(rest)
	}
	return shellQuote(p)
}

func remoteCommand(args ...string) string {
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, shellQuote(arg))
	}
	return strings.Join(quoted, " ")
}

func (a *App) ListRemoteSessions(serverName string) ([]string, error) {
	return a.listRemoteSessions(serverName, true)
}

func (a *App) ListRemoteSessionsQuiet(serverName string) ([]string, error) {
	return a.listRemoteSessions(serverName, false)
}

func (a *App) listRemoteSessions(serverName string, promptPassphrase bool) ([]string, error) {
	s, err := a.findServer(serverName)
	if err != nil {
		return nil, err
	}
	// The user connects again.
	a.mu.Lock()
	delete(a.disconnecting, serverName)
	a.mu.Unlock()
	out, err := a.remoteTransport().run(a.sshContext(), *s, remoteCommand("tmux", "list-sessions", "-F", "#{session_name}"), promptPassphrase)
	if err != nil {
		// tmux exits non-zero if no sessions; treat that as empty.
		// Different tmux versions phrase "no server running" differently:
		// older builds say "no server running"/"no sessions", while newer
		// ones fail to connect to the (absent) socket with
		// "error connecting to <socket> (No such file or directory)".
		msg := err.Error()
		if strings.Contains(msg, "no server running") ||
			strings.Contains(msg, "no sessions") ||
			strings.Contains(msg, "error connecting to") {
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

// Below this width a window with panes side by side is hard to read. Keep this
// the same as in useTmuxWindows.ts.
const zoomBelowColumns = 100

// AttachRemoteSession zooms the active pane on a narrow Android screen if inView is set.
// Other clients see the zoom too, so a tab in the background does without it.
func (a *App) AttachRemoteSession(tabId, serverName, sessionName string, inView bool) error {
	s, err := a.findServer(serverName)
	if err != nil {
		return err
	}
	a.mu.Lock()
	size := a.expectedSize(tabId)
	a.mu.Unlock()
	// Only mobile tabs undo the zoom when they end; see remoteTabCommand.
	zoom := isMobilePlatform && inView && size.valid() && size.cols < zoomBelowColumns
	return a.openRemoteTab(tabId, *s, remoteTabCommand(remoteAttachCommand(sessionName, zoom)), false)
}

func (a *App) KillRemoteSession(serverName, sessionName string) error {
	sessionName = strings.TrimSpace(sessionName)
	if sessionName == "" {
		return errors.New("session name is required")
	}
	s, err := a.findServer(serverName)
	if err != nil {
		return err
	}
	_, err = a.remoteTransport().run(a.sshContext(), *s, remoteCommand("tmux", "kill-session", "-t", exactSession(sessionName)), true)
	return err
}

// detectRemoteTabSession reports the tmux session attached on the remote tty
// of an ssh-backed tab, so a session started by hand inside a remote shell
// (or by "Open tmux Here") still becomes a real session tab. Best effort: any
// failure — no tmux server, no clients, connection gone — means "no session".
func (a *App) detectRemoteTabSession(serverName, remoteTTY string) (string, error) {
	if remoteTTY == "" {
		return "", nil
	}
	s, err := a.findServer(serverName)
	if err != nil {
		return "", err
	}
	out, err := a.remoteTransport().run(a.sshContext(), *s, remoteCommand("tmux", "list-clients", "-F", clientTTYFormat), false)
	if err != nil {
		return "", nil
	}
	return sessionForClientTTY(string(out), remoteTTY), nil
}

// remoteShellScript replaces the plain interactive ssh login with a login
// shell that first reports its tty. Knowing the remote tty is what lets
// DetectTabSession ask the remote tmux server which session (if any) this tab
// is attached to — the local pty belongs to the ssh client, not to that shell.
// It runs through /bin/sh so the syntax does not depend on the remote login
// shell (sshd hands our command to $SHELL, which may be csh/tcsh); the inner
// exec still lands the user in their own login shell.
const remoteTTYReport = `printf "\033]1337;tmiix-tty=%s\007" "$(tty)"`
const remoteShellScript = `exec /bin/sh -c '` + remoteTTYReport + `; exec "${SHELL:-/bin/sh}" -l'`

// exactSession is a tmux target for one session. A bare name also matches
// another session that starts with it once its own has ended. Without the colon,
// tmux takes what follows a dot in the name for a pane.
func exactSession(name string) string { return "=" + name + ":" }

func remoteAttachCommand(sessionName string, zoom bool) string {
	// Report readiness after SSH reaches the server and tmux finds the session.
	script := `tmux has-session -t "=$1:" || exit $?; ` + remoteTTYReport + `; ` + tmuxAttachZoomScript + `exec ` +
		remoteCommand("tmux", "-u", "-T", tmuxClientFeatures, "attach-session") + ` -t "=$1:"`
	return remoteCommand("/bin/sh", "-c", script, "sh", sessionName, zoomArg(zoom))
}

// remoteTabCommand undoes the zooms of the mobile window bar when command ends.
func remoteTabCommand(command string) string {
	if !isMobilePlatform {
		return command
	}
	return unzoomAfter(command)
}

func unzoomAfter(command string) string {
	return remoteCommand("/bin/sh", "-c", tmuxUnzoomScript, "sh", "/bin/sh", "-c", command)
}

func (a *App) OpenRemoteShell(tabId, serverName string) error {
	s, err := a.findServer(serverName)
	if err != nil {
		return err
	}
	return a.openRemoteTab(tabId, *s, remoteTabCommand(remoteShellScript), true)
}

// remoteShellExited reports whether err, from waiting for a remote login shell,
// means that the shell ended by itself and not that the connection was lost. A
// shell ends with the status of its last command, so Ctrl+D after a failed one
// is an error too.
func remoteShellExited(err error) bool {
	var status int
	var native *ssh.ExitError
	var process *exec.ExitError
	switch {
	case errors.As(err, &native):
		if native.Signal() != "" {
			return false
		}
		status = native.ExitStatus()
	case errors.As(err, &process):
		status = process.ExitCode()
		// -1 is a signal, and 255 an error of the ssh command itself.
		if status == -1 || status == 255 {
			return false
		}
	default:
		return false
	}
	// shellWrappedSSH and unzoomAfter turn a signal that killed ssh or the shell
	// into a status. The last command may have been killed instead, but then
	// reconnecting does no harm.
	switch syscall.Signal(status - 128) {
	case syscall.SIGHUP, syscall.SIGKILL, syscall.SIGTERM:
		return false
	}
	return true
}

func (a *App) openRemoteTab(tabID string, server SSHServer, command string, remoteShell bool) error {
	transport := a.remoteTransport()
	// An old ssh asks for passphrases in the terminal.
	watchPassphrase := transport != &a.nativeSSH && !a.usesAskpass()
	return a.openTab(tabID, server.Name, watchPassphrase, true, func(ctx context.Context, s *ptySession, size terminalSize) (terminalStream, string, int, error) {
		s.remoteShell = remoteShell
		a.mu.Lock()
		s.server, s.serverCtx = &server, ctx
		a.mu.Unlock()
		stream, err := transport.open(ctx, server, command, tabID, size)
		return stream, "", 0, err
	})
}
