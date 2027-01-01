//go:build !android && !ios

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/creack/pty"
)

type openSSHTransport struct {
	app *App
	// tunnelTimeout replaces tunnelConnectTimeout if set, for tests.
	tunnelTimeout time.Duration
}

func (t openSSHTransport) run(ctx context.Context, server SSHServer, command string, prompt bool) ([]byte, error) {
	cmd := shellWrappedSSH(append(server.sshArgs(false, prompt), command))
	cmd.Env = termEnv()
	return t.app.runSSHPty(ctx, cmd, server.Name)
}

func (t openSSHTransport) open(_ context.Context, server SSHServer, command, _ string, size terminalSize) (terminalStream, error) {
	cmd := shellWrappedSSH(append(server.sshArgs(true, true), command))
	cmd.Env = termEnv()
	stream, _, err := openProcessTerminal(cmd, size)
	return stream, err
}

// stream receives base64 text and sends it as canonical PTY lines with an EOF.
func (t openSSHTransport) stream(_ context.Context, server SSHServer, script string, input io.Reader) ([]byte, error) {
	encoded, err := io.ReadAll(input)
	if err != nil {
		return nil, err
	}
	marker := pasteImageMarker()
	script = "printf %s " + shellQuote(marker) + "; " + script
	cmd := shellWrappedSSH(append(server.sshArgs(false, true), remoteCommand("sh", "-c", script)))
	cmd.Env = termEnv()
	return t.app.runSSHPtyWriteAfterMarker(cmd, server.Name, []byte(marker), base64TerminalInput(encoded))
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
func shellWrappedSSH(args []string) *exec.Cmd {
	script := "ssh \"$@\"\nexit \"$?\""
	shArgs := append([]string{"-c", script, "sh"}, args...)
	return exec.Command("/bin/sh", shArgs...)
}

// runSSHPty runs a non-interactive ssh command under a pty so that passphrase
// prompts can be intercepted and relayed to the UI. Returns the non-prompt
// output. owner is used as the passphrase registry owner (so pending prompts
// can be cancelled if the request is abandoned).
func (a *App) runSSHPty(ctx context.Context, cmd *exec.Cmd, owner string) ([]byte, error) {
	ptmx, err := pty.Start(cmd)
	if err != nil {
		log.Printf("ssh pty start failed owner=%s cmd=%s err=%v", owner, cmd.Path, err)
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() {
		_ = cmd.Process.Kill()
		_ = ptmx.Close()
	})
	defer func() {
		stop()
		_ = ptmx.Close()
		a.passphrases.cancelFor(owner)
	}()

	var (
		collected bytes.Buffer
		lineBuf   []byte
	)
	buf := make([]byte, 4096)
	for {
		_ = ptmx.SetReadDeadline(time.Now().Add(2 * time.Minute))
		n, rerr := ptmx.Read(buf)
		if n > 0 {
			lineBuf = append(lineBuf, buf[:n]...)
			for {
				idx := bytes.Index(lineBuf, passphraseTrigger)
				if idx < 0 {
					collected.Write(lineBuf)
					lineBuf = lineBuf[:0]
					break
				}
				tail := lineBuf[idx+len(passphraseTrigger):]
				endRel := bytes.Index(tail, []byte("': "))
				if endRel < 0 {
					collected.Write(lineBuf[:idx])
					lineBuf = append(lineBuf[:0], lineBuf[idx:]...)
					break
				}
				promptEnd := idx + len(passphraseTrigger) + endRel + len("': ")
				prompt := string(lineBuf[idx : promptEnd-1])

				if !isLocalPassphrasePrompt(prompt) {
					// Not a local key — leave the prompt in the captured
					// output rather than hijacking it into the UI.
					collected.Write(lineBuf[:promptEnd])
					lineBuf = append(lineBuf[:0], lineBuf[promptEnd:]...)
					continue
				}

				collected.Write(lineBuf[:idx])
				lineBuf = append(lineBuf[:0], lineBuf[promptEnd:]...)

				reply := a.passphrases.request(a.ctx, owner, prompt)
				var val string
				var ok bool
				select {
				case val, ok = <-reply:
				case <-ctx.Done():
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
					return nil, ctx.Err()
				}
				if !ok {
					log.Printf("ssh passphrase cancelled owner=%s", owner)
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
					return nil, errors.New("cancelled")
				}
				if _, werr := ptmx.Write([]byte(val + "\n")); werr != nil {
					log.Printf("ssh passphrase write failed owner=%s err=%v", owner, werr)
					return nil, werr
				}
			}
		}
		if rerr != nil {
			if ctx.Err() != nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				return nil, ctx.Err()
			}
			if rerr == io.EOF || errors.Is(rerr, os.ErrClosed) {
				break
			}
			// EIO on pty after child exits is expected on Linux.
			if strings.Contains(rerr.Error(), "input/output error") {
				break
			}
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			log.Printf("ssh pty read failed owner=%s err=%v", owner, rerr)
			return nil, rerr
		}
	}
	if werr := cmd.Wait(); werr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		out := strings.TrimSpace(collected.String())
		if out == "" {
			log.Printf("ssh command failed owner=%s err=%v", owner, werr)
			return nil, werr
		}
		log.Printf("ssh command failed owner=%s err=%v output=%q", owner, werr, out)
		return nil, fmt.Errorf("%s", out)
	}
	// ssh over pty tends to insert CR before LF — normalize.
	cleaned := bytes.ReplaceAll(collected.Bytes(), []byte("\r\n"), []byte("\n"))
	return cleaned, nil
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

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (a *App) runSSHPtyWriteAfterMarker(cmd *exec.Cmd, owner string, marker []byte, input []byte) ([]byte, error) {
	log.Printf("[tmiix paste] ssh pty transfer start owner=%s input_bytes=%d", owner, len(input))
	ptmx, err := pty.Start(cmd)
	if err != nil {
		log.Printf("[tmiix paste] ssh pty start failed owner=%s err=%v", owner, err)
		return nil, err
	}
	defer func() {
		_ = ptmx.Close()
		a.passphrases.cancelFor(owner)
	}()

	var (
		collected bytes.Buffer
		lineBuf   []byte
		sentInput bool
	)
	buf := make([]byte, 4096)
	keepTail := maxInt(len(marker), len(passphraseTrigger)) - 1
	for {
		_ = ptmx.SetReadDeadline(time.Now().Add(2 * time.Minute))
		n, rerr := ptmx.Read(buf)
		if n > 0 {
			lineBuf = append(lineBuf, buf[:n]...)
			for {
				if !sentInput {
					if idx := bytes.Index(lineBuf, marker); idx >= 0 {
						log.Printf("[tmiix paste] ssh pty marker seen owner=%s", owner)
						collected.Write(lineBuf[:idx])
						lineBuf = append(lineBuf[:0], lineBuf[idx+len(marker):]...)
						// Write from a goroutine: if the remote command died
						// right after the marker (e.g. noclobber refused the
						// redirect), nothing drains the pty and an inline
						// write of a large payload would block forever. The
						// read loop keeps collecting the error output and the
						// deferred ptmx.Close unblocks the writer.
						go func() {
							if _, werr := ptmx.Write(input); werr != nil {
								log.Printf("[tmiix paste] ssh pty input write failed owner=%s err=%v", owner, werr)
								return
							}
							log.Printf("[tmiix paste] ssh pty input written owner=%s bytes=%d", owner, len(input))
						}()
						sentInput = true
						continue
					}
				}

				if idx := bytes.Index(lineBuf, passphraseTrigger); idx >= 0 {
					tail := lineBuf[idx+len(passphraseTrigger):]
					endRel := bytes.Index(tail, []byte("': "))
					if endRel < 0 {
						collected.Write(lineBuf[:idx])
						lineBuf = append(lineBuf[:0], lineBuf[idx:]...)
						break
					}
					promptEnd := idx + len(passphraseTrigger) + endRel + len("': ")
					prompt := string(lineBuf[idx : promptEnd-1])

					if !isLocalPassphrasePrompt(prompt) {
						// Not a local key — leave the prompt in the captured
						// output rather than hijacking it into the UI.
						collected.Write(lineBuf[:promptEnd])
						lineBuf = append(lineBuf[:0], lineBuf[promptEnd:]...)
						continue
					}

					collected.Write(lineBuf[:idx])
					lineBuf = append(lineBuf[:0], lineBuf[promptEnd:]...)

					reply := a.passphrases.request(a.ctx, owner, prompt)
					val, ok := <-reply
					if !ok {
						log.Printf("[tmiix paste] ssh pty passphrase cancelled owner=%s", owner)
						_ = cmd.Process.Kill()
						return collected.Bytes(), errors.New("cancelled")
					}
					if _, werr := ptmx.Write([]byte(val + "\n")); werr != nil {
						log.Printf("[tmiix paste] ssh pty passphrase write failed owner=%s err=%v", owner, werr)
						return collected.Bytes(), werr
					}
					log.Printf("[tmiix paste] ssh pty passphrase submitted owner=%s", owner)
					continue
				}

				if sentInput {
					collected.Write(lineBuf)
					lineBuf = lineBuf[:0]
					break
				}
				if len(lineBuf) > keepTail {
					flushLen := len(lineBuf) - keepTail
					collected.Write(lineBuf[:flushLen])
					lineBuf = append(lineBuf[:0], lineBuf[flushLen:]...)
				}
				break
			}
		}
		if rerr != nil {
			if rerr == io.EOF || errors.Is(rerr, os.ErrClosed) {
				break
			}
			if strings.Contains(rerr.Error(), "input/output error") {
				break
			}
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			log.Printf("[tmiix paste] ssh pty read failed owner=%s err=%v", owner, rerr)
			return collected.Bytes(), rerr
		}
	}
	if len(lineBuf) > 0 {
		collected.Write(lineBuf)
	}
	if werr := cmd.Wait(); werr != nil {
		log.Printf("[tmiix paste] ssh pty command failed owner=%s sent_input=%t err=%v output=%q", owner, sentInput, werr, strings.TrimSpace(collected.String()))
		return collected.Bytes(), werr
	}
	log.Printf("[tmiix paste] ssh pty transfer complete owner=%s sent_input=%t output_bytes=%d", owner, sentInput, collected.Len())
	return collected.Bytes(), nil
}
