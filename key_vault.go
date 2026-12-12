package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"
)

// keyVault keeps SSH key passphrases that only a biometric scan can release.
// Only Android has one.
type keyVault interface {
	available() bool
	has(path string) bool
	// store and load show the system's biometric prompt.
	store(ctx context.Context, path, passphrase string) error
	load(ctx context.Context, path string) (string, error)
	remove(path string)
}

var (
	errVaultCancelled   = errors.New("biometric prompt cancelled")
	errVaultInvalidated = errors.New("saved passphrase is no longer readable")
	errVaultFailed      = errors.New("biometric unlock failed")
)

// keyPassphrase returns the passphrase for the key at path: from the vault if
// it is there, otherwise by asking the user to type it.
func (a *App) keyPassphrase(ctx context.Context, owner, path string) (string, error) {
	path = filepath.Clean(path)
	if a.vault == nil || !a.vault.available() {
		return a.passphrases.requestNative(ctx, owner, path)
	}
	if a.vault.has(path) {
		passphrase, err := a.vault.load(ctx, path)
		switch {
		case err == nil && passphraseOpens(path, passphrase):
			return passphrase, nil
		case ctx.Err() != nil:
			return "", ctx.Err()
		case errors.Is(err, errVaultCancelled):
			return "", errPassphraseCancelled
		case err == nil || errors.Is(err, errVaultInvalidated):
			// The key was replaced, or the enrolled biometrics changed.
			a.vault.remove(path)
		}
	}
	passphrase, remember, err := a.passphrases.requestKey(ctx, owner, path, isManagedSSHKey(path) && !a.vault.has(path))
	if err != nil || !remember || !passphraseOpens(path, passphrase) {
		return passphrase, err
	}
	if err := a.vault.store(ctx, path, passphrase); err != nil && ctx.Err() == nil {
		log.Printf("key vault: store: %v", err)
		if !errors.Is(err, errVaultCancelled) {
			emitEvent("ssh:remember-failed", nil)
		}
	}
	return passphrase, nil
}

// isManagedSSHKey reports whether SSH keys lists the key at path, which is where
// its saved passphrase can be removed.
func isManagedSSHKey(path string) bool {
	dir, err := sshDirectory()
	return err == nil && filepath.Dir(path) == filepath.Clean(dir) && validateSSHKeyName(filepath.Base(path)) == nil
}

func passphraseOpens(path, passphrase string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	_, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
	return err == nil
}

func (a *App) forgetKeyPassphrase(path string) {
	if a.vault != nil {
		a.vault.remove(filepath.Clean(path))
	}
}

// DisableBiometricUnlock makes the key ask for its typed passphrase again.
func (a *App) DisableBiometricUnlock(name string) error {
	dir, err := a.nativeKeyDirectory()
	if err != nil {
		return err
	}
	if err := validateSSHKeyName(name); err != nil {
		return err
	}
	a.forgetKeyPassphrase(filepath.Join(dir, name))
	return nil
}
