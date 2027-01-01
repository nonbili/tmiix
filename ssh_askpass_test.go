//go:build !android && !ios

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ssh starts the test binary as its askpass program.
func TestMain(m *testing.M) {
	if runAskpass() {
		return
	}
	os.Exit(m.Run())
}

// pendingRequest waits for a dialog and returns its request.
func pendingRequest(t *testing.T, app *App) *passphraseRequest {
	t.Helper()
	var found *passphraseRequest
	eventually(t, "no dialog", func() bool {
		app.passphrases.mu.Lock()
		defer app.passphrases.mu.Unlock()
		for _, req := range app.passphrases.pending {
			found = req
		}
		return found != nil
	})
	return found
}

type sshResult struct {
	out string
	err error
}

func runInBackground(app *App, server SSHServer, prompt bool) <-chan sshResult {
	result := make(chan sshResult, 1)
	server.FromConfig = false // ~/.ssh/config does not have the alias
	go func() {
		out, err := app.sshBackend.run(context.Background(), server, "test-command", prompt)
		result <- sshResult{string(out), err}
	}()
	return result
}

func TestOpenSSHAsksForPassphrase(t *testing.T) {
	f := startNativeSSHFixture(t, "secret")
	app := newOpenSSHForwardApp(t, f, "")
	t.Cleanup(app.askpass.close)
	if !app.usesAskpass() {
		t.Skip("ssh is too old")
	}

	result := runInBackground(app, f.server, true)
	req := pendingRequest(t, app)
	if path := parsePassphraseKeyPath(req.prompt); filepath.Base(path) != "id_ed25519" {
		t.Errorf("prompt = %q", req.prompt)
	}
	app.passphrases.resolve(req.id, "secret")
	if got := <-result; got.err != nil || got.out != "command output\n" {
		t.Fatalf("after the passphrase: %+v", got)
	}

	result = runInBackground(app, f.server, true)
	app.CancelPassphrase(pendingRequest(t, app).id)
	if got := <-result; !errors.Is(got.err, errAskpassCancelled) {
		t.Fatalf("after cancelling: %+v", got)
	}

	if got := <-runInBackground(app, f.server, false); got.err == nil {
		t.Fatal("a quiet command logged in with a locked key")
	}
}

func TestServerCannotOpenPassphraseDialog(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	t.Cleanup(app.askpass.close)
	if !app.usesAskpass() {
		t.Skip("ssh is too old")
	}
	key := filepath.Join(os.Getenv("HOME"), ".ssh", "id_ed25519")
	f.banner.Store("Enter passphrase for key '" + key + "': \n")
	failOnPassphraseRequest(t, app)
	for _, prompt := range []bool{true, false} {
		got := <-runInBackground(app, f.server, prompt)
		if got.err != nil || !strings.Contains(got.out, "Enter passphrase") || !strings.Contains(got.out, "command output") {
			t.Errorf("prompt %t: %+v", prompt, got)
		}
	}
}

func TestOpenSSHAsksToTrustNewHost(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	app := newOpenSSHForwardApp(t, f, "")
	t.Cleanup(app.askpass.close)
	if !app.usesAskpass() {
		t.Skip("ssh is too old")
	}
	f.writeKnownHosts(t, nil)

	result := runInBackground(app, f.server, true)
	app.ResolveSSHHostTrust(pendingRequest(t, app).id, false)
	if got := <-result; got.err == nil || !strings.Contains(got.err.Error(), "trust cancelled") {
		t.Fatalf("after refusing: %+v", got)
	}

	// Commands that connect together ask once.
	first, second := runInBackground(app, f.server, true), runInBackground(app, f.server, true)
	req := pendingRequest(t, app)
	time.Sleep(500 * time.Millisecond)
	app.passphrases.mu.Lock()
	pending := len(app.passphrases.pending)
	app.passphrases.mu.Unlock()
	if pending != 1 {
		t.Errorf("%d dialogs", pending)
	}
	app.ResolveSSHHostTrust(req.id, true)
	for _, result := range []<-chan sshResult{first, second} {
		if got := <-result; got.err != nil || !strings.HasSuffix(got.out, "command output\n") {
			t.Errorf("after trusting: %+v", got)
		}
	}
	if got := <-runInBackground(app, f.server, false); got.err != nil {
		t.Errorf("the host key was not saved: %v", got.err)
	}
}

