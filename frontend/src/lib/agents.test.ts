import { describe, expect, test } from 'bun:test'
import type { Agent } from '../../bindings/tmiix/models'
import type { Tab } from '../types'
import { agentSummary, agentsTitle, resolvePaletteAgentTabId } from './agents'

const agent = (name: string, state: string, window = 1) => ({ session: 's', window, pane: 0, name, state }) as Agent

describe('agents', () => {
  test('puts the most urgent state first', () => {
    const list = [agent('claude', 'working'), agent('codex', 'idle'), agent('agy', 'blocked'), agent('claude', 'working')]
    expect(agentSummary(list)).toEqual([
      { state: 'blocked', count: 1 },
      { state: 'idle', count: 1 },
      { state: 'working', count: 2 },
    ])
    expect(agentSummary([])).toEqual([])
  })

  test('names the panes', () => {
    expect(agentsTitle([agent('claude', 'blocked', 2), agent('codex', 'working')])).toBe(
      'claude in 2.0: needs you\ncodex in 1.0: working',
    )
  })

  test('resolves palette target tab id for switch and new modes', () => {
    const localTab: Tab = { id: 'local-1', kind: 'session', label: 'work', sessionName: 'work' }
    const remoteTab: Tab = { id: 'remote-1', kind: 'remote', label: 'dev:api', serverName: 'dev', sessionName: 'api' }
    const shellTab: Tab = { id: 'shell-1', kind: 'shell', label: 'shell', sessionName: null }

    expect(resolvePaletteAgentTabId({ kind: 'local', name: 'work' }, 'switch', localTab)).toBe('local-1')
    expect(resolvePaletteAgentTabId({ kind: 'local', name: 'other' }, 'switch', localTab)).toBe('')
    expect(resolvePaletteAgentTabId({ kind: 'local', name: 'work' }, 'switch', shellTab)).toBeUndefined()
    expect(resolvePaletteAgentTabId({ kind: 'remote', serverName: 'dev', name: 'api' }, 'switch', remoteTab)).toBe('remote-1')
    expect(resolvePaletteAgentTabId({ kind: 'remote', serverName: 'dev', name: 'other' }, 'switch', remoteTab)).toBe('')
    expect(resolvePaletteAgentTabId({ kind: 'remote', serverName: 'dev', name: 'api' }, 'switch', null)).toBeUndefined()
    expect(resolvePaletteAgentTabId({ kind: 'local', name: 'work' }, 'new', localTab)).toBeUndefined()
  })
})
