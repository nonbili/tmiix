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
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

// PortForward forwards a local TCP port through a server's SSH connection, like
// ssh -L 127.0.0.1:LocalPort:RemoteHost:RemotePort.
type PortForward struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	Server     string `json:"server"`
	LocalPort  int    `json:"localPort"`
	RemoteHost string `json:"remoteHost"`
	RemotePort int    `json:"remotePort"`
	// AutoStart starts the forward when the desktop app opens.
	AutoStart bool `json:"autoStart,omitempty"`
}

type PortForwardStatus struct {
	PortForward
	// Running means the local port is listening.
	Running bool `json:"running"`
	// Connected means the forward has a live SSH connection. A running forward
	// without one connects again for its next client.
	Connected bool `json:"connected"`
	// Connecting means an attempt to connect is under way.
	Connecting bool `json:"connecting"`
	// Retrying means the forward connects again by itself, without a client.
	Retrying    bool   `json:"retrying"`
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
	return writeFileAtomic(path, data, 0o644)
}

func validatePortForward(f PortForward) (PortForward, error) {
	f.Name = strings.TrimSpace(f.Name)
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
	// waiting holds the forwards that could not log in without a prompt, when
	// the app opened or after they lost their connection. They start once an SSH
	// key is unlocked.
	waiting map[string]loginState
	// watchingAgent is set while watchAgent runs.
	watchingAgent bool
	agentPoll     time.Duration
	// stopping has a channel for each forward that was switched off but may
	// still hold its local port. It closes when the port is free.
	stopping map[string]chan struct{}
	// stops counts the calls of stopAllForwards, which also end the automatic
	// starts that are under way.
	stops int
	// stopRequests counts the calls of StopPortForward for each forward: it also
	// cancels a start that still waits for the previous one to end.
	stopRequests map[string]int
	// unlocks counts how often an SSH key was unlocked.
	unlocks int
	// notifyMu keeps the updates of the Android service in order.
	notifyMu sync.Mutex
	// promptTurn holds one token: the native client shows one passphrase prompt
	// at a time.
	promptTurn chan struct{}
}

func newForwardManager() forwardManager {
	return forwardManager{promptTurn: make(chan struct{}, 1), agentPoll: agentPollInterval}
}

// forwardTunneler is a transport whose SSH client forwards ports by itself. The
// native client does not: acceptForward and serveForward do it.
type forwardTunneler interface {
	// openTunnel returns once the local port is listening.
	openTunnel(ctx context.Context, server SSHServer, spec PortForward, prompt bool) (forwardTunnel, error)
	// agentSocket returns the SSH agent that the client uses for a server.
	agentSocket(server SSHServer) string
}

type forwardTunnel interface {
	Done() <-chan struct{}
	// Err says why the tunnel ended.
	Err() error
	Close()
}

// errTunnelRejected marks failures that a retry cannot fix. Repeated logins that
// the server denies could also get the user banned.
var errTunnelRejected = errors.New("SSH login failed")

// loginRejectedError makes an error of the native client an errTunnelRejected
// without changing its text.
type loginRejectedError struct{ error }

func (e *loginRejectedError) Unwrap() error        { return e.error }
func (e *loginRejectedError) Is(target error) bool { return target == errTunnelRejected }

func localPortError(spec PortForward, err error) error {
	if errors.Is(err, syscall.EADDRINUSE) {
		return &sshUserError{fmt.Sprintf("Local port %d is already in use on this device.", spec.LocalPort), err}
	}
	return fmt.Errorf("listen on %s: %w", spec.localAddress(), err)
}

const (
	tunnelRetryMin = time.Second
	tunnelRetryMax = 30 * time.Second
	// A tunnel that lasted this long worked, so its loss starts with a short
	// delay again.
	tunnelStable = 30 * time.Second
)

