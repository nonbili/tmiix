package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func newTestSSHKey(t *testing.T) (ed25519.PrivateKey, ssh.Signer) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return key, signer
}

type nativeSSHFixture struct {
	server      SSHServer
	hostKey     ssh.PublicKey
	connections chan *ssh.ServerConn
	banner      *atomic.Value // printed before the login
}

func startNativeSSHFixture(t *testing.T, passphrase string) nativeSSHFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SSH_AUTH_SOCK", "")
	sshDir := filepath.Join(home, ".ssh")
	if err := os.Mkdir(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}

	_, hostSigner := newTestSSHKey(t)
	userKey, userSigner := newTestSSHKey(t)
	var keyPEM *pem.Block
	var err error
	if passphrase == "" {
		keyPEM, err = ssh.MarshalPrivateKey(userKey, "")
	} else {
		keyPEM, err = ssh.MarshalPrivateKeyWithPassphrase(userKey, "", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(sshDir, "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(keyPEM), 0o600); err != nil {
		t.Fatal(err)
	}

	banner := new(atomic.Value)
	config := &ssh.ServerConfig{
		BannerCallback: func(ssh.ConnMetadata) string { text, _ := banner.Load().(string); return text },
		PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if conn, ok := meta.(io.Closer); ok && meta.User() == "drop" {
				_ = conn.Close()
			}
			if meta.User() != "test-user" || !bytes.Equal(key.Marshal(), userSigner.PublicKey().Marshal()) {
				return nil, fmt.Errorf("unauthorized key or user")
			}
			return nil, nil
		},
	}
	config.AddHostKey(hostSigner)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		_ = listener.Close()
	})

	addr := listener.Addr().(*net.TCPAddr)
	fixture := nativeSSHFixture{
		server: SSHServer{
			Name: "alias", Host: addr.IP.String(), Port: addr.Port,
			User: "test-user", FromConfig: true,
		},
		hostKey:     hostSigner.PublicKey(),
		connections: make(chan *ssh.ServerConn, 4),
		banner:      banner,
	}
	fixture.writeKnownHosts(t, fixture.hostKey)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
				defer stop()
				server, channels, requests, err := ssh.NewServerConn(conn, config)
				if err != nil {
					return
				}
				select {
				case fixture.connections <- server:
				case <-ctx.Done():
					return
				}
				go ssh.DiscardRequests(requests)
				for channel := range channels {
					if channel.ChannelType() == "direct-tcpip" {
						go serveNativeSSHTestForward(channel)
						continue
					}
					if channel.ChannelType() != "session" {
						_ = channel.Reject(ssh.UnknownChannelType, "session required")
						continue
					}
					stream, requests, err := channel.Accept()
					if err == nil {
						go serveNativeSSHTestSession(stream, requests)
					}
				}
			}()
		}
	}()
	return fixture
}

