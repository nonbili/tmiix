//go:build !android && !ios

package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// newOpenSSHForwardApp runs the real ssh client against the fixture. OpenSSH
// does not take its files from $HOME, so a wrapper on PATH passes them.
func newOpenSSHForwardApp(t *testing.T, f nativeSSHFixture, extraConfig string) *App {
	t.Helper()
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("ssh is not installed")
	}
	sshDir := filepath.Join(os.Getenv("HOME"), ".ssh")
	config := filepath.Join(t.TempDir(), "config")
	content := fmt.Sprintf("UserKnownHostsFile %s\nGlobalKnownHostsFile /dev/null\nIdentityFile %s\nIdentitiesOnly yes\n%s\n",
		filepath.Join(sshDir, "known_hosts"), filepath.Join(sshDir, "id_ed25519"), extraConfig)
	if err := os.WriteFile(config, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nexec %s -F %s \"$@\"\n", shellQuote(ssh), shellQuote(config))
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	app := newForwardTestApp(t, f)
	app.sshBackend = openSSHTransport{app: app}
	return app
}

func waitForward(t *testing.T, app *App, f PortForward, what string, ok func(PortForwardStatus) bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !ok(app.forwards.status(f)) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until forward is %s: %+v", what, app.forwards.status(f))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func saveTestForward(t *testing.T, app *App, server string, remotePort int) PortForward {
	t.Helper()
	saved, err := app.SavePortForward(PortForward{Server: server, LocalPort: freeLocalPort(t), RemotePort: remotePort})
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func TestOpenSSHForwardCarriesTrafficReconnectsAndStops(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	echo := startEchoServer(t)
	first := saveTestForward(t, app, f.server.Name, echo.Port)
	second := saveTestForward(t, app, f.server.Name, echo.Port)

	if err := app.StartPortForward(first.ID); err != nil {
		t.Fatal(err)
	}
	connection := <-f.connections
	if err := app.StartPortForward(second.ID); err != nil {
		t.Fatal(err)
	}
	<-f.connections
	echoThrough(t, first.LocalPort, "first")
	echoThrough(t, second.LocalPort, "second")
	if status := app.forwards.status(first); !status.Running || !status.Connected || status.Error != "" {
		t.Fatalf("status = %+v", status)
	}

	_ = connection.Close()
	waitForward(t, app, first, "disconnected", func(s PortForwardStatus) bool { return !s.Connected })
	waitForward(t, app, first, "connected again", func(s PortForwardStatus) bool { return s.Connected })
	echoThrough(t, first.LocalPort, "reconnected")

	// Stopping one frees its port at once and leaves the other alone.
	app.StopPortForward(first.ID)
	listener, err := net.Listen("tcp", first.localAddress())
	if err != nil {
		t.Fatalf("port is still in use after stop: %v", err)
	}
	_ = listener.Close()
	echoThrough(t, second.LocalPort, "still on")
	if err := app.StartPortForward(first.ID); err != nil {
		t.Fatalf("start again: %v", err)
	}
	echoThrough(t, first.LocalPort, "on again")
}

// The forwards in ~/.ssh/config belong to the user's terminals: they must neither
// break ours nor be opened by it.
func TestOpenSSHForwardIgnoresForwardsInConfig(t *testing.T) {
	busy := startEchoServer(t)
	f := startNativeSSHFixture(t, "")
	own, other := freeLocalPort(t), freeLocalPort(t)
	app := newOpenSSHForwardApp(t, f, fmt.Sprintf(`ExitOnForwardFailure yes
ControlMaster auto
ControlPath /nonexistent/%%C
ControlPersist yes
LocalForward 127.0.0.1:%d 127.0.0.1:1
LocalForward 127.0.0.1:%d localhost:1
LocalForward 127.0.0.1:%d 127.0.0.1:1`, busy.Port, own, other))
	saved, err := app.SavePortForward(PortForward{Server: f.server.Name, LocalPort: own, RemotePort: busy.Port})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.StartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	echoThrough(t, own, "hello")
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", itoa(other)))
	if err != nil {
		t.Fatalf("the forward also opened a port of the config: %v", err)
	}
	_ = listener.Close()
}

func TestOpenSSHForwardStopsDespiteForkInConfig(t *testing.T) {
	if exec.Command("ssh", "-G", "-F", "/dev/null", "-o", "ForkAfterAuthentication=no", "x").Run() != nil {
		t.Skip("ssh has no ForkAfterAuthentication")
	}
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "ForkAfterAuthentication yes")
	echo := startEchoServer(t)
	saved := saveTestForward(t, app, f.server.Name, echo.Port)
	if err := app.StartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	echoThrough(t, saved.LocalPort, "hello")
	if status := app.forwards.status(saved); !status.Connected {
		t.Fatalf("status = %+v", status)
	}
	app.StopPortForward(saved.ID)
	listener, err := net.Listen("tcp", saved.localAddress())
	if err != nil {
		t.Fatalf("port is still in use after stop: %v", err)
	}
	_ = listener.Close()
}

