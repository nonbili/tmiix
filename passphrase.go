package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type passphraseRequest struct {
	id           string
	owner        string // tabId, or empty for one-shot (e.g. ListRemoteSessions)
	prompt       string
	reply        chan string
	cacheInAgent bool
	hostTrust    bool
	remember     bool // the answer should go into the key vault
	seq          int
	event        map[string]any // opens the dialog for a passphrase
}

var errPassphraseCancelled = errors.New("SSH passphrase cancelled")

type passphraseRegistry struct {
	// notifyMu keeps the events in the order of the changes to shown. It is
	// taken before mu.
	notifyMu sync.Mutex

	mu      sync.Mutex
	pending map[string]*passphraseRequest
	lastSeq int
	// shown is the request in the dialog, which has room for one: a newer
	// request replaces it, and it returns when that one is gone.
	shown string
}

func newPassphraseRegistry() *passphraseRegistry {
	return &passphraseRegistry{pending: map[string]*passphraseRequest{}}
}

// request emits an askpass event to the UI and returns a channel the caller
// should read from to receive the passphrase. The channel is closed (yielding
// ok=false) if the request is cancelled.
func (r *passphraseRegistry) request(ctx context.Context, owner, prompt string) <-chan string {
	return r.register(owner, prompt, true).reply
}

func (r *passphraseRegistry) requestNative(ctx context.Context, owner, path string) (string, error) {
	passphrase, _, err := r.requestKey(ctx, owner, path, false)
	return passphrase, err
}

// requestKey also reports whether the user, if offered, chose to remember the
// passphrase.
func (r *passphraseRegistry) requestKey(ctx context.Context, owner, path string, offerRemember bool) (string, bool, error) {
	req := r.addRequest(owner, "Enter passphrase for key '"+path+"'", false, false)
	r.show(req, map[string]any{"id": req.id, "prompt": req.prompt, "offerRemember": offerRemember})
	defer r.cancel(req.id)
	select {
	case <-ctx.Done():
		return "", false, ctx.Err()
	case val, ok := <-req.reply:
		if !ok {
			return "", false, errPassphraseCancelled
		}
		return val, offerRemember && req.remember, nil
	}
}

func (r *passphraseRegistry) register(owner, prompt string, cacheInAgent bool) *passphraseRequest {
	req := r.addRequest(owner, prompt, cacheInAgent, false)
	r.show(req, map[string]any{"id": req.id, "prompt": prompt})
	return req
}

func (r *passphraseRegistry) show(req *passphraseRequest, event map[string]any) {
	r.notifyMu.Lock()
	defer r.notifyMu.Unlock()
	r.mu.Lock()
	req.event = event
	// It may have been cancelled meanwhile.
	pending := r.pending[req.id] == req
	if pending {
		r.shown = req.id
	}
	r.mu.Unlock()
	if pending {
		emitEvent("ssh:passphrase", event)
	}
}

// showNext closes the dialog if it shows the request id, which is gone, and
// opens it again for the newest request that still waits.
func (r *passphraseRegistry) showNext(id string) {
	r.notifyMu.Lock()
	defer r.notifyMu.Unlock()
	r.mu.Lock()
	if r.shown != id {
		r.mu.Unlock()
		return
	}
	var next *passphraseRequest
	for _, req := range r.pending {
		if req.event != nil && (next == nil || req.seq > next.seq) {
			next = req
		}
	}
	r.shown = ""
	if next != nil {
		r.shown = next.id
	}
	r.mu.Unlock()
	emitEvent("ssh:passphrase-done", id)
	if next != nil {
		emitEvent("ssh:passphrase", next.event)
	}
}

