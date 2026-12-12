package main

import (
	"encoding/pem"
	"net"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
)

// Support depends on the Go version, so a build with an older one fails here.
func TestMLDSAKeys(t *testing.T) {
	private, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := ssh.FingerprintSHA256(signer.PublicKey())

	plain, err := ssh.MarshalPrivateKey(private, "me@laptop")
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := ssh.MarshalPrivateKeyWithPassphrase(private, "me@laptop", []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	for name, block := range map[string]*pem.Block{"plain": plain, "encrypted": encrypted} {
		key, comment, err := parseImportedSSHKey(pem.EncodeToMemory(block), func() (string, error) { return "secret", nil })
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := ssh.FingerprintSHA256(key); got != fingerprint {
			t.Errorf("%s: fingerprint = %s, want %s", name, got, fingerprint)
		}
		if name == "plain" && comment != "me@laptop" {
			t.Errorf("comment = %q", comment)
		}
	}

	path := filepath.Join(t.TempDir(), "known_hosts")
	address := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 22}
	if err := trustKnownHost(path, "127.0.0.1:22", address, signer.PublicKey()); err != nil {
		t.Fatal(err)
	}
	if unknown, err := checkKnownHost(path, "127.0.0.1:22", address, signer.PublicKey()); unknown || err != nil {
		t.Fatalf("trusted host: unknown = %t, error %v", unknown, err)
	}
}
