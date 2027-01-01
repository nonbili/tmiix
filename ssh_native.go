package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const nativeSSHTimeout = 15 * time.Second

type nativeTransport struct {
	// prompt passes the key's passphrase to open, which fails if it is wrong.
	// Its own error means that there was no passphrase to try.
	prompt func(ctx context.Context, owner, path string, open func(passphrase string) error) error
	trust  func(context.Context, string, sshHostTrust) error
	// unlocked, if set, runs after a key was decrypted with its passphrase.
	unlocked func()

	mu         sync.Mutex
	clients    map[SSHServer]*ssh.Client
	connecting map[SSHServer]*nativeConnectionAttempt
	signers    map[string]cachedSSHSigner
	closed     bool
}

type nativeConnectionAttempt struct {
	done   chan struct{}
	client *ssh.Client
	err    error
	prompt bool
	cancel context.CancelFunc
}

type cachedSSHSigner struct {
	digest [sha256.Size]byte
	signer ssh.Signer
}

func (t *nativeTransport) client(ctx context.Context, server SSHServer, owner string, prompt bool) (*ssh.Client, error) {
	for {
		t.mu.Lock()
		if t.closed || ctx.Err() != nil {
			t.mu.Unlock()
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, context.Canceled
		}
		if client := t.clients[server]; client != nil {
			t.mu.Unlock()
			return client, nil
		}
		if pending := t.connecting[server]; pending != nil {
			t.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-pending.done:
				// An interactive caller can retry a failed quiet handshake with
				// prompting enabled. Quiet callers only share the result.
				if pending.err != nil && prompt && !pending.prompt {
					continue
				}
				// Only the caller that was dialing gave up, for example as its
				// tab reconnects or was closed.
				if errors.Is(pending.err, context.Canceled) {
					continue
				}
				return pending.client, pending.err
			}
		}
		if t.connecting == nil {
			t.connecting = make(map[SSHServer]*nativeConnectionAttempt)
			t.clients = make(map[SSHServer]*ssh.Client)
		}
		dialCtx, cancel := context.WithCancel(ctx)
		pending := &nativeConnectionAttempt{done: make(chan struct{}), prompt: prompt, cancel: cancel}
		t.connecting[server] = pending
		t.mu.Unlock()

		client, err := t.dial(dialCtx, server, owner, prompt)
		t.mu.Lock()
		if err == nil {
			if t.closed || dialCtx.Err() != nil {
				_ = client.Close()
				client, err = nil, context.Canceled
			} else {
				t.clients[server] = client
				done := make(chan struct{})
				go t.watchClient(server, client, done)
				go keepNativeSSHAlive(client, done)
			}
		}
		pending.client, pending.err = client, err
		delete(t.connecting, server)
		close(pending.done)
		t.mu.Unlock()
		cancel()
		return client, err
	}
}

func (t *nativeTransport) watchClient(server SSHServer, client *ssh.Client, done chan<- struct{}) {
	_ = client.Wait()
	close(done)
	t.forgetClient(server, client)
}

func (t *nativeTransport) forgetClient(server SSHServer, client *ssh.Client) {
	t.mu.Lock()
	if t.clients[server] == client {
		delete(t.clients, server)
	}
	t.mu.Unlock()
	_ = client.Close()
}

// disconnect closes the connections to the server with this name.
func (t *nativeTransport) disconnect(name string) {
	t.mu.Lock()
	var clients []*ssh.Client
	for server, client := range t.clients {
		if server.Name == name {
			delete(t.clients, server)
			clients = append(clients, client)
		}
	}
	t.mu.Unlock()
	for _, client := range clients {
		_ = client.Close()
	}
}

func (t *nativeTransport) forgetHost(token string) {
	token = knownHostToken(token)
	t.mu.Lock()
	var clients []*ssh.Client
	for server, client := range t.clients {
		if knownHostMatches(token, server.sshAddress()) {
			delete(t.clients, server)
			clients = append(clients, client)
		}
	}
	for server, attempt := range t.connecting {
		if knownHostMatches(token, server.sshAddress()) {
			attempt.cancel()
		}
	}
	t.mu.Unlock()
	for _, client := range clients {
		_ = client.Close()
	}
}

// lock forgets decrypted keys and drops every connection, but unlike close
// leaves the transport usable.
func (t *nativeTransport) lock() {
	t.mu.Lock()
	clients := t.clients
	if clients != nil {
		t.clients = make(map[SSHServer]*ssh.Client)
	}
	t.signers = nil
	for _, attempt := range t.connecting {
		attempt.cancel()
	}
	t.mu.Unlock()
	for _, client := range clients {
		_ = client.Close()
	}
}

