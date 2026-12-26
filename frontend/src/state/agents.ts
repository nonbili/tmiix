import { observable } from '@legendapp/state'
import { ListAgents, SelectTmuxPane } from '../../bindings/tmiix/app'
import type { Agent } from '../../bindings/tmiix/models'
import { isMobile } from '../lib/platform'
import { holdTabInput } from '../lib/tabInput'
import { remoteSessionsEpoch, sessions$ } from './sessions'
import { sshKeys$ } from './sshKeys'
import { attachRemote, attachSession, getActiveTab, getTabs, tabs$ } from './tabs'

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

function sessionTabId(serverName: string, sessionName: string) {
  const tab = getTabs().find((item) =>
    serverName
      ? item.kind === 'remote' && item.serverName === serverName && item.sessionName === sessionName
      : item.kind === 'session' && item.sessionName === sessionName,
  )
  return tab?.id ?? ''
}

const selectQueue = new Map<string, Promise<void>>()
let jumpSeq = 0
let releasePendingOldHold: (() => void) | null = null

function enqueueSelect(key: string, work: () => Promise<void>) {
  const prev = selectQueue.get(key) ?? Promise.resolve()
  const next = prev.then(work, work)
  const settled = next.finally(() => {
    if (selectQueue.get(key) === settled) selectQueue.delete(key)
  })
  selectQueue.set(key, settled)
  return settled
}

export async function focusAgentPane(
  serverName: string | null | undefined,
  agent: Agent,
  openSession?: () => void | Promise<void>,
  explicitTabId?: string,
) {
  const seq = ++jumpSeq
  releasePendingOldHold?.()
  const server = serverName ?? ''
  const tabId = explicitTabId !== undefined ? explicitTabId : sessionTabId(server, agent.session)
  const select = async () => {
    if (!agent.sessionId || !agent.windowId || !agent.paneId) return true
    try {
      await SelectTmuxPane(server, tabId, agent.sessionId, agent.windowId, agent.paneId)
      return true
    } catch (error) {
      console.error('select tmux pane failed', error)
      void refreshAgents(server)
      return false
    }
  }
  const open = () =>
    openSession
      ? Promise.resolve(openSession())
      : serverName
        ? attachRemote(serverName, agent.session)
        : attachSession(agent.session)

  const queueKey = `${server}:${agent.sessionId || agent.session}`

  // When opening a new terminal, select the target window/pane first so the
  // new tmux attach sizes that window for the client. Hold input on the
  // currently active tab during the wait, releasing immediately if the user
  // switches tabs or starts another jump.
  if (!tabId) {
    const expectedActiveTabId = getActiveTab()?.id ?? null
    let abandoned = false
    let released = false
    const heldOld = expectedActiveTabId ? holdTabInput(expectedActiveTabId) : null
    const stopWatching = expectedActiveTabId
      ? tabs$.activeTabId.onChange(({ value }) => {
          if (value !== expectedActiveTabId) {
            abandoned = true
            releaseHold()
          }
        })
      : null
    const releaseHold = () => {
      if (released) return
      released = true
      if (releasePendingOldHold === releaseHold) releasePendingOldHold = null
      stopWatching?.()
      heldOld?.release(false)
    }
    releasePendingOldHold = releaseHold

    let shouldOpen = false
    await enqueueSelect(queueKey, async () => {
      if (abandoned || seq !== jumpSeq || (getActiveTab()?.id ?? null) !== expectedActiveTabId) {
        releaseHold()
        return
      }
      let ok = false
      try {
        ok = await select()
      } finally {
        releaseHold()
      }
      shouldOpen = ok && !abandoned && seq === jumpSeq && (getActiveTab()?.id ?? null) === expectedActiveTabId
    })
    if (shouldOpen) await open()
    return
  }

  // Hold input typed into this tab until tmux has switched to the agent pane,
  // so keys meant for the agent cannot go to the previously active pane.
  const held = holdTabInput(tabId)
  const opened = open()
  const selected = enqueueSelect(queueKey, async () => {
    let ok = false
    try {
      await held.ready()
      ok = await select()
    } finally {
      await held.release(ok)
    }
  })
  await Promise.all([selected, opened])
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
