//go:build !android && !ios

package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/creack/pty"
)

type openSSHTransport struct {
	app *App
	// tunnelTimeout replaces tunnelConnectTimeout if set, for tests.
	tunnelTimeout time.Duration
}

func (t openSSHTransport) run(ctx context.Context, server SSHServer, command string, prompt bool) ([]byte, error) {
	askpass := t.app.startAskpass(ctx, server.Name, prompt, false)
	defer askpass.end()
	// Without echo, a passphrase can never end up in the output.
	cmd := shellWrappedSSHWith("stty -echo; ", append(server.sshArgs(false, prompt), command))
	cmd.Env = askpass.env()
	return t.app.runSSHPty(ctx, cmd, askpass)
}

func (t openSSHTransport) open(ctx context.Context, server SSHServer, command, owner string, size terminalSize) (terminalStream, error) {
	// Ends with ctx, which lasts as long as the tab.
	askpass := t.app.startAskpass(ctx, owner, true, true)
	cmd := shellWrappedSSH(append(server.sshArgs(true, true), command))
	cmd.Env = askpass.env()
	stream, _, err := openProcessTerminal(cmd, size)
	if err != nil {
		askpass.end()
		return nil, err
	}
	return stream, nil
}

// stream receives base64 text and sends it as canonical PTY lines with an EOF.
func (t openSSHTransport) stream(ctx context.Context, server SSHServer, script string, input io.Reader) ([]byte, error) {
	encoded, err := io.ReadAll(input)
	if err != nil {
		return nil, err
	}
	marker := pasteImageMarker()
	script = "printf %s " + shellQuote(marker) + "; " + script
	// Without echo, the file's contents stay out of the output, which ends up
	// in error messages and the log.
	cmd := shellWrappedSSHWith("stty -echo; ", append(server.sshArgs(false, true), remoteCommand("sh", "-c", script)))
	askpass := t.app.startAskpass(ctx, server.Name, true, false)
	defer askpass.end()
	cmd.Env = askpass.env()
	return t.app.runSSHPtyWriteAfterMarker(ctx, cmd, askpass, []byte(marker), base64TerminalInput(encoded))
}

// sshArgs builds the argument list for ssh, excluding the final remote command.
// If interactive is true, includes -tt to force pty allocation. If
// promptPassphrase is false for a non-interactive command, OpenSSH batch mode is
// enabled so passive probes cannot raise tmiix's askpass dialog.
func (s *SSHServer) sshArgs(interactive, promptPassphrase bool) []string {
	args := []string{}
	if interactive {
		args = append(args, "-tt", "-o", "ConnectTimeout=15")
	} else {
		// Limit to pubkey so the only interactive prompt we might hit is a
		// passphrase for a locked key — which we intercept via the pty.
		args = append(args, "-o", "PreferredAuthentications=publickey")
		if !promptPassphrase {
			args = append(args, "-o", "BatchMode=yes")
		}
	}
	// Detect dropped connections (e.g. after suspend/resume) in ~30s so the UI
	// can auto-reconnect promptly: 3 missed 10s probes.
	args = append(args, "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=3")
	// Try to forward our program identity and color support.
	args = append(args, "-o", "SendEnv=COLORTERM TERM_PROGRAM")

	if s.FromConfig {
		// Use the Host alias so OpenSSH applies the full ssh_config block.
		args = append(args, s.Name)
		return args
	}
	if s.Port > 0 {
		args = append(args, "-p", fmt.Sprintf("%d", s.Port))
	}
	if s.IdentityFile != "" {
		args = append(args, "-i", s.IdentityFile)
	}
	target := s.Host
	if s.User != "" {
		target = s.User + "@" + s.Host
	}
	args = append(args, target)
	return args
}

