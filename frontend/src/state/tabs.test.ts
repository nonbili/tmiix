import { afterEach, beforeEach, describe, expect, it } from 'bun:test'
import { AttachRemoteSession, DetectTabSession, KillRemoteSession, KillSession, WriteTab } from '../../bindings/tmiix/app'
import {
  canOpenTmuxHere,
  closeTab,
  getTabs,
  handleTabClosedFromBackend,
  handleTabReadyFromBackend,
  killRemoteSession,
  killSession,
  lockTabs,
  openLocalShell,
  openRemoteShell,
  openTmuxHere,
  pauseReconnects,
  reconnectTab,
  resumeReconnects,
  tabs$,
  updateTabLabel,
} from './tabs'
import { clearAllRemoteSessions, refreshRemoteSessions, sessions$ } from './sessions'
import { sidebar$ } from './sidebar'
import { sshKeys$ } from './sshKeys'
import { closeAskpassPrompt, resolveConfirm, showAskpassPrompt, ui$ } from './ui'

const detectTabSession = DetectTabSession as unknown as ReturnType<typeof import('bun:test').mock>
const attachRemoteSession = AttachRemoteSession as unknown as ReturnType<typeof import('bun:test').mock>
const writeTab = WriteTab as unknown as ReturnType<typeof import('bun:test').mock>

async function createLocalShellTab() {
  await openLocalShell()
  const tab = getTabs().at(-1)
  if (!tab) throw new Error('expected a tab to be created')
  return tab
}

// Drain pending microtasks and the (mocked, zero-delay) macrotask timers used
// by tabs.ts's retry loop and openTmuxHere's post-write check.
async function flush() {
  for (let i = 0; i < 5; i++) {
    await new Promise((resolve) => setTimeout(resolve, 0))
  }
}

beforeEach(() => {
  tabs$.items.set([])
  tabs$.activeTabId.set(null)
  detectTabSession.mockReset()
  detectTabSession.mockImplementation(async () => '')
  attachRemoteSession.mockReset()
  attachRemoteSession.mockImplementation(async () => {})
  writeTab.mockReset()
  writeTab.mockImplementation(async () => {})
})

afterEach(() => {
  for (const tab of getTabs()) closeTab(tab.id)
})

describe('updateTabLabel session detection', () => {
  it('promotes a local shell tab to a session tab when a tmux client is detected', async () => {
    const tab = await createLocalShellTab()
    detectTabSession.mockImplementation(async (tabId: string) => (tabId === tab.id ? 'mx' : ''))

    updateTabLabel(tab.id, 'mx')
    await flush()

    const updated = getTabs().find((t) => t.id === tab.id)
    expect(updated?.kind).toBe('session')
    expect(updated?.sessionName).toBe('mx')
  })

  // Without this, "Kill session" is unavailable on an ssh tab where the user
  // started tmux by hand, since the tab never learns it holds a session.
  it('promotes a remote shell tab to a remote session tab', async () => {
    await openRemoteShell('box')
    const tab = getTabs().at(-1)
    if (!tab) throw new Error('expected a tab to be created')
    detectTabSession.mockImplementation(async (tabId: string) => (tabId === tab.id ? 'hibi' : ''))

    updateTabLabel(tab.id, 'hibi')
    await flush()

    const updated = getTabs().find((t) => t.id === tab.id)
    expect(updated?.kind).toBe('remote')
    expect(updated?.serverName).toBe('box')
    expect(updated?.sessionName).toBe('hibi')
  })

  it('leaves the tab as a shell when no tmux session is attached', async () => {
    const tab = await createLocalShellTab()
    detectTabSession.mockImplementation(async () => '')

    updateTabLabel(tab.id, 'just-a-directory-name')
    await flush()

    const updated = getTabs().find((t) => t.id === tab.id)
    expect(updated?.kind).toBe('shell')
    expect(updated?.sessionName).toBeNull()
  })

  it('does not attempt detection once a tab is already a session tab', async () => {
    const tab = await createLocalShellTab()
    detectTabSession.mockImplementation(async () => 'mx')
    updateTabLabel(tab.id, 'mx')
    await flush()
    expect(getTabs().find((t) => t.id === tab.id)?.kind).toBe('session')

    detectTabSession.mockClear()
    updateTabLabel(tab.id, 'mx-renamed')
    await flush()

    expect(detectTabSession).not.toHaveBeenCalled()
  })
})