// serveNativeSSHTestForward connects a direct-tcpip channel, as sshd does for
// ssh -L.
func serveNativeSSHTestForward(newChannel ssh.NewChannel) {
	var target struct {
		Host       string
		Port       uint32
		OriginHost string
		OriginPort uint32
	}
	if err := ssh.Unmarshal(newChannel.ExtraData(), &target); err != nil {
		_ = newChannel.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	conn, err := net.Dial("tcp", net.JoinHostPort(target.Host, strconv.Itoa(int(target.Port))))
	if err != nil {
		_ = newChannel.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	channel, requests, err := newChannel.Accept()
	if err != nil {
		_ = conn.Close()
		return
	}
	go ssh.DiscardRequests(requests)
	go func() {
		_, _ = io.Copy(channel, conn)
		_ = channel.CloseWrite()
	}()
	_, _ = io.Copy(conn, channel)
	_ = conn.(*net.TCPConn).CloseWrite()
}

func (f nativeSSHFixture) writeKnownHosts(t *testing.T, key ssh.PublicKey) {
	t.Helper()
	var contents string
	if key != nil {
		addr := fmt.Sprintf("[%s]:%d", f.server.Host, f.server.Port)
		contents = knownhosts.Line([]string{addr}, key) + "\n"
	}
	if err := os.WriteFile(expandHome("~/.ssh/known_hosts"), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func serveNativeSSHTestSession(channel ssh.Channel, requests <-chan *ssh.Request) {
	defer channel.Close()
	var term, colorTerm string
	var copyDone <-chan struct{}
	for req := range requests {
		switch req.Type {
		case "env":
			var env struct{ Name, Value string }
			_ = ssh.Unmarshal(req.Payload, &env)
			if env.Name == "COLORTERM" {
				colorTerm = env.Value
			}
			_ = req.Reply(true, nil)
		case "pty-req":
			var pty struct {
				Term                      string
				Cols, Rows, Width, Height uint32
				Modes                     string
			}
			err := ssh.Unmarshal(req.Payload, &pty)
			term = pty.Term
			_ = req.Reply(err == nil && pty.Cols == 102 && pty.Rows == 33, nil)
		case "window-change":
			var size struct{ Cols, Rows, Width, Height uint32 }
			_ = ssh.Unmarshal(req.Payload, &size)
			fmt.Fprintf(channel, "%dx%d\n", size.Cols, size.Rows)
		case "exec":
			var command struct{ Value string }
			_ = ssh.Unmarshal(req.Payload, &command)
			_ = req.Reply(true, nil)
			switch command.Value {
			case "test-command":
				_, _ = io.WriteString(channel, "command output\n")
			case remoteCommand("sh", "-c", "cat"):
				_, _ = io.Copy(channel, channel)
			case "exit-130", "exit-255", "exit-129", "exit-137", "exit-143":
				status, _ := strconv.Atoi(strings.TrimPrefix(command.Value, "exit-"))
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(status)}))
				return
			case "killed":
				_, _ = channel.SendRequest("exit-signal", false, ssh.Marshal(struct {
					Signal     string
					CoreDumped bool
					Error      string
					Lang       string
				}{Signal: "HUP"}))
				return
			case "no-status":
				return
			case "interactive":
				fmt.Fprintf(channel.Stderr(), "%s %s\n", term, colorTerm)
				done := make(chan struct{})
				copyDone = done
				go func() {
					defer close(done)
					_, _ = io.Copy(channel, channel)
				}()
				continue
			}
			_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
			return
		default:
			_ = req.Reply(false, nil)
		}
	}
	if copyDone != nil {
		<-copyDone
	}
}

func TestNativeSSHCommandsAndTerminal(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	transport := &nativeTransport{}
	t.Cleanup(transport.close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	out, err := transport.run(ctx, f.server, "test-command", true)
	if err != nil || string(out) != "command output\n" {
		t.Fatalf("run output = %q, error = %v", out, err)
	}
	connection := <-f.connections
	// Include terminal EOF and arbitrary binary bytes to exercise channel stdin.
	input := bytes.Repeat([]byte{0, 4, '\n', 255}, 32*1024)
	out, err = transport.stream(ctx, f.server, "cat", bytes.NewReader(input))
	if err != nil || !bytes.Equal(out, input) {
		t.Fatalf("stream returned %d of %d bytes, error = %v", len(out), len(input), err)
	}

	terminal, err := transport.open(ctx, f.server, "interactive", "tab", terminalSize{cols: 102, rows: 33})
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	stop := context.AfterFunc(ctx, func() { _ = terminal.Close() })
	defer stop()
	read := func(want string) {
		t.Helper()
		got := make([]byte, len(want))
		if _, err := io.ReadFull(terminal, got); err != nil || string(got) != want {
			t.Fatalf("terminal read = %q, error = %v, want %q", got, err, want)
		}
	}
	read("xterm-256color truecolor\n")
	if _, err := io.WriteString(terminal, "terminal input\n"); err != nil {
		t.Fatal(err)
	}
	read("terminal input\n")
	if err := terminal.Resize(112, 37); err != nil {
		t.Fatal(err)
	}
	read("112x37\n")
	select {
	case <-f.connections:
		t.Fatal("operations opened more than one SSH connection")
	default:
	}

	// A dropped transport causes Wait to fail and the next operation to dial again.
	_ = connection.Close()
	if _, err := io.Copy(io.Discard, terminal); err != nil {
		t.Fatal(err)
	}
	if err := terminal.Wait(); err == nil {
		t.Fatal("terminal.Wait succeeded after losing the connection")
	}
	out, err = transport.run(ctx, f.server, "test-command", false)
	if err != nil || string(out) != "command output\n" {
		t.Fatalf("run after disconnect output = %q, error = %v", out, err)
	}
}

func TestRemoteShellExitedNative(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	transport := &nativeTransport{}
	t.Cleanup(transport.close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for command, want := range map[string]bool{
		"exit-130": true, "exit-255": true, "exit-129": false, "exit-137": false, "exit-143": false, "killed": false, "no-status": false,
	} {
		terminal, err := transport.open(ctx, f.server, command, "tab", terminalSize{cols: 102, rows: 33})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, terminal)
		err = terminal.Wait()
		_ = terminal.Close()
		if err == nil || remoteShellExited(err) != want {
			t.Errorf("%s: remoteShellExited(%v) = %v, want %v", command, err, !want, want)
		}
	}
}

func TestNativeSSHRejectsUntrustedHostKeys(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	_, wrongSigner := newTestSSHKey(t)
	transport := &nativeTransport{}
	t.Cleanup(transport.close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, test := range []struct {
		key  ssh.PublicKey
		want string
	}{
		{wrongSigner.PublicKey(), "SSH host key mismatch"},
		{nil, "unknown SSH host key"},
	} {
		f.writeKnownHosts(t, test.key)
		if _, err := transport.run(ctx, f.server, "test-command", true); err == nil || !bytes.Contains([]byte(err.Error()), []byte(test.want)) {
			t.Fatalf("run error = %v, want %q", err, test.want)
		}
	}
}

func TestNativeSSHEncryptedIdentityUsesPassphraseRegistry(t *testing.T) {
	const passphrase = "test passphrase"
	f := startNativeSSHFixture(t, passphrase)
	keyPath := expandHome("~/.ssh/id_ed25519")
	app := NewApp()
	transport := &nativeTransport{prompt: app.unlockSSHKey}
	t.Cleanup(transport.close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := transport.run(ctx, f.server, "test-command", false); err == nil || ctx.Err() != nil {
		t.Fatalf("quiet run should fail without prompting, got %v (context %v)", err, ctx.Err())
	}

	// Use an explicit IdentityFile and submit through the same binding the UI uses.
	f.server.IdentityFile = keyPath
	done := make(chan error, 1)
	go func() {
		out, err := transport.run(ctx, f.server, "test-command", true)
		if err == nil && string(out) != "command output\n" {
			err = fmt.Errorf("unexpected output %q", out)
		}
		done <- err
	}()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			t.Fatalf("command completed before prompt was submitted: %v", err)
		case <-ctx.Done():
			t.Fatal("no passphrase prompt received")
		case <-ticker.C:
			var req *passphraseRequest
			app.passphrases.mu.Lock()
			for _, pending := range app.passphrases.pending {
				req = pending
				break
			}
			app.passphrases.mu.Unlock()
			if req == nil {
				continue
			}
			if req.owner != f.server.Name || parsePassphraseKeyPath(req.prompt) != keyPath || req.cacheInAgent {
				t.Fatalf("unexpected registry request: %+v", req)
			}
			quietCtx, cancelQuiet := context.WithTimeout(ctx, 25*time.Millisecond)
			_, quietErr := transport.run(quietCtx, f.server, "test-command", false)
			cancelQuiet()
			if !errors.Is(quietErr, context.DeadlineExceeded) {
				t.Fatalf("quiet probe should wait for the pending connection, got %v", quietErr)
			}

			quietDone := make(chan error, 1)
			go func() {
				out, err := transport.run(ctx, f.server, "test-command", false)
				if err == nil && string(out) != "command output\n" {
					err = fmt.Errorf("unexpected quiet probe output %q", out)
				}
				quietDone <- err
			}()
			app.SubmitPassphrase(req.id, passphrase, false)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if err := <-quietDone; err != nil {
				t.Fatal(err)
			}
			connection := <-f.connections
			_ = connection.Close()
			// The reconnect can succeed in quiet mode only if the decrypted
			// signer was retained after the first connection.
			out, err := transport.run(ctx, f.server, "test-command", false)
			if err != nil || string(out) != "command output\n" {
				t.Fatalf("quiet reconnect output = %q, error = %v", out, err)
			}
			transport.close()
			transport.mu.Lock()
			defer transport.mu.Unlock()
			if len(transport.signers) != 0 {
				t.Fatal("decrypted signer retained after shutdown")
			}
			return
		}
	}
}

func TestNativeSSHHostTrustAndQuietProbes(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	path := expandHome("~/.ssh/known_hosts")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	prompts := 0
	trust := func(_ context.Context, _ string, host sshHostTrust) error {
		prompts++
		if host.KeyType != f.hostKey.Type() || host.Fingerprint != ssh.FingerprintSHA256(f.hostKey) ||
			host.Address != fmt.Sprintf("%s:%d", f.server.Host, f.server.Port) {
			return fmt.Errorf("unexpected host prompt: %+v", host)
		}
		return nil
	}
	transport := &nativeTransport{trust: trust}
	t.Cleanup(transport.close)
	if _, err := transport.run(ctx, f.server, "test-command", false); err == nil || prompts != 0 {
		t.Fatalf("quiet unknown host: prompts = %d, err = %v", prompts, err)
	}
	if _, err := transport.run(ctx, f.server, "test-command", true); err != nil || prompts != 1 {
		t.Fatalf("trust and continue: prompts = %d, err = %v", prompts, err)
	}
	transport.close()
	stat, err := os.Stat(path)
	if err != nil || stat.Mode().Perm() != 0o600 {
		t.Fatalf("known_hosts permissions: %v, %v", stat, err)
	}
	second := &nativeTransport{trust: trust}
	t.Cleanup(second.close)
	if _, err := second.run(ctx, f.server, "test-command", false); err != nil || prompts != 1 {
		t.Fatalf("known host: prompts = %d, err = %v", prompts, err)
	}
	if err := removeKnownSSHHost(path, f.server.sshAddress()); err != nil {
		t.Fatal(err)
	}
	second.forgetHost(f.server.sshAddress())
	if _, err := second.run(ctx, f.server, "test-command", false); err == nil || prompts != 1 {
		t.Fatalf("removed host quiet probe: prompts = %d, err = %v", prompts, err)
	}
	if _, err := second.run(ctx, f.server, "test-command", true); err != nil || prompts != 2 {
		t.Fatalf("removed host interactive probe: prompts = %d, err = %v", prompts, err)
	}

	second.close()
	_, wrong := newTestSSHKey(t)
	f.writeKnownHosts(t, wrong.PublicKey())
	mismatch := &nativeTransport{trust: trust}
	t.Cleanup(mismatch.close)
	if _, err := mismatch.run(ctx, f.server, "test-command", true); err == nil ||
		!bytes.Contains([]byte(err.Error()), []byte("host key mismatch")) || prompts != 2 {
		t.Fatalf("host mismatch: prompts = %d, err = %v", prompts, err)
	}
}

func TestCheckClientsClosesSilentConnection(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	// Forwards the connection, and can go silent without closing it.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var silent atomic.Bool
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			upstream, err := net.Dial("tcp", net.JoinHostPort(f.server.Host, strconv.Itoa(f.server.Port)))
			if err != nil {
				_ = conn.Close()
				return
			}
			forward := func(to, from net.Conn) {
				defer to.Close()
				buf := make([]byte, 4096)
				for {
					n, err := from.Read(buf)
					if err != nil {
						return
					}
					if !silent.Load() {
						_, _ = to.Write(buf[:n])
					}
				}
			}
			go forward(upstream, conn)
			go forward(conn, upstream)
		}
	}()
	server := f.server
	server.Port = listener.Addr().(*net.TCPAddr).Port
	transport := &nativeTransport{trust: func(context.Context, string, sshHostTrust) error { return nil }}
	t.Cleanup(transport.close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := transport.client(ctx, server, "tab", true)
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = client.Wait(); close(ended) }()

	transport.checkClients(200 * time.Millisecond)
	select {
	case <-ended:
		t.Fatal("closed a connection that answers")
	case <-time.After(500 * time.Millisecond):
	}
	silent.Store(true)
	transport.checkClients(200 * time.Millisecond)
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("kept a connection that does not answer")
	}
}

