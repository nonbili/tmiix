package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// startTwoKeyServer has an Ed25519 and an ECDSA host key, as sshd does.
func startTwoKeyServer(t *testing.T, f *nativeSSHFixture, login ssh.PublicKey) (ed25519Key, ecdsaKey ssh.PublicKey) {
	t.Helper()
	_, edSigner := newTestSSHKey(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecSigner, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if login != nil && ssh.FingerprintSHA256(key) != ssh.FingerprintSHA256(login) {
			return nil, errors.New("unauthorized key")
		}
		return nil, nil
	}}
	config.AddHostKey(edSigner)
	config.AddHostKey(ecSigner)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				server, channels, requests, err := ssh.NewServerConn(conn, config)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(requests)
				for channel := range channels {
					_ = channel.Reject(ssh.Prohibited, "")
				}
				_ = server.Close()
			}()
		}
	}()
	f.server.Port = listener.Addr().(*net.TCPAddr).Port
	return edSigner.PublicKey(), ecSigner.PublicKey()
}

func TestNativeSSHAsksForTheKnownHostKeyType(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	edKey, ecKey := startTwoKeyServer(t, &f, nil)
	transport := &nativeTransport{}
	_, otherSigner := newTestSSHKey(t)
	for name, test := range map[string]struct {
		known ssh.PublicKey
		ok    bool
	}{
		"ed25519": {edKey, true},
		"ecdsa":   {ecKey, true},
		"changed": {otherSigner.PublicKey(), false},
	} {
		f.writeKnownHosts(t, test.known)
		client, err := transport.dial(context.Background(), f.server, "", false)
		if (err == nil) != test.ok {
			t.Errorf("%s: err = %v", name, err)
		}
		if client != nil {
			_ = client.Close()
		}
	}
}

// slowAgent takes a while to sign, like a user who has to approve it.
type slowAgent struct {
	agent.Agent
	delay time.Duration
}

func (a slowAgent) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	time.Sleep(a.delay)
	return a.Agent.Sign(key, data)
}

func TestNativeSSHWaitsForAgentApproval(t *testing.T) {
	f := startNativeSSHFixture(t, "")
	key, signer := newTestSSHKey(t)
	hostKey, _ := startTwoKeyServer(t, &f, signer.PublicKey())
	f.writeKnownHosts(t, hostKey)
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: key}); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(t.TempDir(), "agent")
	listener, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() { _ = agent.ServeAgent(slowAgent{keyring, 3 * time.Second}, conn) }()
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", sock)
	transport := &nativeTransport{}
	client, err := transport.dial(context.Background(), f.server, "", false)
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := transport.dial(ctx, f.server, "", false); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("cancelled login: err = %v after %v", err, time.Since(start))
	}
}
