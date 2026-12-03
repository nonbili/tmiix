package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestSSHKeyCreateImportAndList(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ssh")
	for _, tc := range []struct{ name, passphrase string }{
		{"plain", ""}, {"encrypted", "test passphrase"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			private, public, err := createSSHKey(tc.passphrase)
			if err != nil {
				t.Fatal(err)
			}
			prompts := 0
			parsed, comment, err := parseImportedSSHKey(private, func() (string, error) {
				prompts++
				return tc.passphrase, nil
			})
			if err != nil || ssh.FingerprintSHA256(parsed) != ssh.FingerprintSHA256(public) {
				t.Fatalf("private key round trip: %v", err)
			}
			encrypted := tc.passphrase != ""
			if (prompts == 1) != encrypted {
				t.Fatalf("prompts = %d, encrypted = %t", prompts, encrypted)
			}
			if err := storeSSHKey(dir, tc.name, private, parsed, comment, false); err != nil {
				t.Fatal(err)
			}
			info, _, err := readSSHKeyInfo(dir, tc.name)
			if err != nil || info.Encrypted != encrypted || info.KeyType != ssh.KeyAlgoED25519 ||
				info.Fingerprint != ssh.FingerprintSHA256(public) || !strings.HasPrefix(info.Comment, "tmiix@") {
				t.Fatalf("key metadata = %+v, error = %v", info, err)
			}
			for _, path := range []string{info.IdentityFile, info.IdentityFile + ".pub"} {
				stat, err := os.Stat(path)
				if err != nil || stat.Mode().Perm() != 0o600 {
					t.Fatalf("%s has unexpected permissions: %v, %v", path, stat, err)
				}
			}
			if err := storeSSHKey(dir, tc.name, private, parsed, comment, false); err == nil {
				t.Fatal("existing key overwritten without confirmation")
			}
			if err := storeSSHKey(dir, tc.name, private, parsed, comment, true); err != nil {
				t.Fatal(err)
			}
		})
	}
	stat, err := os.Stat(dir)
	if err != nil || stat.Mode().Perm() != 0o700 {
		t.Fatalf("key directory permissions: %v, %v", stat, err)
	}
}

func TestSSHKeyImportRejectsInvalidData(t *testing.T) {
	private, public, err := createSSHKey("correct")
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range [][]byte{ssh.MarshalAuthorizedKey(public), []byte("garbage")} {
		if _, _, err := parseImportedSSHKey(input, func() (string, error) {
			t.Fatal("prompted for invalid private key")
			return "", nil
		}); err == nil || !strings.Contains(err.Error(), "private key") {
			t.Fatalf("expected clear validation error, got %v", err)
		}
	}
	if _, _, err := parseImportedSSHKey(private, func() (string, error) { return "wrong", nil }); err == nil {
		t.Fatal("accepted incorrect passphrase")
	}
	cancelled := errors.New("cancelled")
	if _, _, err := parseImportedSSHKey(private, func() (string, error) { return "", cancelled }); !errors.Is(err, cancelled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	for _, name := range []string{"../escape", "known_hosts", "key.pub", "/absolute", "config"} {
		if err := validateSSHKeyName(name); err == nil {
			t.Errorf("accepted unsafe or reserved name %q", name)
		}
	}
}

func TestImportedOpenSSHKeyComment(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const want = "Original comment from a different machine"
	dir := t.TempDir()
	for _, encrypted := range []bool{false, true} {
		var block *pem.Block
		if encrypted {
			block, err = ssh.MarshalPrivateKeyWithPassphrase(private, want, []byte("test-passphrase"))
		} else {
			block, err = ssh.MarshalPrivateKey(private, want)
		}
		if err != nil {
			t.Fatal(err)
		}
		data := pem.EncodeToMemory(block)
		key, comment, err := parseImportedSSHKey(data, func() (string, error) { return "test-passphrase", nil })
		// Encrypted keys fall back to the default comment.
		wantComment, wantStored := want, want
		if encrypted {
			wantComment, wantStored = "", "tmiix@"+runtime.GOOS
		}
		if err != nil || comment != wantComment {
			t.Fatalf("encrypted = %t, comment = %q, err = %v", encrypted, comment, err)
		}
		if err := storeSSHKey(dir, "imported", data, key, comment, encrypted); err != nil {
			t.Fatal(err)
		}
		info, _, err := readSSHKeyInfo(dir, "imported")
		if err != nil || info.Comment != wantStored {
			t.Fatalf("public comment = %q, err = %v", info.Comment, err)
		}
	}
}
