import { beforeEach, describe, expect, mock, test } from 'bun:test'
import * as appBindings from '../../bindings/tmiix/app'
import type { Agent } from '../../bindings/tmiix/models'
import { forgetTabInput, writeTab } from '../lib/tabInput'
import { agents$, focusAgentPane } from './agents'
import { sessions$ } from './sessions'
import { tabs$ } from './tabs'

const selectTmuxPaneMock = appBindings.SelectTmuxPane as ReturnType<typeof mock>
const listAgentsMock = appBindings.ListAgents as ReturnType<typeof mock>
const attachSessionMock = appBindings.AttachSession as ReturnType<typeof mock>
const writeTabMock = appBindings.WriteTab as ReturnType<typeof mock>

const sampleAgent = (overrides: Partial<Agent> = {}): Agent =>
  ({
    session: 'work',
    sessionId: '$0',
    window: 1,
    windowId: '@1',
    pane: 2,
    paneId: '%3',
    name: 'claude',
    state: 'blocked',
    ...overrides,
  }) as Agent

beforeEach(() => {
  selectTmuxPaneMock.mockReset()
  selectTmuxPaneMock.mockImplementation(async () => {})
  listAgentsMock.mockReset()
  listAgentsMock.mockImplementation(async () => [])
  attachSessionMock.mockReset()
  attachSessionMock.mockImplementation(async () => {})
  writeTabMock.mockReset()
  writeTabMock.mockImplementation(async () => {})
  forgetTabInput('remote-1')
  forgetTabInput('local-1')
  forgetTabInput('local-2')
  forgetTabInput('tab-a')
  forgetTabInput('tab-b')
  agents$.set({})
  sessions$.remote.set({})
  tabs$.items.set([])
  tabs$.activeTabId.set(null)
})