describe('openTmuxHere', () => {
  it('marks the tab as tmuxStarted and promotes it once a session is detected', async () => {
    const tab = await createLocalShellTab()
    expect(canOpenTmuxHere(tab)).toBe(true)
    detectTabSession.mockImplementation(async (tabId: string) => (tabId === tab.id ? 'my-project' : ''))

    await openTmuxHere(tab.id)
    await flush()

    expect(writeTab).toHaveBeenCalledWith(tab.id, expect.any(String))
    const updated = getTabs().find((t) => t.id === tab.id)
    expect(updated?.tmuxStarted).toBe(true)
    expect(updated?.kind).toBe('session')
    expect(updated?.sessionName).toBe('my-project')
  })

  it('is a no-op for a tab that already has tmux running', async () => {
    const tab = await createLocalShellTab()
    tabs$.items.set((current) => current.map((t) => (t.id === tab.id ? { ...t, tmuxStarted: true } : t)))

    await openTmuxHere(tab.id)

    expect(writeTab).not.toHaveBeenCalled()
  })
})

describe('manual reconnect', () => {
  it('reattaches to the same tmux session after automatic retries run out', async () => {
    tabs$.items.set([
      {
        id: 'remote-1',
        kind: 'remote',
        label: 'box:work',
        serverName: 'box',
        sessionName: 'work',
        color: null,
      },
    ])

    handleTabClosedFromBackend('remote-1', false)
    for (let attempt = 1; attempt <= 5; attempt++) {
      await flush()
      expect(attachRemoteSession).toHaveBeenCalledTimes(attempt)
      expect(getTabs()[0]).toMatchObject({ status: 'reconnecting', reconnectAttempt: attempt })
      handleTabClosedFromBackend('remote-1', attempt === 1)
    }
    expect(getTabs()[0].status).toBe('disconnected')

    reconnectTab('remote-1')
    reconnectTab('remote-1')
    await flush()
    expect(attachRemoteSession).toHaveBeenCalledTimes(6)
    expect(attachRemoteSession).toHaveBeenLastCalledWith('remote-1', 'box', 'work', false)
    expect(getTabs()[0]).toMatchObject({ status: 'reconnecting', reconnectAttempt: 1 })

    handleTabReadyFromBackend('remote-1')
    expect(getTabs()[0].status).toBe('connected')
    expect(getTabs()[0].reconnectAttempt).toBeUndefined()
  })
})

describe('in the background', () => {
  const tab = (id: string) => ({ id, kind: 'remote' as const, label: id, serverName: 'box', sessionName: id, color: null })

  it('waits to reconnect, and then starts over without a delay', async () => {
    tabs$.items.set([tab('a'), tab('b'), tab('c')])
    tabs$.activeTabId.set('b')
    handleTabClosedFromBackend('a', false) // waits for its timer
    pauseReconnects()
    handleTabClosedFromBackend('b', false)
    await flush()
    expect(attachRemoteSession).not.toHaveBeenCalled()
    expect(getTabs().map((item) => item.status)).toEqual(['reconnecting', 'reconnecting', undefined])

    resumeReconnects()
    await flush()
    expect(attachRemoteSession.mock.calls).toEqual([['a', 'box', 'a', false], ['b', 'box', 'b', true]])
    expect(getTabs()[0]).toMatchObject({ status: 'reconnecting', reconnectAttempt: 1 })
  })

  it('replaces an attempt that is stuck, and retries tabs that gave up', async () => {
    tabs$.items.set([tab('stuck'), tab('failed')])
    attachRemoteSession.mockImplementation(() => new Promise(() => {}))
    handleTabClosedFromBackend('stuck', false)
    for (let attempt = 0; attempt <= 5; attempt++) {
      handleTabClosedFromBackend('failed', false)
      await flush()
    }
    expect(getTabs().map((item) => item.status)).toEqual(['reconnecting', 'disconnected'])
    attachRemoteSession.mockClear()

    pauseReconnects()
    resumeReconnects()
    await flush()
    expect(attachRemoteSession.mock.calls.map(([id]) => id).sort()).toEqual(['failed', 'stuck'])

    // An attempt that asks for the passphrase is not stuck, and a tab that gave
    // up has none.
    for (let attempt = 0; attempt < 5; attempt++) {
      handleTabClosedFromBackend('failed', false)
      await flush()
    }
    expect(getTabs()[1].status).toBe('disconnected')
    attachRemoteSession.mockClear()
    showAskpassPrompt('id', 'Passphrase')
    pauseReconnects()
    resumeReconnects()
    await flush()
    closeAskpassPrompt()
    sshKeys$.unlocking.set(1) // biometrics
    resumeReconnects()
    await flush()
    sshKeys$.unlocking.set(0)
    expect(attachRemoteSession.mock.calls.map(([id]) => id)).toEqual(['failed'])
    attachRemoteSession.mockImplementation(async () => {})
  })
})

