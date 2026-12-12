package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type fakeVault struct {
	saved    map[string]string
	loadErr  error
	storeErr error
	onLoad   func()
	loads    int
}

func (v *fakeVault) available() bool      { return true }
func (v *fakeVault) has(path string) bool { _, ok := v.saved[path]; return ok }
func (v *fakeVault) remove(path string)   { delete(v.saved, path) }
func (v *fakeVault) store(_ context.Context, path, passphrase string) error {
	if v.storeErr == nil {
		v.saved[path] = passphrase
	}
	return v.storeErr
}
func (v *fakeVault) load(_ context.Context, path string) (string, error) {
	v.loads++
	if v.onLoad != nil {
		v.onLoad()
	}
	return v.saved[path], v.loadErr
}

func TestKeyPassphrase(t *testing.T) {
	const right = "correct horse"
	data, _, err := createSSHKey(right)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	managed, nested := expandHome("~/.ssh/key"), expandHome("~/.ssh/work/key")
	if err := os.MkdirAll(filepath.Dir(nested), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{managed, nested} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name      string
		path      string // the managed key if empty
		saved     string
		loadErr   error
		storeErr  error
		typed     string // empty if no typed prompt is expected
		remember  bool
		want      string
		wantErr   error
		wantSaved string
	}{
		{name: "saved", saved: right, want: right, wantSaved: right},
		{name: "dismissed scan does not ask again", saved: right, loadErr: errVaultCancelled, wantErr: errPassphraseCancelled, wantSaved: right},
		{name: "use passphrase keeps the saved one", saved: right, loadErr: errVaultFailed, typed: right, want: right, wantSaved: right},
		{name: "new fingerprint enrolled", saved: right, loadErr: errVaultInvalidated, typed: right, want: right},
		{name: "saved for a replaced key", saved: "old", typed: right, remember: true, want: right, wantSaved: right},
		{name: "typed only", typed: right, want: right},
		{name: "typed and remembered", typed: right, remember: true, want: right, wantSaved: right},
		{name: "not saved for a key that is not in SSH keys", path: nested, typed: right, remember: true, want: right},
		{name: "wrong passphrase is not saved", typed: "wrong", remember: true, want: "wrong"},
		{name: "declined saving still connects", typed: right, remember: true, storeErr: errVaultCancelled, want: right},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := test.path
			if path == "" {
				path = managed
			}
			app := NewApp()
			vault := &fakeVault{saved: map[string]string{}, loadErr: test.loadErr, storeErr: test.storeErr}
			if test.saved != "" {
				vault.saved[path] = test.saved
			}
			app.vault = vault
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if test.typed != "" {
				go func() {
					for ctx.Err() == nil {
						app.passphrases.mu.Lock()
						id := ""
						for id = range app.passphrases.pending {
						}
						app.passphrases.mu.Unlock()
						if id != "" {
							app.SubmitPassphrase(id, test.typed, test.remember)
							return
						}
						time.Sleep(time.Millisecond)
					}
				}()
			}
			got := ""
			err := app.unlockSSHKey(ctx, "tab", path, func(passphrase string) error {
				got = passphrase
				_, err := ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
				return err
			})
			if got != test.want || !errors.Is(err, test.wantErr) {
				t.Errorf("got %q, error %v; want %q, error %v", got, err, test.want, test.wantErr)
			}
			if vault.saved[path] != test.wantSaved {
				t.Errorf("saved = %q, want %q", vault.saved[path], test.wantSaved)
			}
		})
	}
}

func TestLockDuringBiometricPromptCancels(t *testing.T) {
	app := NewApp()
	vault := &fakeVault{saved: map[string]string{"/key": "secret"}, loadErr: errVaultFailed}
	vault.onLoad = func() { app.LockNow() }
	app.vault = vault
	open := func(string) error { t.Fatal("opened the key"); return nil }
	if err := app.unlockSSHKey(app.sshContext(), "tab", "/key", open); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	if !vault.has("/key") || vault.loads != 1 {
		t.Fatalf("saved = %v, loads = %d", vault.saved, vault.loads)
	}
}

func TestDisableBiometricUnlockForgetsUnlockedKey(t *testing.T) {
	const passphrase = "correct horse"
	f := startNativeSSHFixture(t, passphrase)
	path := expandHome("~/.ssh/id_ed25519")
	f.server.IdentityFile = filepath.Dir(path) + "/./id_ed25519"
	app := NewApp()
	defer app.nativeSSH.close()
	app.sshBackendOnce.Do(func() { app.sshBackend = &app.nativeSSH })
	app.nativeSSH.prompt = app.unlockSSHKey
	vault := &fakeVault{saved: map[string]string{path: passphrase}}
	app.vault = vault
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := app.nativeSSH.client(ctx, f.server, "tab", true); err != nil {
		t.Fatal(err)
	}
	if len(app.nativeSSH.signers) != 1 || vault.loads != 1 {
		t.Fatalf("signers = %d, loads = %d", len(app.nativeSSH.signers), vault.loads)
	}
	if err := app.DisableBiometricUnlock("id_ed25519"); err != nil {
		t.Fatal(err)
	}
	if len(app.nativeSSH.signers) != 0 || vault.has(path) {
		t.Fatal("the key is still unlocked or its passphrase saved")
	}
}