func TestClientOutlivesCancelledDialOfAnotherCaller(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	f.writeKnownHosts(t, nil)
	asked := make(chan struct{}, 2)
	first := true
	transport := &nativeTransport{trust: func(ctx context.Context, _ string, _ sshHostTrust) error {
		asked <- struct{}{}
		if first {
			first = false
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}}
	t.Cleanup(transport.close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dialCtx, cancelDial := context.WithCancel(ctx)
	go func() { _, _ = transport.client(dialCtx, f.server, "closed", true) }()
	<-asked
	result := make(chan error, 1)
	go func() {
		_, err := transport.client(ctx, f.server, "waiting", true)
		result <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancelDial()
	if err := <-result; err != nil {
		t.Fatalf("waiting caller failed: %v", err)
	}
}

func TestDisconnectWaitsForTabs(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := NewApp()
	app.ctx = context.Background()
	t.Cleanup(app.nativeSSH.close)
	client, err := app.nativeSSH.client(context.Background(), f.server, "", false)
	if err != nil {
		t.Fatal(err)
	}
	connected := func() bool {
		app.nativeSSH.mu.Lock()
		defer app.nativeSSH.mu.Unlock()
		return app.nativeSSH.clients[f.server] == client
	}
	app.tabs["tab"] = &ptySession{serverName: f.server.Name}
	app.DisconnectServer(f.server.Name)
	if !connected() {
		t.Fatal("disconnected an open tab")
	}
	app.CloseTab("tab")
	if connected() {
		t.Fatal("still connected after the last tab closed")
	}
}