func (t *nativeTransport) close() {
	t.mu.Lock()
	t.closed = true
	clients := t.clients
	t.clients = nil
	t.signers = nil
	t.mu.Unlock()
	for _, client := range clients {
		_ = client.Close()
	}
}

// checkClients closes the connections that do not answer within timeout. While
// an app is in the background its connections can end without it being told.
func (t *nativeTransport) checkClients(timeout time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for server, client := range t.clients {
		go func() {
			alive := make(chan error, 1)
			go func() {
				_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
				alive <- err
			}()
			select {
			case err := <-alive:
				if err == nil {
					return
				}
			case <-time.After(timeout):
			}
			t.forgetClient(server, client)
		}()
	}
}

func keepNativeSSHAlive(client *ssh.Client, done <-chan struct{}) {
	const interval = 10 * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	// At most one request can be outstanding because SSH global replies are
	// ordered. Close after three ticks without a reply, including the send.
	var reply <-chan error
	missed := 0
	for {
		select {
		case <-done:
			return
		case err := <-reply:
			if err != nil {
				return
			}
			reply = nil
			missed = 0
		case <-ticker.C:
			if reply == nil {
				result := make(chan error, 1)
				reply = result
				go func() {
					// A server that rejects the request is still alive.
					_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
					result <- err
				}()
			}
			missed++
			if missed >= 3 {
				_ = client.Close()
				return
			}
		}
	}
}

