package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsLocalPassphrasePrompt(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		prompt string
		want   bool
	}{
		{"local key", "Enter passphrase for key '" + keyPath + "'", true},
		{"missing path", "Enter passphrase for key '/Users/rnons/.ssh/id_ed25519'", false},
		{"relative path", "Enter passphrase for key 'id_ed25519'", false},
		{"not a prompt", "some other output", false},
	}
	for _, tc := range cases {
		if got := isLocalPassphrasePrompt(tc.prompt); got != tc.want {
			t.Errorf("%s: isLocalPassphrasePrompt(%q) = %v, want %v", tc.name, tc.prompt, got, tc.want)
		}
	}
}

// filterPassphrase must forward prompts for non-local keys to the terminal
// untouched (these originate from programs inside the remote session) instead of
// hijacking them into the askpass dialog.
func TestFilterPassphraseForwardsRemotePrompt(t *testing.T) {
	a := &App{passphrases: newPassphraseRegistry()}
	s := &ptySession{watchPassphrase: true}

	data := []byte("Enter passphrase for key '/Users/rnons/.ssh/id_ed25519': ")
	out := a.filterPassphrase("tab1", s, data)

	if string(out) != string(data) {
		t.Fatalf("remote prompt should pass through verbatim:\n got %q\nwant %q", out, data)
	}
	if len(s.lineBuf) != 0 {
		t.Fatalf("lineBuf should be drained, got %q", s.lineBuf)
	}
}

func TestFilterTabOutputForwardsPassphrasePromptsAfterSSHAuthentication(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	failOnPassphraseRequest(t, a)
	s := &ptySession{watchPassphrase: true}
	prompt := "Enter passphrase for key '" + keyPath + "': "
	marker := string(remoteTTYMarkerStart) + "/dev/pts/7\007"
	split := len(marker) / 2

	if out, ready := a.filterTabOutput("tab1", s, []byte("SSH banner\r\n"+marker[:split])); string(out) != "SSH banner\r\n" || ready {
		t.Fatalf("partial marker: output = %q, ready = %t", out, ready)
	}
	if out, ready := a.filterTabOutput("tab1", s, []byte(marker[split:]+prompt)); string(out) != prompt || !ready {
		t.Fatalf("marker and prompt in the same read: output = %q, ready = %t", out, ready)
	}
	if out, ready := a.filterTabOutput("tab1", s, []byte(prompt)); string(out) != prompt || ready {
		t.Fatalf("prompt in a later read: output = %q, ready = %t", out, ready)
	}
}

type recordingStream struct {
	terminalStream
	written []byte
}

func (r *recordingStream) Write(p []byte) (int, error) {
	r.written = append(r.written, p...)
	return len(p), nil
}

// failOnPassphraseRequest cancels and reports any passphrase request, so a
// prompt that should have been forwarded fails the test instead of hanging.
func failOnPassphraseRequest(t *testing.T, a *App) {
	t.Helper()
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(time.Millisecond):
			}
			a.passphrases.mu.Lock()
			var ids []string
			for id := range a.passphrases.pending {
				ids = append(ids, id)
			}
			a.passphrases.mu.Unlock()
			for _, id := range ids {
				t.Errorf("unexpected passphrase request %s", id)
				a.passphrases.cancel(id)
			}
		}
	}()
}

// answerPassphrase replies to the next passphrase request with value.
func answerPassphrase(t *testing.T, a *App, value string) {
	t.Helper()
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case <-done:
				return
			default:
			}
			a.passphrases.mu.Lock()
			var id string
			for k := range a.passphrases.pending {
				id = k
			}
			a.passphrases.mu.Unlock()
			if id != "" {
				a.passphrases.resolve(id, value)
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
}

