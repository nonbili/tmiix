package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// PortForward forwards a local TCP port through a server's SSH connection, like
// ssh -L 127.0.0.1:LocalPort:RemoteHost:RemotePort.
type PortForward struct {
	ID         string `json:"id"`
	Server     string `json:"server"`
	LocalPort  int    `json:"localPort"`
	RemoteHost string `json:"remoteHost"`
	RemotePort int    `json:"remotePort"`
}

type PortForwardStatus struct {
	PortForward
	// Running means the local port is listening.
	Running bool `json:"running"`
	// Connected means the forward has a live SSH connection. A running forward
	// without one connects again for its next client.
	Connected bool `json:"connected"`
	// Connecting means an attempt to connect is under way.
	Connecting  bool   `json:"connecting"`
	Connections int    `json:"connections"`
	Error       string `json:"error,omitempty"`
}

// The local end only listens on loopback, so other devices cannot use it.
const forwardBindHost = "127.0.0.1"

func (f PortForward) localAddress() string {
	return net.JoinHostPort(forwardBindHost, strconv.Itoa(f.LocalPort))
}

func (f PortForward) remoteAddress() string {
	return net.JoinHostPort(f.RemoteHost, strconv.Itoa(f.RemotePort))
}

func (f PortForward) describe() string {
	return fmt.Sprintf("localhost:%d → %s %s", f.LocalPort, f.Server, f.remoteAddress())
}

func forwardsConfigPath() (string, error) {
	dir, err := appConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "forwards.json"), nil
}

var forwardsFileMu sync.Mutex

func loadForwards() ([]PortForward, error) {
	path, err := forwardsConfigPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []PortForward{}, nil
	}
	if err != nil {
		return nil, err
	}
	var forwards []PortForward
	if err := json.Unmarshal(data, &forwards); err != nil {
		return nil, err
	}
	if forwards == nil {
		forwards = []PortForward{}
	}
	return forwards, nil
}