func TestOpenSSHTunnelErrors(t *testing.T) {
	for output, rejected := range map[string]bool{
		"me@host: Permission denied (publickey).":                                                       true,
		"Received disconnect from 10.0.0.1 port 22:2: Too many authentication failures\r\nDisconnected": true,
		"Host key verification failed.":                                                                 true,
		"ssh: connect to host x port 22: Permission denied":                                             false,
		`Load key "/home/me/.ssh/id": Permission denied`:                                                false,
		"ssh: connect to host x port 22: Network is unreachable":                                        false,
	} {
		tunnel := &openSSHTunnel{output: []byte(output)}
		if err := tunnel.Err(); errors.Is(err, errTunnelRejected) != rejected {
			t.Errorf("%q: error = %v", output, err)
		}
	}
	// A program on the server that refuses a connection is not a denied login.
	tunnel := &openSSHTunnel{connected: true, output: []byte("channel 2: open failed: connect failed: Permission denied\r\nTimeout, server x not responding.\r\n")}
	if err := tunnel.Err(); errors.Is(err, errTunnelRejected) || err.Error() != "Timeout, server x not responding." {
		t.Errorf("error after connecting = %v", err)
	}
}

// The ssh that ProxyJump starts does not get BatchMode, so it still prompts.
func TestAutoForwardNeverPrompts(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	forward := saveTestForward(t, app, f.server.Name, 1)
	forward.AutoStart = true
	if _, err := app.SavePortForward(forward); err != nil {
		t.Fatal(err)
	}
	path, _ := exec.LookPath("ssh")
	for _, prompt := range []string{
		"Enter passphrase for key '" + filepath.Join(os.Getenv("HOME"), ".ssh", "id_ed25519") + "': ",
		"me@bastion's password: ",
	} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\n[ \"$1\" = -G ] && exit 0\nprintf '%s' "+shellQuote(prompt)+"\nsleep 60\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := openSSHTransport{app: app}.openTunnel(t.Context(), f.server, forward, false)
		if !errors.Is(err, errTunnelRejected) {
			t.Fatalf("%q: error = %v", prompt, err)
		}
		app.passphrases.mu.Lock()
		pending := len(app.passphrases.pending)
		app.passphrases.mu.Unlock()
		if pending != 0 {
			t.Fatalf("%q opened a dialog", prompt)
		}
	}
}

func TestOpenSSHForwardReportsFailures(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	saved := saveTestForward(t, app, f.server.Name, 1)

	// ssh itself finds the port taken, after the check in StartPortForward.
	busy, err := net.Listen("tcp", saved.localAddress())
	if err != nil {
		t.Fatal(err)
	}
	_, err = openSSHTransport{app: app}.openTunnel(t.Context(), func() SSHServer { s := f.server; s.FromConfig = false; return s }(), saved, false)
	if err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("error for a busy port = %v", err)
	}
	_ = busy.Close()

	f.writeKnownHosts(t, nil)
	if err := app.StartPortForward(saved.ID); err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Fatalf("error for an unknown host = %v", err)
	}
	f.writeKnownHosts(t, f.hostKey)

	server := f.server
	server.FromConfig = false
	server.User = "someone-else"
	if err := saveServers([]SSHServer{server}); err != nil {
		t.Fatal(err)
	}
	if err := app.StartPortForward(saved.ID); err == nil || !strings.Contains(err.Error(), "Permission denied") {
		t.Fatalf("error for a refused login = %v", err)
	}
	if status := app.forwards.status(saved); status.Running || status.Error == "" {
		t.Fatalf("status after a refused login = %+v", status)
	}
}

