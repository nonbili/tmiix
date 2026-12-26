import { observable } from '@legendapp/state'
import { ListAgents } from '../../bindings/tmiix/app'
import type { Agent } from '../../bindings/tmiix/models'
import { isMobile } from '../lib/platform'
import { remoteSessionsEpoch, sessions$ } from './sessions'
import { sshKeys$ } from './sshKeys'

// By server name, and '' for this machine.
export const agents$ = observable({} as Record<string, Agent[]>)

const POLL_MS = 3000
// The system's ssh connects anew for each command.
const OPENSSH_POLL_MS = 15000

const running = new Set<string>()
const lastRun = new Map<string, number>()

export async function refreshAgents(serverName: string) {
  if (running.has(serverName)) return
  running.add(serverName)
  const epoch = remoteSessionsEpoch()
  try {
    const list = await ListAgents(serverName)
    // The app was locked or the server disconnected meanwhile.
    if (serverName && (epoch !== remoteSessionsEpoch() || !(serverName in sessions$.remote.peek()))) return
    if (JSON.stringify(list) !== JSON.stringify(agents$.peek()[serverName] ?? [])) {
      agents$.set((current) => ({ ...current, [serverName]: list }))
    }
  } catch {
    // An old state would be misleading.
    dropAgents((name) => name !== serverName)
  } finally {
    running.delete(serverName)
  }
}

function dropAgents(keep: (serverName: string) => boolean) {
  const current = agents$.peek()
  if (Object.keys(current).every(keep)) return
  agents$.set(Object.fromEntries(Object.entries(current).filter(([name]) => keep(name))))
}

function poll() {
  const remote = sessions$.remote.peek()
  dropAgents((name) => name === '' || name in remote)
  if (document.visibilityState !== 'visible') return
  const now = Date.now()
  const names = isMobile() ? Object.keys(remote) : ['', ...Object.keys(remote)]
  for (const name of names) {
    const interval = name && !sshKeys$.enabled.peek() ? OPENSSH_POLL_MS : POLL_MS
    // Timers can fire a little early.
    if (now - (lastRun.get(name) ?? 0) < interval - 500) continue
    lastRun.set(name, now)
    void refreshAgents(name)
  }
}

// Goes on without the focus, as the user may be waiting for an agent while
// working in another window.
export function startAgentPolling() {
  poll()
  const timer = window.setInterval(poll, POLL_MS)
  document.addEventListener('visibilitychange', poll)
  return () => {
    window.clearInterval(timer)
    document.removeEventListener('visibilitychange', poll)
  }
}
