//go:build !android && !ios

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// tunnelReadyMarker is printed by ssh's LocalCommand, which runs once ssh
	// has logged in and listens on its control socket.
	tunnelReadyMarker = "__TMIIX_FORWARD_READY__"
	// tunnelConnectTimeout does not count the time a passphrase prompt is open.
	tunnelConnectTimeout = time.Minute
	tunnelControlTimeout = 10 * time.Second
	tunnelOutputLimit    = 8192
)

var (
	// A prompt that Tmiix has no dialog for. ssh prints no newline after it.
	tunnelSecretPrompt = regexp.MustCompile(`(?i)(password|passcode|verification code|PIN for)[^\n]*: ?$`)
	// The list of methods tells a denied login from a blocked connection or a
	// key file that ssh may not read.
	tunnelDenied = regexp.MustCompile(`Permission denied \(|Too many authentication failures|Host key verification failed`)
)

// openSSHTunnel is an ssh without a session that forwards one port.
type openSSHTunnel struct {
	term *processTerminal
	done chan struct{}
	// answered tells openTunnel that a passphrase prompt is gone.
	answered chan struct{}

	mu        sync.Mutex
	output    []byte
	prompting bool
	connected bool
}

func tunnelArgs(server SSHServer, controlPath string, prompt bool) []string {
	// ssh uses the first value it gets for an option, so these win over
	// sshArgs and over ~/.ssh/config.
	args := []string{
		"-N",
		// The forwards in ~/.ssh/config belong to the user's own sessions. This
		// clears -L too, so addForward adds the port through the control socket.
		"-o", "ClearAllForwardings=yes",
		"-o", "ControlMaster=yes",
		"-o", "ControlPersist=no",
		// ssh expands % in the path.
		"-S", strings.ReplaceAll(controlPath, "%", "%%"),
		"-o", "ConnectTimeout=15",
		"-o", "LogLevel=INFO",
		"-o", "PermitLocalCommand=yes",
		"-o", "LocalCommand=echo " + tunnelReadyMarker,
	}
	// In the background, ssh would be out of reach of Close. Before OpenSSH 8.7
	// the option does not exist, neither here nor in ~/.ssh/config.
	const foreground = "ForkAfterAuthentication=no"
	if exec.Command("ssh", "-G", "-F", "/dev/null", "-o", foreground, "tmiix").Run() == nil {
		args = append(args, "-o", foreground)
	}
	return append(args, server.sshArgs(false, prompt)...)
}

func (t openSSHTransport) agentSocket(server SSHServer) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", append([]string{"-G"}, server.sshArgs(false, false)...)...)
	cmd.Env = termEnv()
	out, err := cmd.Output()
	if err != nil {
		return sshAgentSocket()
	}
	for line := range strings.Lines(string(out)) {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "identityagent "); ok {
			return identityAgentSocket(value)
		}
	}
	return sshAgentSocket()
}

// identityAgentSocket reads the value of IdentityAgent from ssh -G, which has
// expanded everything but the name of a variable.
func identityAgentSocket(value string) string {
	if value == "none" {
		return ""
	}
	if value == "SSH_AUTH_SOCK" {
		return sshAgentSocket()
	}
	if name, ok := strings.CutPrefix(value, "$"); ok {
		return os.Getenv(name)
	}
	return value
}