func TestOpenSSHForwardAsksForPassphrase(t *testing.T) {
	f := startNativeSSHFixture(t, "secret")
	app := newOpenSSHForwardApp(t, f, "")
	echo := startEchoServer(t)
	saved := saveTestForward(t, app, f.server.Name, echo.Port)

	started := make(chan error, 1)
	start := func() { started <- app.StartPortForward(saved.ID) }
	pending := func() string {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			app.passphrases.mu.Lock()
			for id := range app.passphrases.pending {
				app.passphrases.mu.Unlock()
				return id
			}
			app.passphrases.mu.Unlock()
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("no passphrase prompt")
		return ""
	}

	go start()
	app.CancelPassphrase(pending())
	if err := <-started; err == nil {
		t.Fatal("started after the prompt was cancelled")
	}

	go start()
	pending()
	app.StopPortForward(saved.ID)
	if err := <-started; err != nil {
		t.Fatalf("stop during the prompt: %v", err)
	}

	go start()
	app.passphrases.resolve(pending(), "secret")
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	echoThrough(t, saved.LocalPort, "unlocked")
}

func TestAutoForwardsStartByThemselves(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	echo := startEchoServer(t)
	auto := saveTestForward(t, app, f.server.Name, echo.Port)
	auto.Name, auto.AutoStart = " Web app ", true
	if _, err := app.SavePortForward(auto); err != nil {
		t.Fatal(err)
	}
	manual := saveTestForward(t, app, f.server.Name, echo.Port)

	// A new app has only the file, as after a restart.
	restarted := NewApp()
	restarted.sshBackendOnce.Do(func() { restarted.sshBackend = openSSHTransport{app: restarted} })
	t.Cleanup(restarted.stopAllForwards)
	restarted.startAutoForwards()
	waitForward(t, restarted, auto, "connected", func(s PortForwardStatus) bool { return s.Connected })
	echoThrough(t, auto.LocalPort, "hello")
	statuses, err := restarted.ListPortForwards("")
	if err != nil || len(statuses) != 2 {
		t.Fatalf("statuses = %+v, error = %v", statuses, err)
	}
	for _, status := range statuses {
		if status.ID == auto.ID && status.Name != "Web app" {
			t.Fatalf("name = %q", status.Name)
		}
		if status.ID == manual.ID && status.Running {
			t.Fatal("a forward without auto start runs")
		}
	}
}

func TestAutoForwardsWaitForLockedKey(t *testing.T) {
	f := startNativeSSHFixture(t, "secret")
	app := newOpenSSHForwardApp(t, f, "")
	echo := startEchoServer(t)
	var forwards []PortForward
	for range 3 {
		forward := saveTestForward(t, app, f.server.Name, echo.Port)
		forward.AutoStart = true
		if _, err := app.SavePortForward(forward); err != nil {
			t.Fatal(err)
		}
		forwards = append(forwards, forward)
	}
	app.startAutoForwards()
	for _, forward := range forwards {
		waitForward(t, app, forward, "waiting", func(s PortForwardStatus) bool { return !s.Running && s.Error != "" })
	}
	app.passphrases.mu.Lock()
	prompts := len(app.passphrases.pending)
	app.passphrases.mu.Unlock()
	if prompts != 0 {
		t.Fatal("an automatic start asked for a passphrase")
	}

	// Stop means that it should not start later either.
	app.StopPortForward(forwards[2].ID)
	// As if the agent had the key now.
	keyPath := filepath.Join(os.Getenv("HOME"), ".ssh", "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-p", "-P", "secret", "-N", "", "-f", keyPath).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v: %s", err, out)
	}
	app.startWaitingForwards()
	for _, forward := range forwards[:2] {
		waitForward(t, app, forward, "connected", func(s PortForwardStatus) bool { return s.Connected && s.Error == "" })
	}
	if app.forwards.status(forwards[2]).Running {
		t.Fatal("a stopped forward started")
	}
}

