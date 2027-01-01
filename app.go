package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"log"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type ptySession struct {
	stream          terminalStream
	cancel          context.CancelFunc
	resizeMu        sync.Mutex
	ttyName         string // slave pty path (e.g. /dev/pts/4); see DetectTabSession.
	pid             int
	gen             uint64
	watchPassphrase bool
	// authenticated is set once the remote shell prints its tty marker.
	// After that, passphrase prompts come from programs inside the session
	// and are left for the terminal. Touched only by readTab.
	authenticated bool
	serverName    string
	// remoteShell is set for a login shell on a server, rather than a tmux
	// session. Set before readTab starts.
	remoteShell bool
	// server is what a remote tab connected to, even if the saved server was
	// edited since. Guarded by App.mu.
	server    *SSHServer
	serverCtx context.Context // ends with the connection
	lineBuf   []byte
	// remoteTTY is the tty on the server, reported by the marker in
	// remoteTTYReport. Guarded by App.mu; see DetectTabSession.
	remoteTTY string
	// Scan state for that marker; touched only by readTab.
	ttyBuf     []byte
	ttyScanned int
	ttyDone    bool
}

// Tests can exercise terminal and passphrase handling without a desktop app.
func emitEvent(name string, data any) {
	if app := application.Get(); app != nil {
		app.Event.Emit(name, data)
	}
}

type App struct {
	ctx            context.Context
	mu             sync.Mutex
	tabs           map[string]*ptySession
	tabSizes       map[string]terminalSize // most recent viewport, retained across a disconnect
	lastSize       terminalSize            // of any tab, as they share one area
	disconnecting  map[string]bool         // servers to disconnect once their tabs are closed
	gen            uint64
	passphrases    *passphraseRegistry
	unlockingMu    sync.Mutex
	unlocking      int // SSH keys that wait for the user
	nativeSSH      nativeTransport
	sshBackendOnce sync.Once
	sshBackend     remoteTransport
	askpass        askpassServer
	autoLock       autoLocker
	forwards       forwardManager
	vault          keyVault // nil where unsupported
	sshCtxMu       sync.Mutex
	sshCtx         context.Context
	cancelSSHCtx   context.CancelFunc
	// lastUploadDir is where the upload file picker last selected from, so
	// repeated uploads reopen in the same place. In-memory only.
	lastUploadDir string
}

func NewApp() *App {
	return &App{
		tabs:        map[string]*ptySession{},
		passphrases: newPassphraseRegistry(),
		forwards:    newForwardManager(),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.startPlatform()
}

const terminalType = "xterm-256color"

func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	ids := make([]string, 0, len(a.tabs))
	for id := range a.tabs {
		ids = append(ids, id)
	}
	a.mu.Unlock()
	for _, id := range ids {
		a.CloseTab(id)
	}
	a.stopAllForwards()
	a.nativeSSH.close()
	a.askpass.close()
	shutdownSSHAgent()
}

// tmuxClientFeatures is passed via `tmux -T` on attach so tmux advertises
// terminal capabilities to inside-tmux programs regardless of what the
// attach client's env happens to carry. xterm.js in tmiix supports all of
// these, and forcing them prevents apps like Claude Code from falling back
// to ASCII/16-color rendering when re-attaching with a minimal env.
const tmuxClientFeatures = "256,RGB,clipboard,ccolour,cstyle,extkeys,focus,mouse,overline,strikethrough,sync,title,usstyle"

