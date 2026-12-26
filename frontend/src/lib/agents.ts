import type { Agent } from '../../bindings/tmiix/models'

export type AgentStateName = 'blocked' | 'idle' | 'working'

// The most urgent first.
const STATES: AgentStateName[] = ['blocked', 'idle', 'working']

export const AGENT_STATE_LABELS: Record<AgentStateName, string> = {
  blocked: 'needs you',
  idle: 'waiting for a prompt',
  working: 'working',
}

export function agentSummary(agents: Agent[]) {
  return STATES.map((state) => ({ state, count: agents.filter((agent) => agent.state === state).length })).filter(
    (item) => item.count > 0,
  )
}

export function agentsTitle(agents: Agent[]) {
  return agents.map((agent) => `${agent.name} in ${agent.window}.${agent.pane}: ${AGENT_STATE_LABELS[agent.state as AgentStateName]}`).join('\n')
}