func TestAutoForwardKeepsTryingUntilServerIsReachable(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	echo := startEchoServer(t)
	forward := saveTestForward(t, app, f.server.Name, echo.Port)
	forward.AutoStart = true
	if _, err := app.SavePortForward(forward); err != nil {
		t.Fatal(err)
	}
	// ssh cannot connect as long as this file is missing.
	online := filepath.Join(t.TempDir(), "online")
	path, _ := exec.LookPath("ssh")
	script, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	gate := fmt.Sprintf("#!/bin/sh\n[ -e %s ] || { echo 'Network is unreachable'; exit 255; }\n", shellQuote(online))
	if err := os.WriteFile(path, []byte(gate+strings.TrimPrefix(string(script), "#!/bin/sh\n")), 0o755); err != nil {
		t.Fatal(err)
	}
	app.startAutoForwards()
	waitForward(t, app, forward, "retrying", func(s PortForwardStatus) bool { return s.Running && s.Error != "" })
	if err := os.WriteFile(online, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitForward(t, app, forward, "connected", func(s PortForwardStatus) bool { return s.Connected })
	echoThrough(t, forward.LocalPort, "hello")
}

func TestPassphrasePromptDoesNotUseUpTimeout(t *testing.T) {
	f := startNativeSSHFixture(t, "secret")
	app := newOpenSSHForwardApp(t, f, "")
	const limit = 2 * time.Second
	app.sshBackend = openSSHTransport{app: app, tunnelTimeout: limit}
	echo := startEchoServer(t)
	saved := saveTestForward(t, app, f.server.Name, echo.Port)
	started := make(chan error, 1)
	go func() { started <- app.StartPortForward(saved.ID) }()
	var id string
	for deadline := time.Now().Add(10 * time.Second); id == "" && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		app.passphrases.mu.Lock()
		for id = range app.passphrases.pending {
		}
		app.passphrases.mu.Unlock()
	}
	time.Sleep(limit + 200*time.Millisecond)
	app.passphrases.resolve(id, "secret")
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	echoThrough(t, saved.LocalPort, "hello")
}

func TestNativeAutoForwardsWaitForLockedKey(t *testing.T) {
	f := startNativeSSHFixture(t, "secret")
	app := newForwardTestApp(t, f)
	app.nativeSSH.prompt = app.unlockSSHKey
	app.nativeSSH.unlocked = app.startWaitingForwards
	echo := startEchoServer(t)
	forward := saveTestForward(t, app, f.server.Name, echo.Port)
	forward.AutoStart = true
	if _, err := app.SavePortForward(forward); err != nil {
		t.Fatal(err)
	}
	app.startAutoForwards()
	waitForward(t, app, forward, "waiting", func(s PortForwardStatus) bool { return !s.Running && s.Error != "" })

	// Any other use of the key unlocks it.
	ran := make(chan error, 1)
	go func() {
		_, err := app.nativeSSH.run(t.Context(), f.server, "test-command", true)
		ran <- err
	}()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		app.passphrases.mu.Lock()
		var id string
		for id = range app.passphrases.pending {
		}
		app.passphrases.mu.Unlock()
		if id != "" {
			app.SubmitPassphrase(id, "secret", false)
			break
		}
	}
	if err := <-ran; err != nil {
		t.Fatal(err)
	}
	waitForward(t, app, forward, "connected", func(s PortForwardStatus) bool { return s.Connected && s.Error == "" })
	echoThrough(t, forward.LocalPort, "hello")
}

func TestStopWhileConnectingWaitsForSSH(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	saved := saveTestForward(t, app, f.server.Name, 1)
	path, _ := exec.LookPath("ssh")
	pidFile := filepath.Join(t.TempDir(), "pid")
	// It ignores SIGTERM, like a program that is slow to end.
	script := "#!/bin/sh\n[ \"$1\" = -G ] && exit 0\ntrap '' TERM HUP\necho $$ > " + shellQuote(pidFile) + "\nwhile :; do sleep 0.1; done\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	started := make(chan error, 1)
	go func() { started <- app.StartPortForward(saved.ID) }()
	var pid int
	for deadline := time.Now().Add(10 * time.Second); pid == 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		data, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
	}
	if pid == 0 {
		t.Fatal("ssh did not start")
	}
	app.StopPortForward(saved.ID)
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatal("ssh still runs after stop")
	}
	if err := <-started; err != nil {
		t.Fatal(err)
	}
}

// A key can be unlocked while the login that needs it is under way.
func TestUnlockDuringAutomaticStartIsNotLost(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	echo := startEchoServer(t)
	forward := saveTestForward(t, app, f.server.Name, echo.Port)
	forward.AutoStart = true
	if _, err := app.SavePortForward(forward); err != nil {
		t.Fatal(err)
	}
	path, _ := exec.LookPath("ssh")
	script, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	begun, unlocked := filepath.Join(dir, "begun"), filepath.Join(dir, "unlocked")
	// The first login fails, but only after the key was unlocked.
	gate := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = -N ] && [ ! -e %[1]s ]; then\n: > %[1]s\nwhile [ ! -e %[2]s ]; do sleep 0.05; done\necho 'Permission denied (publickey).'\nexit 255\nfi\n", shellQuote(begun), shellQuote(unlocked))
	if err := os.WriteFile(path, []byte(gate+strings.TrimPrefix(string(script), "#!/bin/sh\n")), 0o755); err != nil {
		t.Fatal(err)
	}
	app.startAutoForwards()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(begun); err == nil {
			break
		}
	}
	app.startWaitingForwards()
	if err := os.WriteFile(unlocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitForward(t, app, forward, "connected", func(s PortForwardStatus) bool { return s.Connected })
}