// DetectTabSession reports the tmux session name attached inside the given
// tab's pty, if any. A tab starts as a plain shell with no known session, but
// the user (or a script) may run `tmux new-session`/`tmux attach` directly in
// that shell rather than through tmiix's own attach flow, leaving the app
// unaware a session is now live there. We match the tab's slave tty path
// against `tmux list-clients`, which reports the tty each attached client is
// running on — the same tty as the tab's slave, since the tmux client is
// just another process in that shell.
// For an ssh-backed tab the local pty belongs to the ssh client, not to the
// shell that ran tmux, so we match against the tty the remote shell reported
// on connect (see remoteShellScript) and query the remote tmux server instead.
func (a *App) DetectTabSession(tabId string) (string, error) {
	a.mu.Lock()
	s, ok := a.tabs[tabId]
	var tty, serverName, remoteTTY string
	if ok {
		tty, serverName, remoteTTY = s.ttyName, s.serverName, s.remoteTTY
	}
	a.mu.Unlock()
	if !ok {
		return "", nil
	}
	if serverName != "" {
		return a.detectRemoteTabSession(serverName, remoteTTY)
	}
	return detectLocalTabSession(tty)
}

// clientTTYFormat pairs each attached client's tty with its session. The
// separator is a space rather than a tab because some tmux builds sanitize
// control characters out of `list-clients` output (turning a tab into "_"),
// and a tty path never contains a space.
const clientTTYFormat = "#{client_tty} #{session_name}"

func sessionForClientTTY(listClientsOutput, tty string) string {
	trimmed := strings.TrimSpace(listClientsOutput)
	if trimmed == "" || tty == "" {
		return ""
	}
	for _, line := range strings.Split(trimmed, "\n") {
		clientTty, sessionName, found := strings.Cut(strings.TrimSpace(line), " ")
		if found && clientTty == tty {
			return sessionName
		}
	}
	return ""
}

// expectedSize returns the size a tab had, or for a new one will most likely
// get. Must be called with mu held.
func (a *App) expectedSize(tabId string) terminalSize {
	if size := a.tabSizes[tabId]; size.valid() {
		return size
	}
	return a.lastSize
}

func (a *App) openTab(tabId, serverName string, watchPassphrase, expectTTYMarker bool, open func(context.Context, *ptySession, terminalSize) (terminalStream, string, int, error)) error {
	ctx, cancel := context.WithCancel(a.sshContext())
	a.mu.Lock()
	old := a.tabs[tabId]
	a.gen++
	s := &ptySession{
		cancel:          cancel,
		gen:             a.gen,
		watchPassphrase: watchPassphrase,
		serverName:      serverName,
		ttyDone:         !expectTTYMarker,
	}
	a.tabs[tabId] = s
	retained := a.tabSizes[tabId].valid()
	initialSize := a.expectedSize(tabId)
	a.mu.Unlock()
	if old != nil {
		a.stopTab(tabId, old)
	}

	stream, tty, pid, err := open(ctx, s, initialSize)
	a.mu.Lock()
	if a.tabs[tabId] != s {
		a.mu.Unlock()
		if err == nil {
			_ = stream.Close()
		}
		return context.Canceled
	}
	if err != nil {
		delete(a.tabs, tabId)
		if !retained {
			delete(a.tabSizes, tabId)
		}
		a.mu.Unlock()
		cancel()
		log.Printf("terminal start failed tab=%s err=%v", tabId, err)
		return err
	}
	// Publish the stream before applying the initial size, while serializing
	// it with any newer resize. The resize itself can block on the transport.
	s.resizeMu.Lock()
	size := a.tabSizes[tabId]
	s.stream, s.ttyName, s.pid = stream, tty, pid
	a.mu.Unlock()
	if size.valid() && size != initialSize {
		_ = resizeTerminal(tabId, stream, size.cols, size.rows)
	}
	s.resizeMu.Unlock()

	go a.readTab(tabId, s)
	return nil
}

func (a *App) WriteTab(tabId, data string) error {
	a.mu.Lock()
	var stream terminalStream
	if s := a.tabs[tabId]; s != nil {
		stream = s.stream
	}
	a.mu.Unlock()
	if stream == nil {
		return nil
	}
	_, err := stream.Write([]byte(data))
	if err != nil {
		log.Printf("terminal write failed tab=%s err=%v", tabId, err)
	}
	return err
}