func (server SSHServer) sshAddress() string {
	host := strings.TrimPrefix(strings.TrimSuffix(server.Host, "]"), "[")
	port := server.Port
	if port == 0 {
		port = 22
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// agentApprovalTimeout is the time to approve a signature, for example by
// touching a hardware key. Servers give up on a login after about as long.
const agentApprovalTimeout = 2 * time.Minute

// agentSigner lets a signature take longer than the network handshake may.
type agentSigner struct {
	ssh.AlgorithmSigner
	ctx    context.Context
	agent  net.Conn
	server net.Conn
}

func (s agentSigner) Sign(rand io.Reader, data []byte) (*ssh.Signature, error) {
	defer s.allowApproval()()
	return s.AlgorithmSigner.Sign(rand, data)
}

func (s agentSigner) SignWithAlgorithm(rand io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	defer s.allowApproval()()
	return s.AlgorithmSigner.SignWithAlgorithm(rand, data, algorithm)
}

func (s agentSigner) allowApproval() (done func()) {
	stop := context.AfterFunc(s.ctx, func() { _ = s.agent.Close() })
	_ = s.agent.SetDeadline(time.Now().Add(agentApprovalTimeout))
	_ = s.server.SetDeadline(time.Time{})
	return func() {
		stop()
		_ = s.server.SetDeadline(time.Now().Add(nativeSSHTimeout))
	}
}

func (t *nativeTransport) dial(ctx context.Context, server SSHServer, owner string, prompt bool) (*ssh.Client, error) {
	sshDir, err := sshDirectory()
	if err != nil {
		return nil, err
	}
	address := server.sshAddress()
	username := server.User
	if username == "" {
		localUser, err := user.Current()
		if err != nil {
			return nil, fmt.Errorf("determine SSH user: %w", err)
		}
		username = localUser.Username
	}
	knownHostsPath := filepath.Join(sshDir, "known_hosts")
	dialer := net.Dialer{Timeout: nativeSSHTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, sshDialError(address, err)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(nativeSSHTimeout))

	// Set if the server's host key is not trusted.
	var hostKeyErr error
	config := &ssh.ClientConfig{
		User:              username,
		HostKeyAlgorithms: hostKeyAlgorithms(knownHostsPath, address, conn.RemoteAddr()),
		HostKeyCallback: func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			knownHostsMu.Lock()
			unknown, err := checkKnownHost(knownHostsPath, hostname, remote, key)
			knownHostsMu.Unlock()
			if !unknown || !prompt || t.trust == nil {
				hostKeyErr = err
				return err
			}
			_ = conn.SetDeadline(time.Time{})
			trustErr := t.trust(ctx, owner, sshHostTrust{
				Address: hostname, KeyType: key.Type(), Fingerprint: ssh.FingerprintSHA256(key),
			})
			_ = conn.SetDeadline(time.Now().Add(nativeSSHTimeout))
			if trustErr != nil {
				hostKeyErr = trustErr
				return trustErr
			}
			return trustKnownHost(knownHostsPath, hostname, remote, key)
		},
	}

	// The auth callback runs after host verification. Try agent signers first,
	// then load each key only as needed.
	var agentConn net.Conn
	defer func() {
		if agentConn != nil {
			_ = agentConn.Close()
		}
	}()
	sock := sshAgentSocket()
	var keyPaths []string
	for _, name := range defaultSSHKeyNames {
		keyPaths = append(keyPaths, filepath.Join(sshDir, name))
	}
	explicit := server.IdentityFile != "" && !strings.EqualFold(server.IdentityFile, "none")
	if explicit {
		path := identityPath(server.IdentityFile, sshDir)
		keyPaths = slices.DeleteFunc(keyPaths, func(defaultPath string) bool { return defaultPath == path })
		keyPaths = append([]string{path}, keyPaths...)
	}
	findOnlyKey := server.IdentityFile == ""
	var keyErr error
	// A default key that is not usable matters only if no other key was.
	var defaultKeyErr error
	var offered []sshOfferedKey
	// Set once the server has turned down everything there is to offer.
	var authErr error
	serverName := server.Name
	if serverName == "" {
		serverName = server.Host
	}
	config.AuthCallback = func(auth *ssh.ClientAuthContext) (ssh.AuthMethod, error) {
		if !slices.Contains(auth.AllowedMethods, "publickey") {
			authErr = sshAuthError(serverName, username, sshDir, auth, offered)
			return nil, nil
		}
		if sock != "" {
			agentDialer := net.Dialer{Timeout: 2 * time.Second}
			agentConn, _ = agentDialer.DialContext(ctx, "unix", sock)
			sock = ""
			if agentConn != nil {
				_ = agentConn.SetDeadline(time.Now().Add(2 * time.Second))
				if signers, err := agent.NewClient(agentConn).Signers(); err == nil && len(signers) > 0 {
					for i, signer := range signers {
						signers[i] = agentSigner{signer.(ssh.AlgorithmSigner), ctx, agentConn, conn}
					}
					offered = append(offered, sshOfferedKey{name: "the keys in the SSH agent"})
					return ssh.PublicKeys(signers...), nil
				}
			}
		}
		for {
			if len(keyPaths) == 0 && findOnlyKey {
				findOnlyKey = false
				// The default names were tried already.
				path := onlyDefaultSSHKey(sshDir)
				if path != "" && !slices.Contains(defaultSSHKeyNames, filepath.Base(path)) {
					keyPaths = []string{path}
				}
			}
			if len(keyPaths) == 0 {
				break
			}
			path := keyPaths[0]
			keyPaths = keyPaths[1:]
			isExplicit := explicit
			explicit = false
			data, err := os.ReadFile(path)
			if err != nil {
				if isExplicit {
					keyErr = sshIdentityError(path, err)
				} else if !errors.Is(err, os.ErrNotExist) {
					defaultKeyErr = sshIdentityError(path, err)
				}
				continue
			}
			digest := sha256.Sum256(data)
			t.mu.Lock()
			cached := t.signers[filepath.Clean(path)]
			t.mu.Unlock()
			if cached.signer != nil && cached.digest == digest {
				offered = append(offered, sshOfferedKey{fmt.Sprintf("SSH key %q", filepath.Base(path)), cached.signer.PublicKey().Type()})
				return ssh.PublicKeys(cached.signer), nil
			}
			signer, err := ssh.ParsePrivateKey(data)
			var encrypted *ssh.PassphraseMissingError
			if errors.As(err, &encrypted) && prompt && t.prompt != nil {
				// User input may take longer than the network handshake.
				_ = conn.SetDeadline(time.Time{})
				promptErr := t.prompt(ctx, owner, path, func(passphrase string) error {
					signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
					return err
				})
				_ = conn.SetDeadline(time.Now().Add(nativeSSHTimeout))
				if promptErr != nil {
					return nil, promptErr
				}
				if err == nil {
					t.mu.Lock()
					// lock cancels ctx while holding mu, so a key decrypted by an
					// interrupted attempt is never cached.
					if !t.closed && ctx.Err() == nil {
						if t.signers == nil {
							t.signers = make(map[string]cachedSSHSigner)
						}
						t.signers[filepath.Clean(path)] = cachedSSHSigner{digest: digest, signer: signer}
						if t.unlocked != nil {
							go t.unlocked()
						}
					}
					t.mu.Unlock()
				}
			}
			if err != nil {
				if isExplicit || encrypted != nil {
					keyErr = sshIdentityError(path, err)
				} else {
					defaultKeyErr = sshIdentityError(path, err)
				}
				continue
			}
			offered = append(offered, sshOfferedKey{fmt.Sprintf("SSH key %q", filepath.Base(path)), signer.PublicKey().Type()})
			return ssh.PublicKeys(signer), nil
		}
		authErr = keyErr
		if authErr == nil && len(offered) == 0 {
			authErr = defaultKeyErr
		}
		if authErr == nil {
			authErr = sshAuthError(serverName, username, sshDir, auth, offered)
		}
		return nil, nil
	}
	sshConn, channels, requests, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Any other error means that the login did not get as far as a refusal,
		// for example because the agent could not sign or the connection broke.
		if authErr != nil && strings.Contains(err.Error(), "ssh: unable to authenticate") {
			return nil, &loginRejectedError{authErr}
		}
		err = fmt.Errorf("connect SSH to %s: %w", address, err)
		if hostKeyErr != nil || strings.Contains(err.Error(), "Too many authentication failures") {
			return nil, &loginRejectedError{err}
		}
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(sshConn, channels, requests), nil
}

func (t *nativeTransport) session(ctx context.Context, server SSHServer, owner string, prompt bool) (*ssh.Session, error) {
	client, err := t.client(ctx, server, owner, prompt)
	if err != nil {
		return nil, err
	}
	session, err := client.NewSession()
	var rejected *ssh.OpenChannelError
	if err == nil || errors.As(err, &rejected) {
		return session, err
	}
	// Retry only opening the channel. A failed command may already have run.
	t.forgetClient(server, client)
	client, err = t.client(ctx, server, owner, prompt)
	if err != nil {
		return nil, err
	}
	return client.NewSession()
}

func (t *nativeTransport) run(ctx context.Context, server SSHServer, command string, prompt bool) ([]byte, error) {
	out, err := t.command(ctx, server, command, nil, prompt)
	if err != nil && strings.TrimSpace(string(out)) != "" {
		return out, fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return out, err
}

func (t *nativeTransport) stream(ctx context.Context, server SSHServer, script string, input io.Reader) ([]byte, error) {
	return t.command(ctx, server, remoteCommand("sh", "-c", script), input, true)
}

func (t *nativeTransport) command(ctx context.Context, server SSHServer, command string, input io.Reader, prompt bool) ([]byte, error) {
	session, err := t.session(ctx, server, server.Name, prompt)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	stop := context.AfterFunc(ctx, func() { _ = session.Close() })
	defer stop()
	session.Stdin = input
	return session.CombinedOutput(command)
}

type sshTerminal struct {
	*io.PipeReader
	stdin   io.WriteCloser
	session *ssh.Session
	done    chan struct{}
	waitErr error
}

func (t *nativeTransport) open(ctx context.Context, server SSHServer, command, owner string, size terminalSize) (terminalStream, error) {
	session, err := t.session(ctx, server, owner, true)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = session.Close() })
	defer stop()
	_ = session.Setenv("COLORTERM", "truecolor")
	_ = session.Setenv("TERM_PROGRAM", "tmiix")
	if !size.valid() {
		size = terminalSize{cols: 80, rows: 24}
	}
	if err := session.RequestPty(terminalType, int(size.rows), int(size.cols), nil); err != nil {
		_ = session.Close()
		return nil, err
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		return nil, err
	}
	reader, writer := io.Pipe()
	session.Stdout, session.Stderr = writer, writer
	if command == "" {
		err = session.Shell()
	} else {
		err = session.Start(command)
	}
	if err != nil {
		_ = session.Close()
		_ = reader.Close()
		_ = writer.Close()
		return nil, err
	}
	terminal := &sshTerminal{PipeReader: reader, stdin: stdin, session: session, done: make(chan struct{})}
	go func() {
		terminal.waitErr = session.Wait()
		close(terminal.done)
		_ = writer.Close()
	}()
	return terminal, nil
}

func (t *sshTerminal) Write(data []byte) (int, error) {
	return t.stdin.Write(data)
}

func (t *sshTerminal) Resize(cols, rows uint16) error {
	return t.session.WindowChange(int(rows), int(cols))
}

func (t *sshTerminal) Close() error {
	_ = t.PipeReader.Close()
	return t.session.Close()
}

func (t *sshTerminal) Wait() error {
	<-t.done
	return t.waitErr
}