type activeForward struct {
	spec     PortForward
	server   SSHServer
	listener net.Listener
	// tunneler is nil with the native client.
	tunneler forwardTunneler
	ctx      context.Context
	cancel   context.CancelFunc

	mu         sync.Mutex
	client     *ssh.Client
	tunnel     forwardTunnel
	connecting *forwardDial
	conns      int
	lastErr    string
	// unproven is set until the first login, if the forward may be on without it.
	unproven bool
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
// running forward keeps its old address until it is started again.
func (a *App) SavePortForward(f PortForward) (PortForward, error) {
	f, err := validatePortForward(f)
	if err != nil {
		return f, err
	}
	f, previous, err := storeForward(f)
	if err != nil {
		return f, err
	}
	m := &a.forwards
	m.mu.Lock()
	if previous.Server != f.Server {
		delete(m.waiting, f.ID)
	}
	_, waiting := m.waiting[f.ID]
	// Without auto start it should not start when a key is unlocked either.
	if waiting && previous.AutoStart && !f.AutoStart {
		delete(m.waiting, f.ID)
		delete(m.errors, f.ID)
	}
	// An error such as a port in use is about the old address.
	if !waiting && previous.describe() != f.describe() {
		delete(m.errors, f.ID)
	}
	m.mu.Unlock()
	emitEvent("forwards:changed", nil)
	return f, nil
}

// storeForward also returns the settings that it replaces.
func storeForward(f PortForward) (stored, previous PortForward, err error) {
	forwardsFileMu.Lock()
	defer forwardsFileMu.Unlock()
	forwards, err := loadForwards()
	if err != nil {
		return f, previous, err
	}
	for _, other := range forwards {
		if other.ID != f.ID && other.LocalPort == f.LocalPort {
			return f, previous, fmt.Errorf("local port %d is already used by a forward to %s", f.LocalPort, other.Server)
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
				previous = forwards[i]
				forwards[i] = f
				found = true
			}
		}
		if !found {
			return f, previous, errors.New("forward not found")
		}
	}
	if err := saveForwards(forwards); err != nil {
		return f, previous, err
	}
	return f, previous, nil
}

func (a *App) RemovePortForward(id string) error {
	return a.removeForwards(func(f PortForward) bool { return f.ID == id })
}

// removeForwards forgets forwards before it stops them, so that a start that is
// under way cannot bring one back.
func (a *App) removeForwards(match func(PortForward) bool) error {
	removed, err := deleteForwards(match)
	if err != nil {
		return err
	}
	for _, f := range removed {
		a.StopPortForward(f.ID)
	}
	if len(removed) > 0 {
		emitEvent("forwards:changed", nil)
	}
	return nil
}

func deleteForwards(match func(PortForward) bool) ([]PortForward, error) {
	forwardsFileMu.Lock()
	defer forwardsFileMu.Unlock()
	forwards, err := loadForwards()
	if err != nil {
		return nil, err
	}
	kept, removed := []PortForward{}, []PortForward{}
	for _, f := range forwards {
		if match(f) {
			removed = append(removed, f)
		} else {
			kept = append(kept, f)
		}
	}
	if len(removed) == 0 {
		return nil, nil
	}
	return removed, saveForwards(kept)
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
	return a.startForward(id, forwardStart{prompt: true})
}

// RestartPortForward makes a running forward use its saved settings. It does
// nothing if the forward is off.
func (a *App) RestartPortForward(id string) error {
	a.forwards.mu.Lock()
	f := a.forwards.active[id]
	// From before the old tunnel ends, as the user may stop the forward meanwhile.
	stops, stopRequests := a.forwards.stops, a.forwards.stopRequests[id]
	a.forwards.mu.Unlock()
	if f == nil {
		return nil
	}
	a.endForward(f, nil)
	return a.startForward(id, forwardStart{prompt: true, retry: true, stops: &stops, stopRequests: &stopRequests})
}

type forwardStart struct {
	// prompt allows questions to the user.
	prompt bool
	// retry keeps the forward on if the server cannot be reached.
	retry bool
	// auto is set if the app opened, and waiting if an SSH key was unlocked.
	// The forward must still be meant to start then.
	auto, waiting bool
	// stops, if set, is the count of stopAllForwards that the start belongs to.
	stops *int
	// stopRequests is the same for StopPortForward.
	stopRequests *int
	// login, if set, is the state before this start: if it cannot log in, it
	// waits for more.
	login *loginState
	// rejected, if set, is how the login failed for another forward of the
	// server. This one is not tried, but waits like it.
	rejected error
}