// shellWrappedSSH launches ssh as a forked child of /bin/sh instead of as the
// pty's direct child. This matches how an interactive shell runs ssh, which is
// the configuration ssh itself needs for controlling-terminal detection to
// succeed (and thus to prompt for key passphrases).
//
// The multi-statement script prevents /bin/sh from exec-optimizing ssh in
// place; that would make it equivalent to launching ssh directly and defeats
// the purpose of the wrapper.
func shellWrappedSSH(args []string) *exec.Cmd { return shellWrappedSSHWith("", args) }

func shellWrappedSSHWith(setup string, args []string) *exec.Cmd {
	script := setup + "ssh \"$@\"\nexit \"$?\""
	shArgs := append([]string{"-c", script, "sh"}, args...)
	return exec.Command("/bin/sh", shArgs...)
}

// sshIdleTimeout ends a command that neither prints nor accepts anything, unless
// it waits for the user.
var sshIdleTimeout = 2 * time.Minute

// idleKiller ends a command that does nothing for sshIdleTimeout. Deadlines do
// not work for a pty.
type idleKiller struct {
	last  atomic.Int64
	fired atomic.Bool
	done  chan struct{}
}

func killWhenIdle(pid int, waiting func() bool) *idleKiller {
	k := &idleKiller{done: make(chan struct{})}
	k.touch()
	limit := sshIdleTimeout
	go func() {
		ticker := time.NewTicker(limit / 20)
		defer ticker.Stop()
		for {
			select {
			case <-k.done:
				return
			case <-ticker.C:
			}
			if waiting() {
				k.touch()
			} else if time.Since(time.Unix(0, k.last.Load())) > limit {
				k.fired.Store(true)
				killProcessGroup(pid)
				return
			}
		}
	}()
	return k
}

func (k *idleKiller) touch() { k.last.Store(time.Now().UnixNano()) }

// runSSHPty runs a non-interactive ssh command and returns its output, which on
// failure is the error.
func (a *App) runSSHPty(ctx context.Context, cmd *exec.Cmd, askpass *askpassSession) ([]byte, error) {
	output, err := a.exchangeSSHPty(ctx, cmd, askpass, nil, nil)
	// ssh over pty tends to insert CR before LF — normalize.
	output = bytes.ReplaceAll(output, []byte("\r\n"), []byte("\n"))
	var exitErr *exec.ExitError
	if err == nil {
		return output, nil
	}
	// The output comes from the server, so it stays out of the log.
	log.Printf("ssh command failed owner=%s err=%v output_bytes=%d", askpass.owner, err, len(output))
	if message := strings.TrimSpace(string(output)); message != "" && errors.As(err, &exitErr) {
		return nil, errors.New(message)
	}
	return nil, err
}

// runSSHPtyWriteAfterMarker sends input once the command has printed marker,
// when the login is over. It also returns the output of a failed command.
func (a *App) runSSHPtyWriteAfterMarker(ctx context.Context, cmd *exec.Cmd, askpass *askpassSession, marker, input []byte) ([]byte, error) {
	log.Printf("[tmiix paste] ssh pty transfer start owner=%s input_bytes=%d", askpass.owner, len(input))
	output, err := a.exchangeSSHPty(ctx, cmd, askpass, marker, input)
	log.Printf("[tmiix paste] ssh pty transfer end owner=%s err=%v output_bytes=%d", askpass.owner, err, len(output))
	return output, err
}

