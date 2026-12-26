import { describe, expect, test } from 'bun:test'
import type { Agent } from '../../bindings/tmiix/models'
import { agentSummary, agentsTitle } from './agents'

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
})
