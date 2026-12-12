package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestDefaultIdentityAndLoginErrors(t *testing.T) {
	const passphrase = "secret"
	other, _, err := createSSHKey("")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		setup func(dir string, server *SSHServer) error
		typed string
		want  string // empty for success
	}{
		{"only key with any name", func(dir string, _ *SSHServer) error {
			return os.Rename(filepath.Join(dir, "id_ed25519"), filepath.Join(dir, "phone"))
		}, passphrase, ""},
		{"only key besides a broken file", func(dir string, _ *SSHServer) error {
			if err := os.WriteFile(filepath.Join(dir, "id_rsa"), nil, 0o600); err != nil {
				return err
			}
			return os.Rename(filepath.Join(dir, "id_ed25519"), filepath.Join(dir, "phone"))
		}, passphrase, ""},
		{"rejected key besides a broken file", func(dir string, _ *SSHServer) error {
			if err := os.WriteFile(filepath.Join(dir, "id_rsa"), nil, 0o600); err != nil {
				return err
			}
			return errors.Join(os.Remove(filepath.Join(dir, "id_ed25519")), os.WriteFile(filepath.Join(dir, "phone"), other, 0o600))
		}, passphrase, `alias did not accept SSH key "phone"`},
		{"only a broken file", func(dir string, _ *SSHServer) error {
			return errors.Join(os.Remove(filepath.Join(dir, "id_ed25519")), os.WriteFile(filepath.Join(dir, "id_rsa"), nil, 0o600))
		}, passphrase, "load SSH identity"},
		{"several keys, none selected", func(dir string, _ *SSHServer) error {
			if err := os.WriteFile(filepath.Join(dir, "other"), other, 0o600); err != nil {
				return err
			}
			return os.Rename(filepath.Join(dir, "id_ed25519"), filepath.Join(dir, "phone"))
		}, passphrase, "No SSH key selected for alias"},
		{"no keys", func(dir string, _ *SSHServer) error {
			return os.Remove(filepath.Join(dir, "id_ed25519"))
		}, passphrase, "alias needs an SSH key"},
		{"rejected key", func(dir string, _ *SSHServer) error {
			return os.WriteFile(filepath.Join(dir, "id_ed25519"), other, 0o600)
		}, passphrase, `alias did not accept SSH key "id_ed25519" for user test-user`},
		{"wrong passphrase", func(string, *SSHServer) error { return nil }, "nope", `Wrong passphrase for SSH key "id_ed25519"`},
		{"selected key is gone", func(dir string, server *SSHServer) error {
			server.IdentityFile = filepath.Join(dir, "gone")
			return os.Remove(filepath.Join(dir, "id_ed25519"))
		}, passphrase, `SSH key "gone" no longer exists`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := startNativeSSHFixture(t, passphrase)
			if err := test.setup(expandHome("~/.ssh"), &f.server); err != nil {
				t.Fatal(err)
			}
			transport := &nativeTransport{prompt: func(_ context.Context, _, _ string, open func(string) error) error {
				_ = open(test.typed)
				return nil
			}}
			defer transport.close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, err := transport.run(ctx, f.server, "test-command", true)
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.HasPrefix(err.Error(), test.want)) {
				t.Fatalf("err = %v, want %q", err, test.want)
			}
		})
	}
}

func TestOnlyDefaultSSHKey(t *testing.T) {
	dir := t.TempDir()
	data, _, err := createSSHKey("")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ add, want string }{
		{"", ""}, {"phone", "phone"}, {"tablet", ""}, {"id_rsa", "id_rsa"}, {"id_ed25519", ""},
	} {
		if step.add != "" {
			if err := os.WriteFile(filepath.Join(dir, step.add), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		want := step.want
		if want != "" {
			want = filepath.Join(dir, want)
		}
		if got := onlyDefaultSSHKey(dir); got != want {
			t.Errorf("after adding %q: got %q, want %q", step.add, got, want)
		}
	}
}

func TestDefaultKeyListsItsServers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	data, key, err := createSSHKey("")
	if err != nil {
		t.Fatal(err)
	}
	if err := storeSSHKey(expandHome("~/.ssh"), "phone", data, key, "", false); err != nil {
		t.Fatal(err)
	}
	if err := saveServers([]SSHServer{{Name: "a", Host: "a"}, {Name: "b", Host: "b", IdentityFile: "none"}}); err != nil {
		t.Fatal(err)
	}
	app := NewApp()
	app.sshBackendOnce.Do(func() { app.sshBackend = &app.nativeSSH })
	keys, err := app.ListSSHKeys()
	if err != nil || len(keys) != 1 || len(keys[0].ReferencedBy) != 1 || keys[0].ReferencedBy[0] != "a" {
		t.Fatalf("keys = %+v, err = %v", keys, err)
	}
}

// A connection that breaks during login must not be reported as a refused key.
func TestBrokenLoginIsNotReportedAsRefusal(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	transport := &nativeTransport{}
	defer transport.close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f.server.User = "drop"
	_, err := transport.run(ctx, f.server, "test-command", true)
	if err == nil || strings.Contains(err.Error(), "did not accept") {
		t.Fatalf("err = %v", err)
	}
}

func TestSSHPartialAuthError(t *testing.T) {
	auth := &ssh.ClientAuthContext{AllowedMethods: []string{"keyboard-interactive"}, PartialSuccessMethods: []string{"publickey"}}
	got := sshAuthError("box", "me", t.TempDir(), auth, []sshOfferedKey{{name: "key"}}).Error()
	if !strings.HasPrefix(got, "box accepted your SSH key but also requires") || !strings.Contains(got, "keyboard-interactive") {
		t.Errorf("partial success: %s", got)
	}
}

func TestSSHDialError(t *testing.T) {
	notFound := &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "box", IsNotFound: true}}
	if got := sshDialError("box:22", notFound).Error(); !strings.HasPrefix(got, "Can't find box.") {
		t.Errorf("not found: %s", got)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	_, err = net.Dial("tcp", address)
	if got := sshDialError(address, err).Error(); !strings.Contains(got, "refused the connection on port") {
		t.Errorf("refused: %s", got)
	}
}
