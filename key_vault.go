package main

import (
	"context"
	"errors"
	"log"
	"path/filepath"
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

// unlockSSHKey passes the passphrase for the key at path to open: from the vault
// if it is there, otherwise by asking the user to type it.
func (a *App) unlockSSHKey(ctx context.Context, owner, path string, open func(passphrase string) error) error {
	// The UI must not replace an attempt that waits for the user. It cannot see
	// the biometric prompt, which belongs to the system.
	a.addUnlocking(1)
	defer a.addUnlocking(-1)
	path = filepath.Clean(path)
	useVault := a.vault != nil && a.vault.available()
	if useVault && a.vault.has(path) {
		passphrase, err := a.vault.load(ctx, path)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err == nil && open(passphrase) == nil:
			return nil
		case errors.Is(err, errVaultCancelled):
			return errPassphraseCancelled
		case err == nil || errors.Is(err, errVaultInvalidated):
			// The key was replaced, or the enrolled biometrics changed.
			a.vault.remove(path)
		}
	}
	offerRemember := useVault && isManagedSSHKey(path) && !a.vault.has(path)
	passphrase, remember, err := a.passphrases.requestKey(ctx, owner, path, offerRemember)
	if err != nil {
		return err
	}
	if open(passphrase) != nil || !remember {
		return nil
	}
	if err := a.vault.store(ctx, path, passphrase); err != nil && ctx.Err() == nil {
		log.Printf("key vault: store: %v", err)
		if !errors.Is(err, errVaultCancelled) {
			emitEvent("ssh:remember-failed", nil)
		}
	}
	return nil
}

// addUnlocking keeps the lock while it emits, so that the UI gets the counts in order.
func (a *App) addUnlocking(delta int) {
	a.unlockingMu.Lock()
	defer a.unlockingMu.Unlock()
	a.unlocking += delta
	emitEvent("ssh:unlocking", a.unlocking)
}

// isManagedSSHKey reports whether SSH keys lists the key at path, which is where
// its saved passphrase can be removed.
func isManagedSSHKey(path string) bool {
	dir, err := sshDirectory()
	if err != nil || filepath.Dir(path) != filepath.Clean(dir) {
		return false
	}
	_, _, err = readSSHKeyInfo(dir, filepath.Base(path))
	return err == nil
}

// forgetKeyPassphrase also forgets the unlocked key, so the next connection asks.
func (a *App) forgetKeyPassphrase(path string) {
	if a.vault != nil {
		a.vault.remove(filepath.Clean(path))
	}
	a.nativeSSH.mu.Lock()
	delete(a.nativeSSH.signers, filepath.Clean(path))
	a.nativeSSH.mu.Unlock()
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
