package main

import (
	"net"
	"slices"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

const agentPollInterval = 3 * time.Second

// loginState is what a login without a prompt could use. If more is there after
// it failed, it is worth another try.
type loginState struct {
	// unlocks is the count of forwardManager.
	unlocks int
	// agentSocket is the SSH agent that the server uses, if any, and agentKeys
	// are the keys in it.
	agentSocket string
	agentKeys   []string
}

func (a *App) loginState(server SSHServer) loginState {
	state := loginState{unlocks: a.forwards.unlockCount(), agentSocket: sshAgentSocket()}
	if tunneler, ok := a.remoteTransport().(forwardTunneler); ok {
		state.agentSocket = tunneler.agentSocket(server)
	}
	state.agentKeys = sshAgentKeys(state.agentSocket)
	return state
}

func (m *forwardManager) unlockCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.unlocks
}

// waitForLogin lets a forward start once an SSH key is unlocked. m.mu must be held.
func (a *App) waitForLogin(id string, state loginState) {
	m := &a.forwards
	if m.waiting == nil {
		m.waiting = map[string]loginState{}
	}
	m.waiting[id] = state
	if !m.watchingAgent {
		m.watchingAgent = true
		go a.watchAgent()
	}
}

func (s loginState) hasNewKey(keys []string) bool {
	return slices.ContainsFunc(keys, func(key string) bool { return !slices.Contains(s.agentKeys, key) })
}

// sshAgentKeys lists the fingerprints of the keys in the agent. There are none
// while the agent is locked.
func sshAgentKeys(sock string) []string {
	if sock == "" {
		return nil
	}
	conn, err := net.DialTimeout("unix", sock, time.Second)
	if err != nil {
		return nil
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	keys, err := agent.NewClient(conn).List()
	if err != nil {
		return nil
	}
	fingerprints := make([]string, 0, len(keys))
	for _, key := range keys {
		fingerprints = append(fingerprints, ssh.FingerprintSHA256(key))
	}
	return fingerprints
}

// watchAgent runs while forwards wait for a key, and starts them when their agent
// gets one: the user may unlock it outside the app.
func (a *App) watchAgent() {
	m := &a.forwards
	for {
		time.Sleep(m.agentPoll)
		m.mu.Lock()
		if len(m.waiting) == 0 {
			m.watchingAgent = false
			m.mu.Unlock()
			return
		}
		keys := map[string][]string{}
		for _, state := range m.waiting {
			keys[state.agentSocket] = nil
		}
		m.mu.Unlock()

		for sock := range keys {
			keys[sock] = sshAgentKeys(sock)
		}
		retry := map[string]bool{}
		m.mu.Lock()
		for id, state := range m.waiting {
			if current := keys[state.agentSocket]; state.hasNewKey(current) {
				retry[id] = true
				// One try for each new key.
				state.agentKeys = current
				m.waiting[id] = state
			}
		}
		m.mu.Unlock()
		if len(retry) > 0 {
			a.startForwardsQuietly(forwardStart{retry: true, waiting: true}, func(f PortForward) bool { return retry[f.ID] })
		}
	}
}