func (a *App) ResizeTab(tabId string, cols, rows uint16) error {
	size := terminalSize{cols: cols, rows: rows}
	if !size.valid() {
		return nil
	}
	a.mu.Lock()
	a.lastSize = size
	s := a.tabs[tabId]
	if s != nil || a.tabSizes[tabId].valid() {
		if a.tabSizes == nil {
			a.tabSizes = make(map[string]terminalSize)
		}
		a.tabSizes[tabId] = size
	}
	if s == nil || s.stream == nil {
		a.mu.Unlock()
		return nil
	}
	stream := s.stream
	a.mu.Unlock()
	s.resizeMu.Lock()
	defer s.resizeMu.Unlock()
	a.mu.Lock()
	current := a.tabs[tabId]
	size = a.tabSizes[tabId]
	a.mu.Unlock()
	if current != s {
		return nil
	}
	return resizeTerminal(tabId, stream, size.cols, size.rows)
}

func resizeTerminal(tabId string, stream terminalStream, cols, rows uint16) error {
	if err := stream.Resize(cols, rows); err != nil {
		log.Printf("terminal resize failed tab=%s cols=%d rows=%d err=%v", tabId, cols, rows, err)
		return err
	}
	return nil
}

func (a *App) CloseTab(tabId string) {
	a.mu.Lock()
	delete(a.tabSizes, tabId)
	s, ok := a.tabs[tabId]
	if ok {
		delete(a.tabs, tabId)
	}
	a.mu.Unlock()
	if !ok {
		return
	}
	a.stopTab(tabId, s)
	a.disconnectUnused(s.serverName)
}

// detachTabs takes every tab out of the app, so none of them reports its closed
// stream as a dropped connection. The caller must stop them.
func (a *App) detachTabs() map[string]*ptySession {
	a.mu.Lock()
	defer a.mu.Unlock()
	tabs := a.tabs
	a.tabs = map[string]*ptySession{}
	clear(a.tabSizes)
	return tabs
}

// uiRestarted drops what belonged to the previous page. The new one does not
// know its tabs, and would reuse their ids. Connections stay open, so it can
// reattach to tmux sessions without asking for a passphrase.
func (a *App) uiRestarted() {
	tabs := a.detachTabs()
	a.passphrases.cancelAll()
	for id, s := range tabs {
		a.stopTab(id, s)
	}
	log.Printf("ui restarted: closed %d tabs", len(tabs))
}

func (a *App) stopTab(tabId string, s *ptySession) {
	if s.cancel != nil {
		s.cancel()
	}
	if s.watchPassphrase {
		a.passphrases.cancelFor(tabId)
	}
	a.mu.Lock()
	stream := s.stream
	a.mu.Unlock()
	if stream != nil {
		_ = stream.Close()
	}
}

func (a *App) readTab(tabId string, s *ptySession) {
	buf := make([]byte, 4096)
	for {
		n, err := s.stream.Read(buf)
		if n > 0 {
			data, ready := a.filterTabOutput(tabId, s, buf[:n])
			if ready {
				a.mu.Lock()
				current := a.tabs[tabId] == s
				a.mu.Unlock()
				if current {
					emitEvent("terminal:ready:"+tabId, nil)
				}
			}
			if len(data) > 0 {
				emitEvent("terminal:data:"+tabId, base64.StdEncoding.EncodeToString(data))
			}
		}
		if err != nil {
			if err != io.EOF {
				log.Printf("terminal read failed tab=%s err=%v", tabId, err)
			}
			break
		}
	}

	a.mu.Lock()
	current, ok := a.tabs[tabId]
	mine := ok && current.gen == s.gen
	if mine {
		delete(a.tabs, tabId)
	}
	a.mu.Unlock()
	if !mine {
		return
	}
	a.passphrases.cancelFor(tabId)

	// Distinguish a clean end (user left the shell, detached tmux, killed the
	// session) from a failure — most importantly an ssh connection that
	// dropped, as happens when the machine suspends/resumes. The frontend uses
	// this to decide whether to auto-reconnect remote tabs. We only reap here
	// when we still own the session; a concurrent CloseTab (a user-initiated
	// close) reaps it itself and is always treated as clean.
	s.cancel()
	werr := s.stream.Wait()
	_ = s.stream.Close()
	// Without the marker the shell never started, which is a failed connection.
	clean := werr == nil || s.remoteShell && s.authenticated && remoteShellExited(werr)
	if clean || s.serverName == "" {
		a.mu.Lock()
		if a.tabs[tabId] == nil {
			delete(a.tabSizes, tabId)
		}
		a.mu.Unlock()
	}
	if werr != nil && s.serverName != "" {
		log.Printf("remote terminal exited tab=%s err=%v", tabId, werr)
	}
	if clean {
		// Otherwise the tab may reconnect.
		a.disconnectUnused(s.serverName)
	}
	emitEvent("terminal:closed:"+tabId, clean)
}