func TestParseHostTrustQuestion(t *testing.T) {
	want := sshHostTrust{Address: "[host]:2222", KeyType: "ED25519", Fingerprint: "SHA256:abc+/1"}
	for _, prompt := range []string{
		"The authenticity of host '[host]:2222 ([10.0.0.1]:2222)' can't be established.\nED25519 key fingerprint is SHA256:abc+/1.\nAre you sure you want to continue connecting (yes/no/[fingerprint])? ",
		"The authenticity of host '[host]:2222 (<no hostip for proxy command>)' can't be established.\nED25519 key fingerprint is: SHA256:abc+/1\nThis key is not known by any other names.\nAre you sure you want to continue connecting (yes/no/[fingerprint])? ",
	} {
		if got, ok := parseHostTrustQuestion(prompt); !ok || got != want {
			t.Errorf("got %+v, %t", got, ok)
		}
	}
	if _, ok := parseHostTrustQuestion("(me@host) The authenticity of host 'x' can't be established.\nED25519 key fingerprint is SHA256:abc.\n"); ok {
		t.Error("accepted a question of the server")
	}
}

// fakeSSH puts a script on PATH that passes for a current OpenSSH.
func fakeSSH(t *testing.T, script string) *App { return fakeSSHVersion(t, "9.9p1", script) }

func fakeSSHVersion(t *testing.T, version, script string) *App {
	t.Helper()
	dir := t.TempDir()
	script = "#!/bin/sh\n[ \"$1\" = -V ] && { echo OpenSSH_" + version + "; exit; }\n" + script + "\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	app := NewApp()
	app.ctx = context.Background()
	t.Cleanup(app.askpass.close)
	return app
}

func TestPasswordIsAskedInTheTab(t *testing.T) {
	app := fakeSSH(t, `p=$("$SSH_ASKPASS" "me@host's password: ") || exit 1; echo "got <$p>"`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream, err := openSSHTransport{app: app}.open(ctx, SSHServer{Host: "host"}, "true", "tab", terminalSize{})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	var out []byte
	buf := make([]byte, 1024)
	for answered := false; !bytes.Contains(out, []byte("got <")); {
		n, err := stream.Read(buf)
		if err != nil {
			t.Fatalf("%v after %q", err, out)
		}
		out = append(out, buf[:n]...)
		if !answered && bytes.Contains(out, []byte("password: ")) {
			answered = true
			time.Sleep(100 * time.Millisecond)
			_, _ = stream.Write([]byte("hunter2\n"))
		}
	}
	if !bytes.Contains(out, []byte("got <hunter2>")) || bytes.Count(out, []byte("hunter2")) != 1 {
		t.Fatalf("output = %q", out)
	}

	// Without a terminal to answer in, the command ends with a reason.
	if _, err := (openSSHTransport{app: app}).run(ctx, SSHServer{Host: "host"}, "true", true); !errors.Is(err, errAskpassQuestion) {
		t.Fatalf("err = %v", err)
	}
}

func TestSilentSSHIsEnded(t *testing.T) {
	old := sshIdleTimeout
	sshIdleTimeout = 300 * time.Millisecond
	t.Cleanup(func() { sshIdleTimeout = old })
	app := fakeSSH(t, "sleep 30")
	start := time.Now()
	_, err := openSSHTransport{app: app}.run(context.Background(), SSHServer{Host: "host"}, "true", true)
	if err == nil || !strings.Contains(err.Error(), "in time") || time.Since(start) > 10*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(start))
	}
}

func TestOldSSHAsksInItsOutput(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	app := fakeSSHVersion(t, "8.2p1", "printf %s "+shellQuote("before Enter passphrase for key '"+key+"': ")+"; read p; echo \"got $p\"")
	result := make(chan sshResult, 1)
	go func() {
		out, err := openSSHTransport{app: app}.run(context.Background(), SSHServer{Host: "host"}, "true", true)
		result <- sshResult{string(out), err}
	}()
	app.passphrases.resolve(pendingRequest(t, app).id, "secret")
	if got := <-result; got.err != nil || got.out != "before got secret\n" {
		t.Fatalf("%+v", got)
	}

	app = fakeSSHVersion(t, "8.2p1", "printf 'Are you sure you want to continue connecting (yes/no)? '; read p")
	if _, err := (openSSHTransport{app: app}).run(context.Background(), SSHServer{Host: "host"}, "true", true); !errors.Is(err, errAskpassQuestion) {
		t.Fatalf("err = %v", err)
	}
}

func TestAsksInOutputWithoutAskpassSocket(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	app := fakeSSH(t, "printf %s "+shellQuote("Enter passphrase for key '"+key+"': ")+"; read p; echo \"got $p\"")
	s := &askpassSession{app: app, ctx: context.Background(), cancel: func() {}, prompt: true}
	result := make(chan sshResult, 1)
	go func() {
		out, err := app.runSSHPty(context.Background(), shellWrappedSSHWith("stty -echo; ", nil), s)
		result <- sshResult{string(out), err}
	}()
	app.passphrases.resolve(pendingRequest(t, app).id, "secret")
	if got := <-result; got.err != nil || got.out != "got secret\n" {
		t.Fatalf("%+v", got)
	}
}
