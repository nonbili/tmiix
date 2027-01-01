package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type sshHostTrust struct {
	Address     string `json:"address"`
	KeyType     string `json:"keyType"`
	Fingerprint string `json:"fingerprint"`
}

var knownHostsMu sync.Mutex

func verifyKnownHost(path, address string, remote net.Addr, key ssh.PublicKey) error {
	verify, err := knownhosts.New(path)
	if errors.Is(err, os.ErrNotExist) {
		// Only a missing file is equivalent to an empty database.
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			return &knownhosts.KeyError{}
		}
	}
	if err != nil {
		return fmt.Errorf("load SSH host keys: %w", err)
	}
	return verify(address, remote, key)
}

// hostKeyAlgorithms puts the types of the keys known for address first, as
// OpenSSH does. Otherwise a server could send a key of another type, which looks
// like a changed key. The result is nil, for the default order, if none is known.
func hostKeyAlgorithms(path, address string, remote net.Addr) []string {
	// A key that no server has, to get the known ones from the error.
	probe, err := ssh.NewPublicKey(ed25519.PublicKey(make([]byte, ed25519.PublicKeySize)))
	if err != nil {
		return nil
	}
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	var keyErr *knownhosts.KeyError
	if !errors.As(verifyKnownHost(path, address, remote, probe), &keyErr) || len(keyErr.Want) == 0 {
		return nil
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(contents), "\n")
	known := map[string]bool{}
	for _, want := range keyErr.Want {
		// The key of a certificate authority is not the host's own, and the
		// default order has certificates first.
		if want.Line > len(lines) || strings.HasPrefix(strings.TrimSpace(lines[want.Line-1]), "@") {
			return nil
		}
		known[want.Key.Type()] = true
	}
	var first, rest []string
	// The default order also ends with the insecure ones, for old servers.
	for _, algorithm := range append(ssh.SupportedAlgorithms().HostKeys, ssh.InsecureAlgorithms().HostKeys...) {
		keyType := algorithm
		if algorithm == ssh.KeyAlgoRSASHA256 || algorithm == ssh.KeyAlgoRSASHA512 {
			keyType = ssh.KeyAlgoRSA
		}
		if known[keyType] {
			first = append(first, algorithm)
		} else {
			rest = append(rest, algorithm)
		}
	}
	return append(first, rest...)
}

func checkKnownHost(path, address string, remote net.Addr, key ssh.PublicKey) (unknown bool, err error) {
	err = verifyKnownHost(path, address, remote, key)
	var keyErr *knownhosts.KeyError
	if errors.As(err, &keyErr) {
		if len(keyErr.Want) == 0 {
			return true, fmt.Errorf("unknown SSH host key for %s (%s)", address, ssh.FingerprintSHA256(key))
		}
		return false, fmt.Errorf("SSH host key mismatch: The host key for %s has changed. This could be a man-in-the-middle attack. New fingerprint: %s. Verify it with the server owner before removing the old entry in Known hosts.", address, ssh.FingerprintSHA256(key))
	}
	return false, err
}

func trustKnownHost(path, address string, remote net.Addr, key ssh.PublicKey) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil || strings.ContainsAny(host, ",*?!|#@[] \t\r\n") {
		return fmt.Errorf("invalid SSH host name %q", address)
	}
	knownHostsMu.Lock()
	defer knownHostsMu.Unlock()
	// Another connection may have added this host while the prompt was open.
	if unknown, err := checkKnownHost(path, address, remote, key); !unknown {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	contents, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	line := knownhosts.Line([]string{address}, key) + "\n"
	if len(contents) > 0 && contents[len(contents)-1] != '\n' {
		line = "\n" + line
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.WriteString(line)
	return errors.Join(writeErr, file.Close())
}

func (r *passphraseRegistry) requestHostTrust(ctx context.Context, owner string, host sshHostTrust) error {
	req := r.addRequest(owner, "", false, true)
	defer r.cancel(req.id)
	emitEvent("ssh:host-trust", map[string]any{"id": req.id, "host": host})
	defer emitEvent("ssh:host-trust-done", req.id)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case value := <-req.reply:
		if value != "trust" {
			return errors.New("SSH host trust cancelled")
		}
		return ctx.Err()
	}
}

func (a *App) ResolveSSHHostTrust(id string, trust bool) {
	value := ""
	if trust {
		value = "trust"
	}
	a.passphrases.resolveRequest(id, value, true)
}