func TestFilterTabOutputInterceptsLoginPromptAfterScanLimit(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	stream := &recordingStream{}
	s := &ptySession{watchPassphrase: true, stream: stream}
	banner := bytes.Repeat([]byte("x"), remoteTTYScanLimit+1)
	if out, ready := a.filterTabOutput("tab1", s, banner); !bytes.Equal(out, banner) || ready {
		t.Fatalf("scan limit: output len = %d, ready = %t", len(out), ready)
	}
	answerPassphrase(t, a, "secret")
	prompt := "Enter passphrase for key '" + keyPath + "': "
	if out, _ := a.filterTabOutput("tab1", s, []byte(prompt)); len(out) != 0 {
		t.Fatalf("login prompt after scan limit should be intercepted, got %q", out)
	}
	if string(stream.written) != "secret\n" {
		t.Fatalf("written = %q", stream.written)
	}
}

func TestFilterTabOutputInterceptedPromptDoesNotUseScanBudget(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	s := &ptySession{watchPassphrase: true, stream: &recordingStream{}}
	prompt := "Enter passphrase for key '" + keyPath + "': "
	banner := bytes.Repeat([]byte("x"), remoteTTYScanLimit-len(prompt)/2)
	if _, ready := a.filterTabOutput("tab1", s, banner); ready || s.ttyDone {
		t.Fatalf("banner: ready = %t, ttyDone = %t", ready, s.ttyDone)
	}
	answerPassphrase(t, a, "secret")
	if out, _ := a.filterTabOutput("tab1", s, []byte(prompt)); len(out) != 0 || s.ttyDone {
		t.Fatalf("prompt: output = %q, ttyDone = %t", out, s.ttyDone)
	}
	marker := string(remoteTTYMarkerStart) + "/dev/pts/7\007"
	if _, ready := a.filterTabOutput("tab1", s, []byte(marker)); !ready {
		t.Fatal("marker after an intercepted prompt should still be found")
	}
}

func TestFilterTabOutputFinishesMarkerStartedWithinScanLimit(t *testing.T) {
	a := NewApp()
	s := &ptySession{watchPassphrase: true}
	marker := string(remoteTTYMarkerStart) + "/dev/pts/7\007"
	split := len(remoteTTYMarkerStart) + 3
	banner := bytes.Repeat([]byte("x"), remoteTTYScanLimit-2)

	if out, ready := a.filterTabOutput("tab1", s, append(banner, marker[:split]...)); !bytes.Equal(out, banner) || ready || s.ttyDone {
		t.Fatalf("marker start: output len = %d, ready = %t, ttyDone = %t", len(out), ready, s.ttyDone)
	}
	if out, ready := a.filterTabOutput("tab1", s, []byte(marker[split:]+"after")); string(out) != "after" || !ready {
		t.Fatalf("marker end: output = %q, ready = %t", out, ready)
	}
}

func TestFilterTabOutputFinishesMarkerWithSplitPrefixAtScanLimit(t *testing.T) {
	a := NewApp()
	s := &ptySession{watchPassphrase: true}
	marker := string(remoteTTYMarkerStart) + "/dev/pts/7\007"
	split := 3 // inside the marker prefix
	banner := bytes.Repeat([]byte("x"), remoteTTYScanLimit-1)

	if out, ready := a.filterTabOutput("tab1", s, append(banner, marker[:split]...)); !bytes.Equal(out, banner) || ready || s.ttyDone {
		t.Fatalf("prefix start: output len = %d, ready = %t, ttyDone = %t", len(out), ready, s.ttyDone)
	}
	if out, ready := a.filterTabOutput("tab1", s, []byte(marker[split:]+"after")); string(out) != "after" || !ready {
		t.Fatalf("marker end: output = %q, ready = %t", out, ready)
	}
}

func TestReplacedPromptReturnsToDialog(t *testing.T) {
	r := newPassphraseRegistry()
	first := r.register("forward", "first", false)
	second := r.register("tab", "second", false)
	third := r.register("tab", "third", false)
	if r.shown != third.id {
		t.Fatal("the newest prompt is not shown")
	}
	r.cancel(second.id)
	if r.shown != third.id {
		t.Fatal("cancelling a hidden prompt changed the dialog")
	}
	r.resolve(third.id, "x")
	if r.shown != first.id {
		t.Fatal("the waiting prompt did not return")
	}
	r.cancelAll()
	if r.shown != "" {
		t.Fatal("a prompt is shown after all were cancelled")
	}
}
