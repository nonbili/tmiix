package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestRemoveKnownSSHHostPreservesOtherEntries(t *testing.T) {
	_, signer := newTestSSHKey(t)
	key := signer.PublicKey()
	suffix := "  " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) + "  keep this comment\r\n"
	preserved := []string{
		"# local policy\r\n",
		"\n",
		knownhosts.HashHostname("hashed.example") + suffix,
		"[target.example]:2222" + suffix,
		"  another.example" + suffix,
		"  sibling.example" + suffix,
		"@revoked target.example" + suffix,
		"*.fallback.example" + suffix,
		"# no trailing newline",
	}
	original := append([]string(nil), preserved...)
	original[5] = "  target.example,sibling.example" + suffix
	original = append(original[:7], append([]string{
		"target.example" + suffix,
		"[target.example]:22" + suffix,
	}, original[7:]...)...)
	path := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(path, []byte(strings.Join(original, "")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := removeKnownSSHHost(path, "[target.example]:22"); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(path)
	if err != nil || string(out) != strings.Join(preserved, "") {
		t.Fatalf("unexpected rewrite: %q, err = %v", out, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("permissions = %v, err = %v", info, err)
	}
}

func TestKnownSSHHostsListsAndRemovesAnExplicitHashedEntry(t *testing.T) {
	_, signer := newTestSSHKey(t)
	key := signer.PublicKey()
	target := knownhosts.HashHostname("[target.example]:2222")
	other := knownhosts.Line([]string{knownhosts.HashHostname("other.example")}, key) + "\n"
	line := knownhosts.Line([]string{target}, key) + "\n"
	known := listKnownSSHHosts(line+other, []SSHServer{{Host: "target.example", Port: 2222}})
	if len(known) != 2 || known[0].Address != "target.example:2222" ||
		known[0].Fingerprint != ssh.FingerprintSHA256(key) || known[1].Address != "Hashed host" {
		t.Fatalf("list = %+v", known)
	}
	path := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(path, []byte(line+other), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeKnownSSHHost(path, known[0].Token); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(path)
	if err != nil || string(out) != other {
		t.Fatalf("unrelated hash changed: %q, %v", out, err)
	}
	remote := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 2222}
	if unknown, _ := checkKnownHost(path, "target.example:2222", remote, key); !unknown {
		t.Fatal("removed hash did not return to the unknown host path")
	}
}