func (r *passphraseRegistry) addRequest(owner, prompt string, cacheInAgent, hostTrust bool) *passphraseRequest {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	req := &passphraseRequest{
		id:           hex.EncodeToString(buf[:]),
		owner:        owner,
		prompt:       prompt,
		reply:        make(chan string, 1),
		cacheInAgent: cacheInAgent,
		hostTrust:    hostTrust,
	}
	r.mu.Lock()
	r.lastSeq++
	req.seq = r.lastSeq
	r.pending[req.id] = req
	r.mu.Unlock()
	return req
}

func (r *passphraseRegistry) remember(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if req := r.pending[id]; req != nil {
		req.remember = true
	}
}

// resolve delivers value to the waiter and returns the original prompt (if any)
// so callers can act on the parsed key path (e.g. push into ssh-agent).
func (r *passphraseRegistry) resolve(id, value string) string {
	return r.resolveRequest(id, value, false)
}

func (r *passphraseRegistry) resolveRequest(id, value string, hostTrust bool) string {
	r.mu.Lock()
	req := r.pending[id]
	if req == nil || req.hostTrust != hostTrust {
		r.mu.Unlock()
		return ""
	}
	delete(r.pending, id)
	r.mu.Unlock()
	req.reply <- value
	close(req.reply)
	r.showNext(id)
	if req.cacheInAgent {
		return req.prompt
	}
	return ""
}

func (r *passphraseRegistry) cancel(id string) {
	r.mu.Lock()
	req, ok := r.pending[id]
	delete(r.pending, id)
	r.mu.Unlock()
	if !ok {
		return
	}
	close(req.reply)
	r.showNext(id)
}

// cancelFor cancels any pending prompts owned by the given id (e.g. tabId).
func (r *passphraseRegistry) cancelFor(owner string) {
	r.mu.Lock()
	ids := make([]string, 0)
	for id, req := range r.pending {
		if req.owner == owner {
			ids = append(ids, id)
		}
	}
	r.mu.Unlock()
	for _, id := range ids {
		r.cancel(id)
	}
}

func (r *passphraseRegistry) cancelAll() {
	r.mu.Lock()
	pending := r.pending
	r.pending = map[string]*passphraseRequest{}
	shown := r.shown
	r.mu.Unlock()
	for _, req := range pending {
		close(req.reply)
	}
	if shown != "" {
		r.showNext(shown)
	}
}

// Bound methods called by the frontend modal.

func (a *App) SubmitPassphrase(id, value string, remember bool) {
	if remember {
		a.passphrases.remember(id)
	}
	prompt := a.passphrases.resolve(id, value)
	if keyPath := parsePassphraseKeyPath(prompt); keyPath != "" {
		go a.addKeyToAgent(keyPath, value)
	}
}

func (a *App) CancelPassphrase(id string) {
	a.passphrases.cancel(id)
}

// parsePassphraseKeyPath extracts /path from "Enter passphrase for key '/path'".
func parsePassphraseKeyPath(prompt string) string {
	const pfx = "Enter passphrase for key '"
	i := strings.Index(prompt, pfx)
	if i < 0 {
		return ""
	}
	rest := prompt[i+len(pfx):]
	j := strings.LastIndex(rest, "'")
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// isLocalPassphrasePrompt reports whether a captured passphrase prompt concerns
// a key file that exists on the machine running tmiix. We only intercept prompts
// for local keys: those are the ones our local ssh client raises while
// connecting (and the only ones addKeyToAgent can cache via local ssh-add). A
// prompt naming a path that does not exist locally — e.g. a "/Users/..." path
// seen on a Linux host — was produced by a program running inside the remote
// session and must be left in the terminal for the user to answer there.
func isLocalPassphrasePrompt(prompt string) bool {
	keyPath := parsePassphraseKeyPath(prompt)
	if keyPath == "" {
		return false
	}
	if strings.HasPrefix(keyPath, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			keyPath = filepath.Join(home, keyPath[2:])
		}
	}
	if !filepath.IsAbs(keyPath) {
		return false
	}
	_, err := os.Stat(keyPath)
	return err == nil
}