describe('locking', () => {
  const remoteTab = (id: string, sessionName: string) => ({
    id,
    kind: 'remote' as const,
    label: 'secret title',
    serverName: 'box',
    sessionName,
  })

  it('replaces remote tabs and reconnects them all after one unlock', async () => {
    sessions$.remote.set({})
    tabs$.items.set([remoteTab('a', 'work'), remoteTab('b', 'play')])
    tabs$.activeTabId.set('b')

    lockTabs()

    const [work, play] = getTabs()
    expect([work.id, play.id]).not.toContain('a')
    expect([work.id, play.id]).not.toContain('b')
    expect(tabs$.activeTabId.peek()).toBe(play.id)
    expect(play).toMatchObject({ label: 'box:play', status: 'disconnected', locked: true })
    await flush()
    expect(attachRemoteSession).not.toHaveBeenCalled()

    reconnectTab(play.id)
    await flush()
    expect(attachRemoteSession).toHaveBeenCalledTimes(1)
    handleTabReadyFromBackend(play.id)
    await flush()
    expect(attachRemoteSession).toHaveBeenCalledWith(work.id, 'box', 'work', expect.any(Boolean))
    expect(sessions$.remote.peek()).toHaveProperty('box')
    expect(sidebar$.servers.box.state.peek()).toBe('loaded')
  })

  it('restores the session list when an unlock succeeds after running out of retries', async () => {
    clearAllRemoteSessions()
    sidebar$.servers.set({})
    tabs$.items.set([remoteTab('a', 'work')])
    lockTabs()
    const { id } = getTabs()[0]
    attachRemoteSession.mockImplementation(async () => {
      throw new Error('server unreachable')
    })
    reconnectTab(id)
    for (let i = 0; i < 5; i++) await flush()
    expect(getTabs()[0].status).toBe('disconnected')

    attachRemoteSession.mockImplementation(async () => {})
    reconnectTab(id)
    await flush()
    handleTabReadyFromBackend(id)
    await flush()

    expect(sessions$.remote.peek()).toHaveProperty('box')
  })

  it('leaves a disconnected server alone after an ordinary reconnect', async () => {
    sessions$.remote.set({})
    tabs$.items.set([{ ...remoteTab('a', 'work'), status: 'disconnected' as const }])

    reconnectTab('a')
    await flush()
    handleTabReadyFromBackend('a')
    await flush()

    expect(getTabs()[0].status).toBe('connected')
    expect(sessions$.remote.peek()).not.toHaveProperty('box')
  })

  it('drops a session list that was requested before the lock', async () => {
    const request = refreshRemoteSessions('box')
    clearAllRemoteSessions()

    await expect(request).rejects.toThrow()
    expect(sessions$.remote.peek()).toEqual({})
  })

  it('does not prompt again after the passphrase is cancelled', async () => {
    tabs$.items.set([remoteTab('a', 'work')])
    lockTabs()
    attachRemoteSession.mockImplementation(async () => {
      throw new Error('connect SSH to box:22: SSH passphrase cancelled')
    })

    reconnectTab(getTabs()[0].id)
    await flush()

    expect(attachRemoteSession).toHaveBeenCalledTimes(1)
    expect(getTabs()[0]).toMatchObject({ status: 'disconnected', locked: true })
  })
})

describe('kill session confirmation', () => {
  const cases = [
    { name: 'local', mock: KillSession, kill: () => killSession('work'), args: ['work'] },
    { name: 'remote', mock: KillRemoteSession, kill: () => killRemoteSession('box', 'work'), args: ['box', 'work'] },
  ]

  for (const { name, mock, kill, args } of cases) {
    const backend = mock as unknown as ReturnType<typeof import('bun:test').mock>

    it(`keeps a ${name} session when cancelled`, async () => {
      backend.mockClear()
      const request = kill()
      expect(ui$.confirm.open.peek()).toBe(true)
      resolveConfirm(false)
      await request
      expect(backend).not.toHaveBeenCalled()
    })

    it(`kills a ${name} session once confirmed`, async () => {
      backend.mockClear()
      const request = kill()
      expect(backend).not.toHaveBeenCalled()
      resolveConfirm(true)
      await request
      expect(backend.mock.calls).toEqual([args])
    })
  }
})