func TestOpenSSHForwardWithLongTempDir(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	long := filepath.Join(t.TempDir(), strings.Repeat("x", 100))
	if err := os.Mkdir(long, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", long)
	echo := startEchoServer(t)
	saved := saveTestForward(t, app, f.server.Name, echo.Port)
	if err := app.StartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	echoThrough(t, saved.LocalPort, "hello")
}

// offline makes the ssh wrapper fail to connect until the returned file exists.
func offline(t *testing.T, before string) string {
	t.Helper()
	online := filepath.Join(t.TempDir(), "online")
	path, _ := exec.LookPath("ssh")
	script, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	gate := fmt.Sprintf("#!/bin/sh\n[ -e %s ] || [ \"$1\" != -N ] || { %s echo 'Network is unreachable'; exit 255; }\n", shellQuote(online), before)
	if err := os.WriteFile(path, []byte(gate+strings.TrimPrefix(string(script), "#!/bin/sh\n")), 0o755); err != nil {
		t.Fatal(err)
	}
	return online
}

func saveAutoForward(t *testing.T, app *App, server string, remotePort int) PortForward {
	t.Helper()
	forward := saveTestForward(t, app, server, remotePort)
	forward.AutoStart = true
	forward, err := app.SavePortForward(forward)
	if err != nil {
		t.Fatal(err)
	}
	return forward
}

func TestRestartKeepsTrying(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	online := offline(t, "")
	echo := startEchoServer(t)
	forward := saveAutoForward(t, app, f.server.Name, echo.Port)
	app.startAutoForwards()
	waitForward(t, app, forward, "retrying", func(s PortForwardStatus) bool { return s.Retrying && s.Error != "" })

	forward.LocalPort = freeLocalPort(t)
	if _, err := app.SavePortForward(forward); err != nil {
		t.Fatal(err)
	}
	if err := app.RestartPortForward(forward.ID); err != nil {
		t.Fatal(err)
	}
	if status := app.forwards.status(forward); !status.Running || status.LocalPort != forward.LocalPort {
		t.Fatalf("status after restart = %+v", status)
	}
	if err := os.WriteFile(online, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitForward(t, app, forward, "connected", func(s PortForwardStatus) bool { return s.Connected })
	echoThrough(t, forward.LocalPort, "hello")
}

func TestStopAllEndsAutomaticStarts(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	offline(t, "sleep 30;")
	first := saveAutoForward(t, app, f.server.Name, 1)
	second := saveAutoForward(t, app, f.server.Name, 1)
	app.forwards.mu.Lock()
	app.failForward("waiting", errTunnelRejected, &loginState{})
	app.forwards.mu.Unlock()
	app.startAutoForwards()
	waitForward(t, app, first, "connecting", func(s PortForwardStatus) bool { return s.Connecting })
	app.stopAllForwards()
	app.startWaitingForwards()
	time.Sleep(300 * time.Millisecond)
	for _, forward := range []PortForward{first, second} {
		if status := app.forwards.status(forward); status.Running {
			t.Fatalf("runs after all were stopped: %+v", status)
		}
	}
	if len(app.forwards.waiting) != 0 {
		t.Fatal("a forward still waits")
	}
}

func TestAutoStartTurnedOffWhileItWaitsItsTurn(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	offline(t, "sleep 1;")
	first := saveAutoForward(t, app, f.server.Name, 1)
	second := saveAutoForward(t, app, f.server.Name, 1)
	app.startAutoForwards()
	waitForward(t, app, first, "connecting", func(s PortForwardStatus) bool { return s.Connecting })
	second.AutoStart = false
	if _, err := app.SavePortForward(second); err != nil {
		t.Fatal(err)
	}
	waitForward(t, app, first, "retrying", func(s PortForwardStatus) bool { return s.Error != "" })
	time.Sleep(300 * time.Millisecond)
	if app.forwards.status(second).Running {
		t.Fatal("started although auto start was turned off")
	}
}

func TestStartRightAfterStopWaitsForPort(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	echo := startEchoServer(t)
	saved := saveTestForward(t, app, f.server.Name, echo.Port)
	for range 5 {
		if err := app.StartPortForward(saved.ID); err != nil {
			t.Fatal(err)
		}
		// The server handles a connection only once there is room for it here.
		<-f.connections
		go app.StopPortForward(saved.ID)
		waitForward(t, app, saved, "off", func(s PortForwardStatus) bool { return !s.Running })
	}
	if err := app.StartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	echoThrough(t, saved.LocalPort, "hello")
}

func TestTunnelPassphrasePromptPaths(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	key := filepath.Join(dir, "password_key")
	if err := os.WriteFile(key, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]error{
		key:            errPassphraseCancelled,
		"password_key": errPassphraseCancelled,
		"missing":      errTunnelRejected,
	} {
		passphrases := newPassphraseRegistry()
		output := "Enter passphrase for key '" + path + "': "
		tunnel := &openSSHTunnel{output: []byte(output), done: make(chan struct{}), answered: make(chan struct{}, 1)}
		result := make(chan error, 1)
		go func() { result <- tunnel.handlePrompt(t.Context(), passphrases, PortForward{}, output, true) }()
		var err error
		for done := false; !done; {
			select {
			case err = <-result:
				done = true
			case <-time.After(5 * time.Millisecond):
				passphrases.mu.Lock()
				for _, req := range passphrases.pending {
					if got := parsePassphraseKeyPath(req.prompt); got != key {
						t.Errorf("%s: the dialog names %s", path, got)
					}
				}
				passphrases.mu.Unlock()
				passphrases.cancelAll()
			}
		}
		if !errors.Is(err, want) {
			t.Errorf("%s: error = %v, want %v", path, err, want)
		}
	}
}

func TestKeyReturnsToAgentAfterAgentLostIt(t *testing.T) {
	for _, tool := range []string{"ssh-agent", "ssh-add"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	startNativeSSHFixture(t, "secret")
	out, err := exec.Command("ssh-agent", "-s").Output()
	if err != nil {
		t.Skip(err)
	}
	sock, pid := parseAgentOutput(string(out))
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGTERM) })
	t.Setenv("SSH_AUTH_SOCK", sock)
	app := NewApp()
	key := filepath.Join(os.Getenv("HOME"), ".ssh", "id_ed25519")
	for range 2 {
		app.addKeyToAgent(key, "secret")
		if err := exec.Command("ssh-add", "-l").Run(); err != nil {
			t.Fatalf("the agent does not have the key: %v", err)
		}
		if err := exec.Command("ssh-add", "-D").Run(); err != nil {
			t.Fatal(err)
		}
	}
}