func (a *App) filterTabOutput(tabId string, s *ptySession, data []byte) (output []byte, ready bool) {
	if s.ttyDone {
		if s.watchPassphrase && !s.authenticated {
			data = a.filterPassphrase(tabId, s, data)
		}
		return data, false
	}

	data = a.filterRemoteTTYMarker(s, data)
	if s.ttyDone {
		// The marker is printed by the remote shell, so SSH has
		// authenticated: any later "Enter passphrase" prompt comes from a
		// program inside the session (e.g. git push) and must reach the
		// terminal untouched. The marker and the first tmux redraw can
		// arrive in the same read, so stop watching before filtering.
		s.authenticated = true
		data = append(s.lineBuf, data...)
		s.lineBuf = nil
		return data, s.remoteTTY != ""
	}

	if s.watchPassphrase {
		data = a.filterPassphrase(tabId, s, data)
	}
	// Count only output that reaches the terminal, so intercepted login
	// prompts do not use up the budget for finding the marker.
	s.ttyScanned += len(data)
	// ttyBuf holds a possible marker that started within the budget (a
	// partial prefix, or a full prefix waiting for its BEL). Let it finish,
	// within a bound for a tty path.
	if s.ttyScanned > remoteTTYScanLimit || len(s.ttyBuf) > remoteTTYMarkerMaxLen {
		// Give up on the marker. Keep intercepting prompts: without the
		// marker we cannot tell whether SSH has authenticated.
		s.ttyDone = true
		held := s.ttyBuf
		s.ttyBuf = nil
		if s.watchPassphrase {
			held = a.filterPassphrase(tabId, s, held)
		}
		data = append(data, held...)
	}
	return data, false
}

// filterPassphrase scans pty output for ssh passphrase prompts. When it finds
// one, it routes the prompt to the UI via the passphrase registry, blocks for
// the reply, writes it back into the pty, and returns bytes to forward to the
// terminal view with the prompt suppressed.
var passphraseTrigger = []byte("Enter passphrase for key '")

func passphraseTriggerTailLen(data []byte) int {
	return triggerTailLen(data, passphraseTrigger)
}

// triggerTailLen returns the length of the suffix of data that is a prefix of
// trigger, i.e. how many trailing bytes must be held back because they could
// still turn into a full trigger once more output arrives.
func triggerTailLen(data, trigger []byte) int {
	limit := len(trigger) - 1
	if len(data) < limit {
		limit = len(data)
	}
	for n := limit; n > 0; n-- {
		if bytes.Equal(data[len(data)-n:], trigger[:n]) {
			return n
		}
	}
	return 0
}

// remoteTTYMarker is the OSC sequence remoteShellScript prints on connect to
// report the tty of the remote login shell. filterRemoteTTYMarker records the
// path and strips the sequence so it never reaches the terminal view.
var remoteTTYMarkerStart = []byte("\033]1337;tmiix-tty=")

const remoteTTYMarkerEnd = 0x07 // BEL

// remoteTTYScanLimit bounds how much output we buffer looking for the marker.
// It is printed before the login shell execs, so it always lands in the first
// bytes; the limit just stops us scanning forever on an older/custom setup
// that never emits it. filterTabOutput enforces it.
const remoteTTYScanLimit = 8192