describe('focusAgentPane', () => {
  test('selects the tmux pane with the existing tab ID and runs openSession', async () => {
    tabs$.items.set([{ id: 'remote-1', kind: 'remote', label: 'dev:work', serverName: 'dev', sessionName: 'work' }])
    const openSession = mock(async () => {})
    await focusAgentPane('dev', sampleAgent(), openSession)

    expect(selectTmuxPaneMock).toHaveBeenCalledWith('dev', 'remote-1', '$0', '@1', '%3')
    expect(openSession).toHaveBeenCalledTimes(1)
  })

  test('selects the tmux pane with an explicit tab ID', async () => {
    tabs$.items.set([
      { id: 'local-1', kind: 'session', label: 'work', sessionName: 'work' },
      { id: 'local-2', kind: 'session', label: 'work', sessionName: 'work' },
    ])
    const openSession = mock(async () => {})
    await focusAgentPane('', sampleAgent(), openSession, 'local-2')

    expect(selectTmuxPaneMock).toHaveBeenCalledWith('', 'local-2', '$0', '@1', '%3')
    expect(openSession).toHaveBeenCalledTimes(1)
  })

  test('awaits pane selection before attaching when opening a new tab', async () => {
    const order: string[] = []
    selectTmuxPaneMock.mockImplementationOnce(async () => {
      await Promise.resolve()
      order.push('select')
    })
    attachSessionMock.mockImplementationOnce(async () => {
      order.push('attach')
    })

    await focusAgentPane(undefined, sampleAgent())

    expect(selectTmuxPaneMock).toHaveBeenCalledWith('', '', '$0', '@1', '%3')
    expect(order).toEqual(['select', 'attach'])
  })

  test('holds typed input until pane selection finishes and drops it on failure', async () => {
    tabs$.items.set([{ id: 'local-1', kind: 'session', label: 'work', sessionName: 'work' }])
    let finishSelect!: () => void
    let failSelect!: (err: Error) => void
    selectTmuxPaneMock
      .mockImplementationOnce(
        () =>
          new Promise<void>((resolve) => {
            finishSelect = resolve
          }),
      )
      .mockImplementationOnce(
        () =>
          new Promise<void>((_resolve, reject) => {
            failSelect = reject
          }),
      )

    const jump = focusAgentPane('', sampleAgent(), () => {})
    writeTab('local-1', '1\r')
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(writeTabMock).not.toHaveBeenCalled()

    finishSelect()
    await jump
    expect(writeTabMock).toHaveBeenCalledWith('local-1', '1\r')

    writeTabMock.mockClear()
    const origError = console.error
    console.error = mock(() => {})
    try {
      const failedJump = focusAgentPane('', sampleAgent(), () => {})
      writeTab('local-1', 'y\r')
      await new Promise((resolve) => setTimeout(resolve, 0))
      failSelect(new Error('pane gone'))
      await failedJump
      expect(writeTabMock).not.toHaveBeenCalled()
    } finally {
      console.error = origError
    }
  })

  test('queues consecutive jumps to the same tab in order', async () => {
    tabs$.items.set([{ id: 'local-1', kind: 'session', label: 'work', sessionName: 'work' }])
    const events: string[] = []
    let releaseFirst!: () => void
    selectTmuxPaneMock
      .mockImplementationOnce(
        () =>
          new Promise<void>((resolve) => {
            events.push('start-1')
            releaseFirst = () => {
              events.push('end-1')
              resolve()
            }
          }),
      )
      .mockImplementationOnce(async () => {
        events.push('start-2')
        events.push('end-2')
      })

    const first = focusAgentPane('', sampleAgent({ paneId: '%1' }), () => {})
    const second = focusAgentPane('', sampleAgent({ paneId: '%2' }), () => {})
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(events).toEqual(['start-1'])

    releaseFirst()
    await Promise.all([first, second])
    expect(events).toEqual(['start-1', 'end-1', 'start-2', 'end-2'])
  })

  test('blocks input to the old tab while selecting a pane in an unattached session', async () => {
    tabs$.items.set([{ id: 'tab-a', kind: 'session', label: 'a', sessionName: 'a' }])
    tabs$.activeTabId.set('tab-a')
    let finishSelect!: () => void
    selectTmuxPaneMock.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          finishSelect = resolve
        }),
    )

    const jump = focusAgentPane('', sampleAgent({ session: 'other' }), () => {})
    writeTab('tab-a', '1\r')
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(writeTabMock).not.toHaveBeenCalled()

    finishSelect()
    await jump
    expect(writeTabMock).not.toHaveBeenCalled()
  })

  test('releases the old tab hold immediately when the user switches away and returns', async () => {
    tabs$.items.set([
      { id: 'tab-a', kind: 'session', label: 'a', sessionName: 'a' },
      { id: 'tab-b', kind: 'session', label: 'b', sessionName: 'b' },
    ])
    tabs$.activeTabId.set('tab-a')
    let finishSelect!: () => void
    selectTmuxPaneMock.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          finishSelect = resolve
        }),
    )

    const openSession = mock(async () => {})
    const jump = focusAgentPane('', sampleAgent({ session: 'other' }), openSession)
    await new Promise((resolve) => setTimeout(resolve, 0))

    tabs$.activeTabId.set('tab-b')
    tabs$.activeTabId.set('tab-a')
    writeTab('tab-a', 'ls\r')
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(writeTabMock).toHaveBeenCalledWith('tab-a', 'ls\r')

    finishSelect()
    await jump
    expect(openSession).not.toHaveBeenCalled()
  })

  test('lets the latest jump win when clicking two different unattached sessions', async () => {
    tabs$.items.set([{ id: 'tab-a', kind: 'session', label: 'a', sessionName: 'a' }])
    tabs$.activeTabId.set('tab-a')
    let finishFirst!: () => void
    let finishSecond!: () => void
    selectTmuxPaneMock
      .mockImplementationOnce(
        () =>
          new Promise<void>((resolve) => {
            finishFirst = resolve
          }),
      )
      .mockImplementationOnce(
        () =>
          new Promise<void>((resolve) => {
            finishSecond = resolve
          }),
      )
    const openFirst = mock(async () => {})
    const openSecond = mock(async () => {})

    const first = focusAgentPane('', sampleAgent({ session: 'first' }), openFirst)
    await new Promise((resolve) => setTimeout(resolve, 0))
    const second = focusAgentPane('', sampleAgent({ session: 'second' }), openSecond)
    await new Promise((resolve) => setTimeout(resolve, 0))

    finishFirst()
    await first
    expect(openFirst).not.toHaveBeenCalled()

    finishSecond()
    await second
    expect(openSecond).toHaveBeenCalledTimes(1)
  })

  test('skips delayed attach if active tab changed during selection', async () => {
    tabs$.items.set([
      { id: 'tab-a', kind: 'session', label: 'a', sessionName: 'a' },
      { id: 'tab-b', kind: 'session', label: 'b', sessionName: 'b' },
    ])
    tabs$.activeTabId.set('tab-a')
    selectTmuxPaneMock.mockImplementationOnce(async () => {
      tabs$.activeTabId.set('tab-b')
    })
    const openSession = mock(async () => {})

    await focusAgentPane('', sampleAgent({ session: 'other' }), openSession)

    expect(openSession).not.toHaveBeenCalled()
  })

  test('logs, refreshes agents, and skips opening an unattached session when selection fails', async () => {
    const origError = console.error
    const errorMock = mock(() => {})
    console.error = errorMock
    try {
      selectTmuxPaneMock.mockImplementationOnce(async () => {
        throw new Error('pane gone')
      })
      const openSession = mock(async () => {})
      await focusAgentPane('', sampleAgent(), openSession)

      expect(openSession).not.toHaveBeenCalled()
      expect(errorMock).toHaveBeenCalledTimes(1)
      expect(listAgentsMock).toHaveBeenCalledWith('')
    } finally {
      console.error = origError
    }
  })
})