func (a *App) startForward(id string, start forwardStart) error {
	tunneler, _ := a.remoteTransport().(forwardTunneler)
	// Taken once, so that a lock during the start cancels it.
	lockCtx := a.sshContext()
	m := &a.forwards
	m.mu.Lock()
	stopRequests, stops := m.stopRequests[id], m.stops
	if start.stops != nil {
		stops = *start.stops
	}
	if start.stopRequests != nil {
		stopRequests = *start.stopRequests
	}
	for stopping := m.stopping[id]; stopping != nil; stopping = m.stopping[id] {
		m.mu.Unlock()
		<-stopping
		m.mu.Lock()
	}
	waitingLogin, isWaiting := m.waiting[id]
	if m.stopRequests[id] != stopRequests || m.stops != stops || start.waiting && !isWaiting {
		m.mu.Unlock()
		return nil
	}
	// Read with the lock held: a change of the settings comes either before this
	// or finds the forward active.
	spec, err := findForward(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if start.auto && !spec.AutoStart {
		m.mu.Unlock()
		return nil
	}
	if m.active[id] != nil {
		m.mu.Unlock()
		return nil
	}
	server, err := a.findServer(spec.Server)
	if err == nil {
		err = start.rejected
	}
	if err != nil {
		a.failForward(id, err, start.login)
		m.mu.Unlock()
		a.forwardsChanged()
		return err
	}
	listener, err := net.Listen("tcp", spec.localAddress())
	if err != nil {
		err = localPortError(spec, err)
		a.failForward(id, err, start.login)
		m.mu.Unlock()
		a.forwardsChanged()
		return err
	}
	if tunneler != nil {
		// That was only a check: ssh listens itself.
		_ = listener.Close()
	}
	parent := a.ctx
	if parent == nil {
		parent = context.Background()
	}
	// Not sshContext: an automatic lock leaves forwards running.
	ctx, cancel := context.WithCancel(parent)
	f := &activeForward{spec: spec, server: *server, listener: listener, tunneler: tunneler, unproven: start.retry, ctx: ctx, cancel: cancel}
	if m.active == nil {
		m.active = map[string]*activeForward{}
	}
	m.active[id] = f
	delete(m.errors, id)
	delete(m.waiting, id)
	m.mu.Unlock()
	a.forwardsChanged()

	if tunneler != nil {
		err = a.connectTunnel(f, lockCtx, start.prompt)
	} else {
		_, err = a.forwardClient(f, lockCtx, start.prompt)
	}
	retry := start.retry && !errors.Is(err, errTunnelRejected) && !errors.Is(err, errPassphraseCancelled) && !errors.Is(err, context.Canceled)
	if err != nil && !retry {
		a.endForwardAndWait(f, err, start.login)
		m.mu.Lock()
		// A failed or cancelled start by hand does not end the wait. Stop does.
		if isWaiting && m.active[id] == nil && m.stopRequests[id] == stopRequests && m.stops == stops {
			if _, ok := m.waiting[id]; !ok {
				a.waitForLogin(id, waitingLogin)
			}
		}
		m.mu.Unlock()
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	if tunneler != nil {
		go a.keepTunnel(f)
	} else {
		go a.acceptForward(f)
	}
	// Only now, so that the request does not cover a passphrase or biometric
	// prompt for the key.
	requestForwardNotifications()
	return nil
}

func (a *App) StopPortForward(id string) {
	a.forwards.mu.Lock()
	f := a.forwards.active[id]
	delete(a.forwards.waiting, id)
	if a.forwards.stopRequests == nil {
		a.forwards.stopRequests = map[string]int{}
	}
	a.forwards.stopRequests[id]++
	a.forwards.mu.Unlock()
	if f != nil {
		a.endForward(f, nil)
	}
}

// startAutoForwards starts the forwards that are set to start by themselves.
func (a *App) startAutoForwards() {
	a.startForwardsQuietly(forwardStart{retry: true, auto: true}, func(f PortForward) bool { return f.AutoStart })
}

// startWaitingForwards runs when an SSH key is unlocked.
func (a *App) startWaitingForwards() {
	a.forwards.mu.Lock()
	a.forwards.unlocks++
	a.forwards.mu.Unlock()
	a.retryWaitingForwards("")
}

// retryWaitingForwards starts the waiting forwards of a server, or of every
// server if the name is empty.
func (a *App) retryWaitingForwards(server string) {
	a.forwards.mu.Lock()
	waiting := maps.Clone(a.forwards.waiting)
	a.forwards.mu.Unlock()
	if len(waiting) == 0 {
		return
	}
	a.startForwardsQuietly(forwardStart{retry: true, waiting: true}, func(f PortForward) bool {
		_, ok := waiting[f.ID]
		return ok && (server == "" || f.Server == server)
	})
}

// rejectForward ends a forward that could not log in without a prompt, until an
// SSH key is unlocked. login is the state from before: a key that was unlocked
// since may have come too late for it.
func (a *App) rejectForward(f *activeForward, cause error, login loginState) {
	a.endForwardAndWait(f, cause, &login)
	if a.forwards.unlockCount() != login.unlocks {
		a.retryWaitingForwards(f.spec.Server)
	}
}

func (a *App) startForwardsQuietly(start forwardStart, want func(PortForward) bool) {
	a.forwards.mu.Lock()
	stops := a.forwards.stops
	a.forwards.mu.Unlock()
	start.stops = &stops
	forwardsFileMu.Lock()
	forwards, err := loadForwards()
	forwardsFileMu.Unlock()
	if err != nil {
		log.Printf("forwards: cannot start automatically: %v", err)
		return
	}
	byServer := map[string][]PortForward{}
	for _, f := range forwards {
		if want(f) {
			byServer[f.Server] = append(byServer[f.Server], f)
		}
	}
	// One at a time per server: sshd drops logins when many start at once.
	for server, forwards := range byServer {
		start := start
		go func() {
			var login loginState
			// Without the server, startForward reports the error.
			if server, err := a.findServer(server); err == nil {
				login = a.loginState(*server)
			}
			start.login = &login
			var rejected error
			for _, f := range forwards {
				start.rejected = rejected
				err := a.startForward(f.ID, start)
				if err != nil {
					log.Printf("forward %s: start without a prompt: %v", f.describe(), err)
				}
				if errors.Is(err, errTunnelRejected) {
					// The others would be denied too, and could get the user banned.
					rejected = err
				}
			}
			if rejected != nil && a.forwards.unlockCount() != login.unlocks {
				a.retryWaitingForwards(server)
			}
		}()
	}
}

// failForward records why a forward is not running, and lets it wait for an SSH
// key if login is set. forwards.mu must be held.
func (a *App) failForward(id string, cause error, login *loginState) {
	m := &a.forwards
	if m.errors == nil {
		m.errors = map[string]string{}
	}
	m.errors[id] = cause.Error()
	if login == nil || !errors.Is(cause, errTunnelRejected) {
		return
	}
	a.waitForLogin(id, *login)
	m.errors[id] = "Could not log in without asking. Press Start, or unlock the SSH key of this server. " + cause.Error()
}

// endForward stops f unless it has stopped already, and records cause, if any,
// as the reason why.
func (a *App) endForward(f *activeForward, cause error) {
	a.endForwardAndWait(f, cause, nil)
}

// endForwardAndWait also lets the forward start again once an SSH key is
// unlocked, if login is set and cause is a login that failed.
func (a *App) endForwardAndWait(f *activeForward, cause error, login *loginState) {
	m := &a.forwards
	id := f.spec.ID
	m.mu.Lock()
	if m.active[id] != f {
		m.mu.Unlock()
		return
	}
	delete(m.active, id)
	if cause != nil && !errors.Is(cause, context.Canceled) {
		a.failForward(id, cause, login)
	}
	if m.stopping == nil {
		m.stopping = map[string]chan struct{}{}
	}
	stopped := make(chan struct{})
	m.stopping[id] = stopped
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.stopping, id)
		m.mu.Unlock()
		close(stopped)
	}()
	f.cancel()
	_ = f.listener.Close()
	f.mu.Lock()
	client := f.client
	f.client = nil
	tunnel := f.tunnel
	f.tunnel = nil
	pending := f.connecting
	f.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
	if tunnel != nil {
		tunnel.Close()
	}
	if f.tunneler != nil && pending != nil {
		// Its ssh may hold the local port already.
		<-pending.done
	}
	log.Printf("forward stopped: %s", f.spec.describe())
	a.forwardsChanged()
}