func saveForwards(forwards []PortForward) error {
	path, err := forwardsConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(forwards, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func validatePortForward(f PortForward) (PortForward, error) {
	f.Server = strings.TrimSpace(f.Server)
	f.RemoteHost = strings.TrimSpace(f.RemoteHost)
	if f.RemoteHost == "" {
		f.RemoteHost = "127.0.0.1"
	}
	if f.Server == "" {
		return f, errors.New("server is required")
	}
	// Ports below 1024 need privileges that an app does not have.
	if f.LocalPort < 1024 || f.LocalPort > 65535 {
		return f, errors.New("local port must be between 1024 and 65535")
	}
	if f.RemotePort < 1 || f.RemotePort > 65535 {
		return f, errors.New("remote port must be between 1 and 65535")
	}
	if strings.ContainsAny(f.RemoteHost, " \t/") {
		return f, errors.New("invalid remote host")
	}
	return f, nil
}

// forwardManager runs the forwards that are switched on.
type forwardManager struct {
	mu     sync.Mutex
	active map[string]*activeForward
	// errors keeps why a forward stopped, until it starts again.
	errors map[string]string
	// notifyMu keeps the updates of the Android service in order.
	notifyMu sync.Mutex
	// promptTurn holds one token: the UI shows one passphrase prompt at a time.
	promptTurn chan struct{}
}

func newForwardManager() forwardManager {
	return forwardManager{promptTurn: make(chan struct{}, 1)}
}

type activeForward struct {
	spec     PortForward
	server   SSHServer
	listener net.Listener
	ctx      context.Context
	cancel   context.CancelFunc

	mu         sync.Mutex
	client     *ssh.Client
	connecting *forwardDial
	conns      int
	lastErr    string
}

// forwardDial is a connection attempt that other callers can wait for.
type forwardDial struct {
	done   chan struct{}
	err    error
	prompt bool
	cancel context.CancelFunc
}

// ListPortForwards returns the forwards of a server, or of every server if
// serverName is empty, with their state.
func (a *App) ListPortForwards(serverName string) ([]PortForwardStatus, error) {
	forwardsFileMu.Lock()
	forwards, err := loadForwards()
	forwardsFileMu.Unlock()
	if err != nil {
		return nil, err
	}
	statuses := []PortForwardStatus{}
	for _, f := range forwards {
		if serverName != "" && f.Server != serverName {
			continue
		}
		statuses = append(statuses, a.forwards.status(f))
	}
	sort.Slice(statuses, func(i, j int) bool {
		if statuses[i].Server != statuses[j].Server {
			return statuses[i].Server < statuses[j].Server
		}
		return statuses[i].LocalPort < statuses[j].LocalPort
	})
	return statuses, nil
}

// SavePortForward adds a forward, or replaces the one with the same ID. A
// running forward keeps its old settings until it is started again.
func (a *App) SavePortForward(f PortForward) (PortForward, error) {
	f, err := validatePortForward(f)
	if err != nil {
		return f, err
	}
	forwardsFileMu.Lock()
	defer forwardsFileMu.Unlock()
	forwards, err := loadForwards()
	if err != nil {
		return f, err
	}
	for _, other := range forwards {
		if other.ID != f.ID && other.LocalPort == f.LocalPort {
			return f, fmt.Errorf("local port %d is already used by a forward to %s", f.LocalPort, other.Server)
		}
	}
	if f.ID == "" {
		var id [8]byte
		_, _ = rand.Read(id[:])
		f.ID = hex.EncodeToString(id[:])
		forwards = append(forwards, f)
	} else {
		found := false
		for i := range forwards {
			if forwards[i].ID == f.ID {
				forwards[i] = f
				found = true
			}
		}
		if !found {
			return f, errors.New("forward not found")
		}
	}
	if err := saveForwards(forwards); err != nil {
		return f, err
	}
	emitEvent("forwards:changed", nil)
	return f, nil
}

func (a *App) RemovePortForward(id string) error {
	a.StopPortForward(id)
	forwardsFileMu.Lock()
	defer forwardsFileMu.Unlock()
	forwards, err := loadForwards()
	if err != nil {
		return err
	}
	kept := forwards[:0]
	for _, f := range forwards {
		if f.ID != id {
			kept = append(kept, f)
		}
	}
	if err := saveForwards(kept); err != nil {
		return err
	}
	emitEvent("forwards:changed", nil)
	return nil
}

func findForward(id string) (PortForward, error) {
	forwardsFileMu.Lock()
	forwards, err := loadForwards()
	forwardsFileMu.Unlock()
	if err != nil {
		return PortForward{}, err
	}
	for _, f := range forwards {
		if f.ID == id {
			return f, nil
		}
	}
	return PortForward{}, errors.New("forward not found")
}

// StartPortForward listens on the local port and connects to the server, so
// that a key that needs unlocking asks now, while the app is in front.
func (a *App) StartPortForward(id string) error {
	if !a.IsNativeSSH() {
		return errors.New("port forwarding needs the built-in SSH client")
	}
	spec, err := findForward(id)
	if err != nil {
		return err
	}
	server, err := a.findServer(spec.Server)
	if err != nil {
		return err
	}
	// Taken once, so that a lock during the start cancels it.
	lockCtx := a.sshContext()
	m := &a.forwards
	m.mu.Lock()
	if m.active[id] != nil {
		m.mu.Unlock()
		return nil
	}
	listener, err := net.Listen("tcp", spec.localAddress())
	if err != nil {
		m.mu.Unlock()
		return fmt.Errorf("listen on %s: %w", spec.localAddress(), err)
	}
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	// Not sshContext: an automatic lock leaves forwards running.
	ctx, cancel := context.WithCancel(parent)
	f := &activeForward{spec: spec, server: *server, listener: listener, ctx: ctx, cancel: cancel}
	if m.active == nil {
		m.active = map[string]*activeForward{}
	}
	m.active[id] = f
	delete(m.errors, id)
	m.mu.Unlock()
	a.forwardsChanged()

	if _, err := a.forwardClient(f, lockCtx, true); err != nil {
		a.endForward(f, err)
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	go a.acceptForward(f)
	// Only now, so that the request does not cover a passphrase or biometric
	// prompt for the key.
	requestForwardNotifications()
	return nil
}

func (a *App) StopPortForward(id string) {
	a.forwards.mu.Lock()
	f := a.forwards.active[id]
	a.forwards.mu.Unlock()
	if f != nil {
		a.endForward(f, nil)
	}
}

// endForward stops f unless it has stopped already, and records cause, if any,
// as the reason why.
func (a *App) endForward(f *activeForward, cause error) {
	m := &a.forwards
	id := f.spec.ID
	m.mu.Lock()
	if m.active[id] != f {
		m.mu.Unlock()
		return
	}
	delete(m.active, id)
	if cause != nil && !errors.Is(cause, context.Canceled) {
		if m.errors == nil {
			m.errors = map[string]string{}
		}
		m.errors[id] = cause.Error()
	}
	m.mu.Unlock()
	f.cancel()
	_ = f.listener.Close()
	f.mu.Lock()
	client := f.client
	f.client = nil
	f.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
	log.Printf("forward stopped: %s", f.spec.describe())
	a.forwardsChanged()
}

// stopAllForwards runs when the app is locked by hand or quits.
func (a *App) stopAllForwards() {
	a.forwards.mu.Lock()
	active := make([]*activeForward, 0, len(a.forwards.active))
	for _, f := range a.forwards.active {
		active = append(active, f)
	}
	a.forwards.mu.Unlock()
	for _, f := range active {
		a.endForward(f, nil)
	}
}

func (m *forwardManager) status(spec PortForward) PortForwardStatus {
	m.mu.Lock()
	f := m.active[spec.ID]
	status := PortForwardStatus{PortForward: spec, Error: m.errors[spec.ID]}
	m.mu.Unlock()
	if f == nil {
		return status
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// Show what is running, which may differ from the saved settings.
	status.PortForward = f.spec
	status.Running = true
	status.Connected = f.client != nil
	status.Connecting = f.connecting != nil
	status.Connections = f.conns
	status.Error = f.lastErr
	return status
}

func (m *forwardManager) running() []PortForward {
	m.mu.Lock()
	defer m.mu.Unlock()
	specs := make([]PortForward, 0, len(m.active))
	for _, f := range m.active {
		specs = append(specs, f.spec)
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].LocalPort < specs[j].LocalPort })
	return specs
}

// forwardsChanged tells the UI, and keeps the process alive in the background
// while any forward runs.
func (a *App) forwardsChanged() {
	// Without the lock, a goroutine could report forwards that another one has
	// already reported stopped, and start the service again.
	a.forwards.notifyMu.Lock()
	running := a.forwards.running()
	lines := make([]string, 0, len(running))
	for _, f := range running {
		lines = append(lines, f.describe())
	}
	keepForwardsAlive(len(running), strings.Join(lines, "\n"))
	a.forwards.notifyMu.Unlock()
	emitEvent("forwards:changed", nil)
}

// forwardClient returns the forward's SSH connection, connecting if it has none.
// Only prompt may ask for a passphrase, biometrics or a new host key: in the
// background no one could answer. A lock cancels lockCtx, which the caller takes
// from sshContext once at the start of its operation.
func (a *App) forwardClient(f *activeForward, lockCtx context.Context, prompt bool) (*ssh.Client, error) {
	for {
		f.mu.Lock()
		if f.client != nil {
			client := f.client
			f.mu.Unlock()
			return client, nil
		}
		if pending := f.connecting; pending != nil {
			f.mu.Unlock()
			select {
			case <-lockCtx.Done():
				return nil, lockCtx.Err()
			case <-pending.done:
				// A quiet attempt that failed may still succeed with a prompt.
				if pending.err != nil && !(prompt && !pending.prompt) {
					return nil, pending.err
				}
				continue
			case <-f.ctx.Done():
				return nil, f.ctx.Err()
			}
		}
		dialCtx, cancel := context.WithCancel(f.ctx)
		pending := &forwardDial{done: make(chan struct{}), prompt: prompt, cancel: cancel}
		f.connecting = pending
		f.mu.Unlock()
		a.forwardsChanged()

		client, err := a.dialForward(dialCtx, lockCtx, f.server, prompt)
		f.mu.Lock()
		f.connecting = nil
		// Stopping the forward or forgetting the host cancels dialCtx, under f.mu.
		if err == nil && dialCtx.Err() != nil {
			_ = client.Close()
			client, err = nil, dialCtx.Err()
		}
		cancel()
		if err == nil {
			f.client = client
			f.lastErr = ""
			watchDone := make(chan struct{})
			go keepNativeSSHAlive(client, watchDone)
			go a.watchForwardClient(f, client, watchDone)
		} else if !errors.Is(err, context.Canceled) {
			f.lastErr = err.Error()
		}
		pending.err = err
		f.mu.Unlock()
		close(pending.done)
		a.forwardsChanged()
		return client, err
	}
}

// dialForward opens a connection of the forward's own, which an automatic lock
// leaves open. A lock does cancel a dial that is still going, so that no key it
// unlocks stays in memory after the lock.
func (a *App) dialForward(ctx, lockCtx context.Context, server SSHServer, prompt bool) (*ssh.Client, error) {
	// lock also cancels dials through cancelForwardDials, which, unlike
	// AfterFunc, is done before it forgets the unlocked keys.
	if err := lockCtx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(lockCtx, cancel)
	defer stop()
	if prompt {
		select {
		case a.forwards.promptTurn <- struct{}{}:
			defer func() { <-a.forwards.promptTurn }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return a.nativeSSH.dial(ctx, server, server.Name, prompt)
}

func (a *App) watchForwardClient(f *activeForward, client *ssh.Client, done chan<- struct{}) {
	_ = client.Wait()
	close(done)
	f.mu.Lock()
	if f.client == client {
		f.client = nil
	}
	f.mu.Unlock()
	if f.ctx.Err() == nil {
		log.Printf("forward disconnected: %s", f.spec.describe())
		a.forwardsChanged()
	}
}

func (a *App) acceptForward(f *activeForward) {
	for {
		conn, err := f.listener.Accept()
		if err != nil {
			a.endForward(f, err)
			return
		}
		go a.serveForward(f, conn)
	}
}

func (a *App) serveForward(f *activeForward, local net.Conn) {
	defer local.Close()
	remote, err := a.openForwardChannel(f)
	if err != nil {
		if f.ctx.Err() == nil {
			log.Printf("forward %s: %v", f.spec.describe(), err)
		}
		return
	}
	defer remote.Close()
	stop := context.AfterFunc(f.ctx, func() {
		_ = local.Close()
		_ = remote.Close()
	})
	defer stop()

	f.mu.Lock()
	f.conns++
	f.mu.Unlock()
	a.forwardsChanged()
	defer func() {
		f.mu.Lock()
		f.conns--
		f.mu.Unlock()
		a.forwardsChanged()
	}()

	done := make(chan struct{}, 2)
	go func() { pipeForward(remote, local); done <- struct{}{} }()
	go func() { pipeForward(local, remote); done <- struct{}{} }()
	<-done
	<-done
}

// pipeForward copies until src ends, then ends what dst sends.
func pipeForward(dst, src net.Conn) {
	_, err := io.Copy(dst, src)
	if closer, ok := dst.(interface{ CloseWrite() error }); ok && err == nil {
		_ = closer.CloseWrite()
		return
	}
	_ = dst.Close()
	_ = src.Close()
}

// openForwardChannel connects again once if the SSH connection turns out to be
// dead, for example after the device slept.
func (a *App) openForwardChannel(f *activeForward) (net.Conn, error) {
	for attempt := 0; ; attempt++ {
		client, err := a.forwardClient(f, a.sshContext(), false)
		if err != nil {
			return nil, err
		}
		remote, err := client.Dial("tcp", f.spec.remoteAddress())
		if err == nil {
			return remote, nil
		}
		var rejected *ssh.OpenChannelError
		if errors.As(err, &rejected) || attempt > 0 {
			return nil, fmt.Errorf("%s refused %s: %w", f.server.Name, f.spec.remoteAddress(), err)
		}
		f.mu.Lock()
		if f.client == client {
			f.client = nil
		}
		f.mu.Unlock()
		_ = client.Close()
	}
}

// reconnectForwards runs when the app comes to the front. A connection that
// does not answer is replaced, and one that needs its key unlocked may ask now,
// rather than fail in the background later.
func (a *App) reconnectForwards(timeout time.Duration) {
	lockCtx := a.sshContext()
	a.forwards.mu.Lock()
	active := make([]*activeForward, 0, len(a.forwards.active))
	for _, f := range a.forwards.active {
		active = append(active, f)
	}
	a.forwards.mu.Unlock()
	for _, f := range active {
		go func() {
			f.mu.Lock()
			client := f.client
			f.mu.Unlock()
			if client != nil && !answers(client, timeout) {
				f.mu.Lock()
				if f.client == client {
					f.client = nil
				}
				f.mu.Unlock()
				_ = client.Close()
			}
			if lockCtx.Err() == nil {
				_, _ = a.forwardClient(f, lockCtx, true)
			}
		}()
	}
}

// cancelForwardDials cancels the connection attempts of forwards, but leaves
// their connections: lock calls it.
func (a *App) cancelForwardDials() {
	a.forwards.mu.Lock()
	active := make([]*activeForward, 0, len(a.forwards.active))
	for _, f := range a.forwards.active {
		active = append(active, f)
	}
	a.forwards.mu.Unlock()
	for _, f := range active {
		f.mu.Lock()
		if f.connecting != nil {
			f.connecting.cancel()
		}
		f.mu.Unlock()
	}
}

// forgetForwardHost drops the connections of forwards to a host whose key is no
// longer trusted. The next client connects again, and fails until the user
// trusts a key again.
func (a *App) forgetForwardHost(token string) {
	token = knownHostToken(token)
	a.forwards.mu.Lock()
	active := make([]*activeForward, 0, len(a.forwards.active))
	for _, f := range a.forwards.active {
		if knownHostMatches(token, f.server.sshAddress()) {
			active = append(active, f)
		}
	}
	a.forwards.mu.Unlock()
	for _, f := range active {
		f.mu.Lock()
		client := f.client
		f.client = nil
		if f.connecting != nil {
			// It may have checked the host key already.
			f.connecting.cancel()
		}
		f.mu.Unlock()
		if client != nil {
			_ = client.Close()
		}
	}
}

// removeForwardsOf stops and forgets the forwards of a server that is removed.
func (a *App) removeForwardsOf(server string) error {
	a.forwards.mu.Lock()
	var stopping []*activeForward
	for _, f := range a.forwards.active {
		if f.spec.Server == server {
			stopping = append(stopping, f)
		}
	}
	a.forwards.mu.Unlock()
	for _, f := range stopping {
		a.endForward(f, nil)
	}
	forwardsFileMu.Lock()
	defer forwardsFileMu.Unlock()
	forwards, err := loadForwards()
	if err != nil {
		return err
	}
	kept := forwards[:0]
	for _, f := range forwards {
		if f.Server != server {
			kept = append(kept, f)
		}
	}
	if len(kept) == len(forwards) {
		return nil
	}
	if err := saveForwards(kept); err != nil {
		return err
	}
	emitEvent("forwards:changed", nil)
	return nil
}

func answers(client *ssh.Client, timeout time.Duration) bool {
	alive := make(chan error, 1)
	go func() {
		_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
		alive <- err
	}()
	select {
	case err := <-alive:
		return err == nil
	case <-time.After(timeout):
		return false
	}
}