func waitingCount(app *App) int {
	app.forwards.mu.Lock()
	defer app.forwards.mu.Unlock()
	return len(app.forwards.waiting)
}

// A forward that was started by hand also returns when its key is unlocked.
func TestManualForwardWaitsForKeyAfterDisconnect(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	online := offline(t, "echo 'me@host: Permission denied (publickey).'; exit 255;")
	if err := os.WriteFile(online, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	echo := startEchoServer(t)
	saved := saveTestForward(t, app, f.server.Name, echo.Port)
	if err := app.StartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	connection := <-f.connections
	if err := os.Remove(online); err != nil {
		t.Fatal(err)
	}
	_ = connection.Close()
	waitForward(t, app, saved, "waiting", func(s PortForwardStatus) bool { return !s.Running && s.Error != "" })
	if err := os.WriteFile(online, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	app.startWaitingForwards()
	waitForward(t, app, saved, "connected", func(s PortForwardStatus) bool { return s.Connected })
	echoThrough(t, saved.LocalPort, "hello")
}

func TestTurningAutoStartOffEndsWait(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	offline(t, "echo 'me@host: Permission denied (publickey).'; exit 255;")
	first := saveAutoForward(t, app, f.server.Name, 1)
	second := saveAutoForward(t, app, f.server.Name, 1)
	app.startAutoForwards()
	for deadline := time.Now().Add(10 * time.Second); waitingCount(app) != 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d forwards wait, want 2", waitingCount(app))
		}
	}
	first.AutoStart = false
	if _, err := app.SavePortForward(first); err != nil {
		t.Fatal(err)
	}
	if err := app.RemovePortForward(second.ID); err != nil {
		t.Fatal(err)
	}
	if n := waitingCount(app); n != 0 {
		t.Fatalf("%d forwards still wait", n)
	}
}