// remoteTTYMarkerMaxLen bounds a marker that started within the scan limit
// but has not reached its BEL yet.
const remoteTTYMarkerMaxLen = 512

func (a *App) filterRemoteTTYMarker(s *ptySession, data []byte) []byte {
	s.ttyBuf = append(s.ttyBuf, data...)

	flush := func(keep int) []byte {
		out := append([]byte(nil), s.ttyBuf[:len(s.ttyBuf)-keep]...)
		s.ttyBuf = append(s.ttyBuf[:0], s.ttyBuf[len(s.ttyBuf)-keep:]...)
		return out
	}

	idx := bytes.Index(s.ttyBuf, remoteTTYMarkerStart)
	if idx < 0 {
		return flush(triggerTailLen(s.ttyBuf, remoteTTYMarkerStart))
	}

	tail := s.ttyBuf[idx+len(remoteTTYMarkerStart):]
	endRel := bytes.IndexByte(tail, remoteTTYMarkerEnd)
	if endRel < 0 {
		// Marker started but is not complete yet — forward what precedes it.
		return flush(len(s.ttyBuf) - idx)
	}

	ttyPath := strings.TrimSpace(string(tail[:endRel]))
	markerEnd := idx + len(remoteTTYMarkerStart) + endRel + 1
	out := append([]byte(nil), s.ttyBuf[:idx]...)
	out = append(out, s.ttyBuf[markerEnd:]...)
	s.ttyBuf = nil
	s.ttyDone = true

	a.mu.Lock()
	if strings.HasPrefix(ttyPath, "/dev/") {
		s.remoteTTY = ttyPath
	}
	a.mu.Unlock()
	return out
}

func (a *App) filterPassphrase(tabId string, s *ptySession, data []byte) []byte {
	s.lineBuf = append(s.lineBuf, data...)
	var out []byte
	for {
		idx := bytes.Index(s.lineBuf, passphraseTrigger)
		if idx < 0 {
			// Only retain the suffix that could still become the start of a
			// future prompt. Holding a fixed-length tail delays normal echoed
			// terminal input until enough bytes accumulate.
			keep := passphraseTriggerTailLen(s.lineBuf)
			flush := len(s.lineBuf) - keep
			if flush > 0 {
				out = append(out, s.lineBuf[:flush]...)
				s.lineBuf = append(s.lineBuf[:0], s.lineBuf[flush:]...)
			}
			return out
		}
		// Need the closing "': " to have the full prompt.
		tail := s.lineBuf[idx+len(passphraseTrigger):]
		endRel := bytes.Index(tail, []byte("': "))
		if endRel < 0 {
			// Incomplete prompt — forward bytes before the trigger, wait for more.
			out = append(out, s.lineBuf[:idx]...)
			s.lineBuf = append(s.lineBuf[:0], s.lineBuf[idx:]...)
			return out
		}
		promptEnd := idx + len(passphraseTrigger) + endRel + len("': ")
		prompt := string(s.lineBuf[idx : promptEnd-1]) // drop trailing space

		if !isLocalPassphrasePrompt(prompt) {
			// Prompt for a key that doesn't exist locally — it came from a
			// program inside the remote session. Forward it untouched so it
			// renders in the terminal where the user can answer it.
			out = append(out, s.lineBuf[:promptEnd]...)
			s.lineBuf = append(s.lineBuf[:0], s.lineBuf[promptEnd:]...)
			continue
		}

		out = append(out, s.lineBuf[:idx]...) // pre-prompt output (usually empty)
		s.lineBuf = append(s.lineBuf[:0], s.lineBuf[promptEnd:]...)

		reply := a.passphrases.request(a.ctx, tabId, prompt)
		val, ok := <-reply
		if !ok {
			// cancelled
			return out
		}
		_, _ = s.stream.Write([]byte(val + "\n"))
	}
}