// controlDir creates a directory for the control socket. The path of a socket is
// limited to 104 bytes on macOS and 108 on Linux, with the suffix of 17 bytes
// that ssh adds while it creates the socket.
func controlDir() (string, error) {
	const limit = 104 - 1 - 17 - len("/s")
	var firstErr error
	for _, parent := range []string{os.TempDir(), os.Getenv("XDG_RUNTIME_DIR"), "/tmp"} {
		if parent == "" {
			continue
		}
		dir, err := os.MkdirTemp(parent, "tmiix-")
		if err == nil && len(dir) <= limit {
			return dir, nil
		}
		if err == nil {
			_ = os.Remove(dir)
			err = fmt.Errorf("%s is too long for a socket", parent)
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return "", firstErr
}

// openTunnel returns once the local port is listening.
func (t openSSHTransport) openTunnel(ctx context.Context, server SSHServer, spec PortForward, prompt bool) (forwardTunnel, error) {
	dir, err := controlDir()
	if err != nil {
		return nil, err
	}
	controlPath := filepath.Join(dir, "s")
	cmd := shellWrappedSSH(tunnelArgs(server, controlPath, prompt))
	cmd.Env = termEnv()
	term, _, err := openProcessTerminal(cmd, terminalSize{})
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	tunnel := &openSSHTunnel{term: term, done: make(chan struct{}), answered: make(chan struct{}, 1)}
	ready := make(chan error, 1)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		tunnel.readOutput(ctx, t.app.passphrases, spec, prompt, ready)
	}()
	go func() {
		_ = term.Wait()
		// That was the shell. What it started may outlive it.
		killProcessGroup(term.cmd.Process.Pid)
		// Collect the last output, unless a leftover child holds the pty open.
		select {
		case <-readDone:
		case <-time.After(500 * time.Millisecond):
		}
		_ = os.RemoveAll(dir)
		close(tunnel.done)
		_ = term.File.Close()
	}()

	limit := t.tunnelTimeout
	if limit == 0 {
		limit = tunnelConnectTimeout
	}
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	for {
		select {
		case err := <-ready:
			if err == nil {
				err = tunnel.addForward(ctx, controlPath, spec)
			}
			if err != nil {
				tunnel.Close()
				return nil, err
			}
			return tunnel, nil
		case <-tunnel.done:
			return nil, tunnel.Err()
		case <-ctx.Done():
			tunnel.Close()
			return nil, ctx.Err()
		case <-tunnel.answered:
			timeout.Reset(limit)
		case <-timeout.C:
			tunnel.mu.Lock()
			prompting := tunnel.prompting
			tunnel.mu.Unlock()
			if prompting {
				// answered starts it again.
				continue
			}
			tunnel.Close()
			return nil, fmt.Errorf("ssh did not finish connecting to %s: %w", server.Name, tunnel.Err())
		}
	}
}

// addForward asks the connected ssh to listen on the local port.
func (t *openSSHTunnel) addForward(ctx context.Context, controlPath string, spec PortForward) error {
	ctx, cancel := context.WithTimeout(ctx, tunnelControlTimeout)
	defer cancel()
	// Without -F it would also ask for the forwards in ~/.ssh/config. The host
	// name is required but not used.
	cmd := exec.CommandContext(ctx, "ssh", "-F", "/dev/null",
		"-S", strings.ReplaceAll(controlPath, "%", "%%"), "-O", "forward",
		"-L", spec.localAddress()+":"+spec.remoteAddress(), "tmiix")
	cmd.Env = termEnv()
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ctx.Err()
	}
	listener, listenErr := net.Listen("tcp", spec.localAddress())
	if listenErr != nil {
		return localPortError(spec, listenErr)
	}
	_ = listener.Close()
	return fmt.Errorf("ssh could not forward the port: %s: %w", strings.TrimSpace(string(out)), err)
}