func TestStartThatWaitsForStopUsesCurrentSettings(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	echo := startEchoServer(t)
	saved := saveTestForward(t, app, f.server.Name, echo.Port)
	// As if the previous ssh took its time to end.
	hold := func() func() {
		stopped := make(chan struct{})
		app.forwards.mu.Lock()
		app.forwards.stopping = map[string]chan struct{}{saved.ID: stopped}
		app.forwards.mu.Unlock()
		return func() {
			app.forwards.mu.Lock()
			delete(app.forwards.stopping, saved.ID)
			app.forwards.mu.Unlock()
			close(stopped)
		}
	}
	started := make(chan error, 1)

	release := hold()
	go func() { started <- app.StartPortForward(saved.ID) }()
	time.Sleep(100 * time.Millisecond)
	saved.LocalPort = freeLocalPort(t)
	if _, err := app.SavePortForward(saved); err != nil {
		t.Fatal(err)
	}
	release()
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	echoThrough(t, saved.LocalPort, "new port")
	app.StopPortForward(saved.ID)

	release = hold()
	go func() { started <- app.StartPortForward(saved.ID) }()
	time.Sleep(100 * time.Millisecond)
	if err := app.RemovePortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	release()
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if running := app.forwards.running(); len(running) != 0 {
		t.Fatalf("a removed forward runs: %+v", running)
	}
}

// Once it has logged in, a native forward stays on when a lock forgets its key:
// the app connects it again when it comes to the front.
func TestRestartedNativeForwardSurvivesLock(t *testing.T) {
	f := startNativeSSHFixture(t, "secret")
	app := newForwardTestApp(t, f)
	app.nativeSSH.prompt = func(_ context.Context, _, _ string, open func(string) error) error { return open("secret") }
	echo := startEchoServer(t)
	saved := saveTestForward(t, app, f.server.Name, echo.Port)
	if err := app.StartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	<-f.connections
	if err := app.RestartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	connection := <-f.connections
	echoThrough(t, saved.LocalPort, "hello")
	app.autoLock.mu.Lock()
	app.lock()
	app.autoLock.mu.Unlock()
	_ = connection.Close()
	waitForward(t, app, saved, "disconnected", func(s PortForwardStatus) bool { return !s.Connected })
	if conn, err := net.Dial("tcp", saved.localAddress()); err == nil {
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		_, _ = conn.Read(make([]byte, 1))
		_ = conn.Close()
	}
	if status := app.forwards.status(saved); !status.Running || status.Error == "" {
		t.Fatalf("status after a client while locked = %+v", status)
	}
	app.reconnectForwards(time.Second)
	waitForward(t, app, saved, "connected", func(s PortForwardStatus) bool { return s.Connected })
}

func TestStopDuringRestartIsNotLost(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	// This ssh is connected but takes until SIGKILL to end.
	path, _ := exec.LookPath("ssh")
	script := "#!/bin/sh\ncase \" $* \" in *' -N '*) ;; *) exit 0;; esac\ntrap '' TERM HUP\necho " + tunnelReadyMarker + "\nwhile :; do sleep 0.1; done\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	saved := saveTestForward(t, app, f.server.Name, 1)
	if err := app.StartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	restarted := make(chan error, 1)
	go func() { restarted <- app.RestartPortForward(saved.ID) }()
	waitForward(t, app, saved, "ending", func(s PortForwardStatus) bool { return !s.Running })
	app.StopPortForward(saved.ID)
	if err := <-restarted; err != nil {
		t.Fatal(err)
	}
	if app.forwards.status(saved).Running {
		t.Fatal("the restart ignored the stop")
	}
}

// The user may unlock the key outside the app.
func TestWaitingForwardStartsWhenAgentGetsKey(t *testing.T) {
	for _, tool := range []string{"ssh-agent", "ssh-add"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	f := startNativeSSHFixture(t, "secret")
	app := newOpenSSHForwardApp(t, f, "")
	app.forwards.agentPoll = 20 * time.Millisecond
	out, err := exec.Command("ssh-agent", "-s").Output()
	if err != nil {
		t.Skip(err)
	}
	sock, pid := parseAgentOutput(string(out))
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGTERM) })
	t.Setenv("SSH_AUTH_SOCK", sock)
	echo := startEchoServer(t)
	forward := saveAutoForward(t, app, f.server.Name, echo.Port)
	app.startAutoForwards()
	waitForward(t, app, forward, "waiting", func(s PortForwardStatus) bool { return !s.Running && s.Error != "" })

	// Another app adds it, so nothing here calls startWaitingForwards.
	NewApp().addKeyToAgent(filepath.Join(os.Getenv("HOME"), ".ssh", "id_ed25519"), "secret")
	waitForward(t, app, forward, "connected", func(s PortForwardStatus) bool { return s.Connected })
	echoThrough(t, forward.LocalPort, "hello")
}