// exchangeSSHPty runs ssh in a pty, which it needs to ask for a passphrase.
func (a *App) exchangeSSHPty(ctx context.Context, cmd *exec.Cmd, askpass *askpassSession, marker, input []byte) ([]byte, error) {
	ptmx, err := pty.Start(cmd)
	if err != nil {
		return nil, err
	}
	defer ptmx.Close()
	pid := cmd.Process.Pid
	idle := killWhenIdle(pid, func() bool { return askpass.waiting.Load() > 0 })
	defer close(idle.done)
	stop := context.AfterFunc(ctx, func() { killProcessGroup(pid) })
	defer stop()

	var output []byte
	scraper := promptScraper{app: a, askpass: askpass}
	buf := make([]byte, 4096)
	var failure error
	for {
		n, readErr := ptmx.Read(buf)
		if n > 0 {
			idle.touch()
			output = append(output, buf[:n]...)
			if marker != nil {
				if idx := bytes.Index(output, marker); idx >= 0 {
					output = append(output[:idx], output[idx+len(marker):]...)
					marker = nil
					// Write from a goroutine: if the remote command died right
					// after the marker, nothing drains the pty and an inline
					// write of a large payload would block forever. This loop
					// keeps collecting the error output, and the deferred
					// ptmx.Close unblocks the writer.
					go writeTerminalInput(ptmx, input, idle.touch)
					// What follows comes from the server.
					scraper.done = true
				}
			}
			if askpass.scrapes() && failure == nil {
				if output, failure = scraper.scan(ctx, ptmx, output); failure != nil {
					go killProcessGroup(pid)
				}
			}
		}
		if readErr != nil {
			// EIO is expected on Linux after the command exits.
			if readErr != io.EOF && !errors.Is(readErr, os.ErrClosed) && !errors.Is(readErr, syscall.EIO) {
				go killProcessGroup(pid)
				failure = cmp.Or(failure, readErr)
			}
			break
		}
	}
	waitErr := cmd.Wait()
	switch {
	case waitErr == nil:
		return output, failure
	case ctx.Err() != nil:
		return output, ctx.Err()
	case idle.fired.Load():
		return output, errors.New("ssh did not respond in time")
	case failure != nil:
		return output, failure
	case askpass.refusal() != nil:
		return output, askpass.refusal()
	}
	return output, waitErr
}

func writeTerminalInput(w io.Writer, input []byte, progress func()) {
	for chunk := range slices.Chunk(input, 4096) {
		if _, err := w.Write(chunk); err != nil {
			log.Printf("[tmiix paste] ssh pty input write failed err=%v", err)
			return
		}
		progress()
	}
}

// promptScraper finds the questions of an ssh that is too old for askpass in
// its output.
type promptScraper struct {
	app     *App
	askpass *askpassSession
	from    int
	done    bool
}

// scan answers a passphrase prompt and returns the output without it.
func (p *promptScraper) scan(ctx context.Context, terminal io.Writer, output []byte) ([]byte, error) {
	for !p.done {
		if bytes.Contains(output[p.from:], []byte("Are you sure you want to continue connecting")) {
			return output, errAskpassQuestion
		}
		start := bytes.Index(output[p.from:], passphraseTrigger)
		if start < 0 {
			return output, nil
		}
		start += p.from
		end := bytes.Index(output[start:], []byte("': "))
		if end < 0 {
			return output, nil
		}
		end += start + len("': ")
		prompt := string(output[start : end-1])
		if !isLocalPassphrasePrompt(prompt) {
			p.from = end
			continue
		}
		output = append(output[:start], output[end:]...)
		p.from = start
		if err := p.answer(ctx, terminal, prompt); err != nil {
			return output, err
		}
	}
	return output, nil
}

func (p *promptScraper) answer(ctx context.Context, terminal io.Writer, prompt string) error {
	p.askpass.waiting.Add(1)
	defer p.askpass.waiting.Add(-1)
	req := p.app.passphrases.register(p.askpass.owner, prompt, true)
	defer p.app.passphrases.cancel(req.id)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case value, ok := <-req.reply:
		if !ok {
			return errAskpassCancelled
		}
		_, err := terminal.Write([]byte(value + "\n"))
		return err
	}
}

func pasteImageMarker() string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return "__TMIIX_PASTE_READY_" + hex.EncodeToString(buf[:]) + "__"
}

func base64TerminalInput(encoded []byte) []byte {
	var b strings.Builder
	for len(encoded) > 0 {
		n := 76
		if len(encoded) < n {
			n = len(encoded)
		}
		b.Write(encoded[:n])
		b.WriteByte('\n')
		encoded = encoded[n:]
	}
	b.WriteByte(0x04)
	return []byte(b.String())
}