// readOutput answers passphrase prompts, if prompt allows it, and reports on
// ready when ssh has logged in or cannot. It then keeps reading, so that ssh
// never blocks.
func (t *openSSHTunnel) readOutput(ctx context.Context, passphrases *passphraseRegistry, spec PortForward, prompt bool, ready chan<- error) {
	connected := false
	buf := make([]byte, 4096)
	for {
		n, err := t.term.Read(buf)
		if n > 0 {
			t.mu.Lock()
			t.output = append(t.output, buf[:n]...)
			if extra := len(t.output) - tunnelOutputLimit; extra > 0 {
				t.output = append([]byte(nil), t.output[extra:]...)
			}
			output := string(t.output)
			t.mu.Unlock()

			if connected {
				// For example, a refused connection to the remote port.
				log.Printf("forward %s: %s", spec.describe(), strings.TrimSpace(string(buf[:n])))
			} else if strings.Contains(output, tunnelReadyMarker) {
				connected = true
				// What ssh printed while it connected must not pass for the
				// reason why it ends later.
				t.mu.Lock()
				t.output = nil
				t.connected = true
				t.mu.Unlock()
				ready <- nil
			} else if err := t.handlePrompt(ctx, passphrases, spec, output, prompt); err != nil {
				ready <- err
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// handlePrompt answers a passphrase prompt. Any other question is an error, as
// ssh would wait for an answer that never comes. BatchMode does not prevent
// prompts altogether: the ssh that ProxyJump starts does not get it.
func (t *openSSHTunnel) handlePrompt(ctx context.Context, passphrases *passphraseRegistry, spec PortForward, output string, prompt bool) error {
	switch {
	// First, as the path of the key can look like any other prompt.
	case strings.Contains(output, string(passphraseTrigger)):
		if !prompt {
			return fmt.Errorf("%w: an SSH key needs its passphrase", errTunnelRejected)
		}
		return t.answerPassphrase(ctx, passphrases, spec)
	case strings.Contains(output, "Are you sure you want to continue connecting"):
		return fmt.Errorf("%w: the host key of %s, or of its jump host, is not trusted yet. Open a shell to it and accept the key first", errTunnelRejected, spec.Server)
	case tunnelSecretPrompt.MatchString(output):
		return fmt.Errorf("%w: %s asks for a password or code. Port forwards need an SSH key", errTunnelRejected, spec.Server)
	}
	return nil
}

func (t *openSSHTunnel) answerPassphrase(ctx context.Context, passphrases *passphraseRegistry, spec PortForward) error {
	t.mu.Lock()
	start := bytes.Index(t.output, passphraseTrigger)
	end := -1
	if start >= 0 {
		end = bytes.Index(t.output[start:], []byte("': "))
	}
	if end < 0 {
		t.mu.Unlock()
		return nil
	}
	prompt := string(t.output[start : start+end+len("':")])
	if !isLocalPassphrasePrompt(prompt) {
		// ~/.ssh/config may name the key relative to the working directory,
		// which ssh shares with us.
		path, err := filepath.Abs(parsePassphraseKeyPath(prompt))
		prompt = "Enter passphrase for key '" + path + "':"
		if err != nil || !isLocalPassphrasePrompt(prompt) {
			t.mu.Unlock()
			return fmt.Errorf("%w: ssh asks for the passphrase of a key that does not exist here: %s", errTunnelRejected, path)
		}
	}
	t.output = append([]byte(nil), t.output[start+end+len("': "):]...)
	t.prompting = true
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.prompting = false
		t.mu.Unlock()
		select {
		case t.answered <- struct{}{}:
		default:
		}
	}()

	req := passphrases.register("forward:"+spec.ID, prompt, true)
	defer passphrases.cancel(req.id)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.done:
		return t.Err()
	case value, ok := <-req.reply:
		if !ok {
			return errPassphraseCancelled
		}
		_, err := t.term.Write([]byte(value + "\n"))
		return err
	}
}

func (t *openSSHTunnel) Done() <-chan struct{} { return t.done }

// Err turns what ssh printed into an error.
func (t *openSSHTunnel) Err() error {
	t.mu.Lock()
	connected := t.connected
	output := strings.TrimSpace(strings.ReplaceAll(string(t.output), "\r\n", "\n"))
	t.mu.Unlock()
	if output == "" {
		return errors.New("the SSH connection ended")
	}
	if connected {
		// The lines before it are about single connections to the port.
		return errors.New(output[strings.LastIndexByte(output, '\n')+1:])
	}
	if tunnelDenied.MatchString(output) {
		return fmt.Errorf("%w: %s", errTunnelRejected, output)
	}
	return errors.New(output)
}

// Close ends ssh and waits for it, so that the local port is free again.
func (t *openSSHTunnel) Close() {
	select {
	case <-t.done:
		return
	default:
	}
	killProcessGroup(t.term.cmd.Process.Pid)
	<-t.done
}

// killProcessGroup returns when the shell, ssh and any ProxyCommand are gone.
// openProcessTerminal starts them in a session, and so a group, of their own.
func killProcessGroup(pid int) {
	for _, signal := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		if syscall.Kill(-pid, signal) != nil {
			return
		}
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if syscall.Kill(-pid, 0) != nil {
				return
			}
		}
	}
}