// stopAllForwards runs when the app is locked by hand or quits.
func (a *App) stopAllForwards() {
	a.forwards.mu.Lock()
	a.forwards.stops++
	for id := range a.forwards.waiting {
		// Its message says that it starts later.
		delete(a.forwards.errors, id)
	}
	a.forwards.waiting = nil
	stopping := slices.Collect(maps.Values(a.forwards.stopping))
	active := make([]*activeForward, 0, len(a.forwards.active))
	for _, f := range a.forwards.active {
		active = append(active, f)
	}
	a.forwards.mu.Unlock()
	var wg sync.WaitGroup
	for _, f := range active {
		wg.Go(func() { a.endForward(f, nil) })
	}
	wg.Wait()
	for _, stopped := range stopping {
		<-stopped
	}
	a.forwardsChanged()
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
	status.Name, status.AutoStart = spec.Name, spec.AutoStart
	status.Running = true
	status.Connected = f.client != nil || f.tunnel != nil
	status.Connecting = f.connecting != nil
	status.Retrying = f.tunneler != nil && !status.Connected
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
			f.unproven = false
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

// connectTunnel opens the forward's tunnel. prompt and lockCtx are as for
// forwardClient.
func (a *App) connectTunnel(f *activeForward, lockCtx context.Context, prompt bool) error {
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	stop := context.AfterFunc(lockCtx, cancel)
	defer stop()
	pending := &forwardDial{done: make(chan struct{}), prompt: prompt, cancel: cancel}
	defer close(pending.done)
	f.mu.Lock()
	f.connecting = pending
	f.mu.Unlock()
	a.forwardsChanged()

	tunnel, err := f.tunneler.openTunnel(ctx, f.server, f.spec, prompt)
	f.mu.Lock()
	// Stopping the forward cancels ctx before it looks for a tunnel to close, or
	// for an attempt to wait for.
	if err == nil && ctx.Err() != nil {
		f.mu.Unlock()
		tunnel.Close()
		f.mu.Lock()
		err = ctx.Err()
	}
	f.connecting = nil
	if err == nil {
		f.tunnel = tunnel
		f.lastErr = ""
	} else if !errors.Is(err, context.Canceled) {
		f.lastErr = err.Error()
	}
	f.mu.Unlock()
	a.forwardsChanged()
	return err
}

// keepTunnel opens the tunnel again when it ends, for example after the
// computer slept, until the forward is stopped.
func (a *App) keepTunnel(f *activeForward) {
	delay := tunnelRetryMin
	connectedAt := time.Now()
	for {
		f.mu.Lock()
		tunnel := f.tunnel
		f.mu.Unlock()
		// An automatic forward may start without a tunnel.
		if tunnel != nil {
			select {
			case <-f.ctx.Done():
				return
			case <-tunnel.Done():
			}
			f.mu.Lock()
			if f.ctx.Err() != nil {
				f.mu.Unlock()
				return
			}
			f.tunnel = nil
			f.lastErr = tunnel.Err().Error()
			f.mu.Unlock()
			log.Printf("forward disconnected: %s", f.spec.describe())
			a.forwardsChanged()
			if time.Since(connectedAt) >= tunnelStable {
				delay = tunnelRetryMin
			}
		}

		for {
			select {
			case <-f.ctx.Done():
				return
			case <-time.After(delay):
			}
			// It also grows after a success: a server that accepts the login and
			// then hangs up must not see one every second.
			delay = min(delay*2, tunnelRetryMax)
			login := a.loginState(f.server)
			err := a.connectTunnel(f, a.sshContext(), false)
			if err == nil {
				connectedAt = time.Now()
				break
			}
			if errors.Is(err, errTunnelRejected) {
				a.rejectForward(f, err, login)
				return
			}
		}
	}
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
	f.mu.Lock()
	unproven := f.unproven
	f.mu.Unlock()
	var login loginState
	if unproven {
		// Only then, as it asks the SSH agent, which may be slow.
		login = a.loginState(f.server)
	}
	remote, err := a.openForwardChannel(f)
	if err != nil {
		if f.ctx.Err() == nil {
			log.Printf("forward %s: %v", f.spec.describe(), err)
		}
		// Another client must not cause another denied login.
		f.mu.Lock()
		unproven = unproven && f.unproven
		f.mu.Unlock()
		if unproven && errors.Is(err, errTunnelRejected) {
			a.rejectForward(f, err, login)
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
	return a.removeForwards(func(f PortForward) bool { return f.Server == server })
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