func TestNewAddressClearsOldError(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	busy := startEchoServer(t)
	saved, err := app.SavePortForward(PortForward{Server: f.server.Name, LocalPort: busy.Port, RemotePort: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.StartPortForward(saved.ID); err == nil {
		t.Fatal("started on a port in use")
	}
	saved.Name = "name"
	if _, err := app.SavePortForward(saved); err != nil {
		t.Fatal(err)
	}
	if app.forwards.status(saved).Error == "" {
		t.Fatal("a new name cleared the error")
	}
	saved.LocalPort = freeLocalPort(t)
	if _, err := app.SavePortForward(saved); err != nil {
		t.Fatal(err)
	}
	if status := app.forwards.status(saved); status.Error != "" {
		t.Fatalf("old error remains: %s", status.Error)
	}
}

func TestNativeForwardDoesNotAskAgentForEachClient(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newForwardTestApp(t, f)
	echo := startEchoServer(t)
	saved := saveTestForward(t, app, f.server.Name, echo.Port)
	if err := app.StartPortForward(saved.ID); err != nil {
		t.Fatal(err)
	}
	// An agent that accepts connections but never answers.
	dir, err := os.MkdirTemp("", "tmiix-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	listener, err := net.Listen("unix", filepath.Join(dir, "a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(dir, "a"))
	asked := make(chan struct{}, 1)
	go func() {
		if conn, err := listener.Accept(); err == nil {
			asked <- struct{}{}
			defer conn.Close()
			<-t.Context().Done()
		}
	}()
	echoThrough(t, saved.LocalPort, "hello")
	select {
	case <-asked:
		t.Fatal("a client of a connected forward made it ask the agent")
	default:
	}
}

func TestFailedManualStartKeepsWaiting(t *testing.T) {
	f := startNativeSSHFixture(t, "secret")
	app := newOpenSSHForwardApp(t, f, "")
	forward := saveAutoForward(t, app, f.server.Name, 1)
	app.startAutoForwards()
	waitForward(t, app, forward, "waiting", func(s PortForwardStatus) bool { return !s.Running && s.Error != "" })
	for _, stop := range []bool{false, true} {
		started := make(chan error, 1)
		go func() { started <- app.StartPortForward(forward.ID) }()
		var id string
		for deadline := time.Now().Add(10 * time.Second); id == "" && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			app.passphrases.mu.Lock()
			for id = range app.passphrases.pending {
			}
			app.passphrases.mu.Unlock()
		}
		want := 1
		if stop {
			app.StopPortForward(forward.ID)
			want = 0
		} else {
			app.CancelPassphrase(id)
		}
		<-started
		if n := waitingCount(app); n != want {
			t.Fatalf("stop = %t: %d forwards wait, want %d", stop, n, want)
		}
	}
}

func TestOpenPromptDoesNotBlockOtherForwards(t *testing.T) {
	f := startNativeSSHFixture(t, "secret")
	app := newOpenSSHForwardApp(t, f, "")
	echo := startEchoServer(t)
	first := saveTestForward(t, app, f.server.Name, echo.Port)
	second := saveTestForward(t, app, f.server.Name, echo.Port)
	done := make(chan error, 2)
	for _, forward := range []PortForward{first, second} {
		go func() { done <- app.StartPortForward(forward.ID) }()
	}
	pending := func() []string {
		app.passphrases.mu.Lock()
		defer app.passphrases.mu.Unlock()
		return slices.Collect(maps.Keys(app.passphrases.pending))
	}
	for deadline := time.Now().Add(10 * time.Second); len(pending()) != 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the second forward waits for the prompt of the first")
		}
	}
	for _, id := range pending() {
		app.passphrases.resolve(id, "secret")
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestAgentSocketFollowsConfig(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	t.Setenv("SSH_AUTH_SOCK", "/default")
	t.Setenv("MY_AGENT", "/mine")
	// ssh does not take the home directory from $HOME.
	account, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	home := account.HomeDir
	for config, want := range map[string]string{
		"":                              "/default",
		"IdentityAgent none":            "",
		"IdentityAgent SSH_AUTH_SOCK":   "/default",
		"IdentityAgent $MY_AGENT":       "/mine",
		"IdentityAgent ~/agent.sock":    home + "/agent.sock",
		"IdentityAgent \"%d/a b.sock\"": home + "/a b.sock",
	} {
		t.Run(config, func(t *testing.T) {
			app := newOpenSSHForwardApp(t, f, config)
			if got := (openSSHTransport{app: app}).agentSocket(f.server); got != want {
				t.Errorf("socket = %q, want %q", got, want)
			}
		})
	}
}
