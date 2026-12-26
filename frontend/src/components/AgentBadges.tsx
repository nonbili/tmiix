import { useValue } from '@legendapp/state/react'
import { CircleCheck, CircleQuestionMark, LoaderCircle } from 'lucide-react'
import { useState, type PointerEvent } from 'react'
import { createPortal } from 'react-dom'
import type { Agent } from '../../bindings/tmiix/models'
import agyLogo from '../assets/agents/agy.svg'
import claudeLogo from '../assets/agents/claude.svg'
import codexLogo from '../assets/agents/codex.svg'
import { AGENT_STATE_LABELS, agentsTitle, agentSummary, type AgentStateName } from '../lib/agents'
import { agents$ } from '../state/agents'

const ICONS = {
  blocked: { Icon: CircleQuestionMark, className: 'text-term-yellow' },
  idle: { Icon: CircleCheck, className: 'text-term-green' },
  working: { Icon: LoaderCircle, className: 'text-foreground-muted animate-spin [animation-duration:2s] motion-reduce:animate-none' },
}

const PRODUCTS: Record<string, { label: string; logo: string }> = {
  claude: { label: 'Claude Code', logo: claudeLogo },
  codex: { label: 'Codex', logo: codexLogo },
  agy: { label: 'Antigravity', logo: agyLogo },
}

function StateIcon({ state }: { state: AgentStateName }) {
  const { Icon, className } = ICONS[state]
  return <Icon size={12} strokeWidth={2} className={'shrink-0 ' + className} />
}

const POPOVER_WIDTH = 340
const POPOVER_GAP = 6
const ROW_HEIGHT = 26

// In the body, as the tabs and the sidebar would cut it off.
function AgentPopover({ agents, anchor }: { agents: Agent[]; anchor: DOMRect }) {
  const height = agents.length * ROW_HEIGHT + 14
  const below = anchor.bottom + POPOVER_GAP
  const above = anchor.top - POPOVER_GAP - height
  return createPortal(
    <div
      aria-hidden
      className="pointer-events-none fixed z-50 rounded-[6px] border border-border/90 bg-elevated p-1.5 text-xs text-foreground shadow-[0_18px_48px_rgba(0,0,0,0.38)]"
      style={{
        width: POPOVER_WIDTH,
        left: Math.max(8, Math.min(anchor.left, window.innerWidth - POPOVER_WIDTH - 8)),
        top: below + height > window.innerHeight && above > 0 ? above : below,
      }}
    >
      {agents.map((agent) => {
        const product = PRODUCTS[agent.name]
        const state = agent.state as AgentStateName
        return (
          <div key={`${agent.window}.${agent.pane}`} className="flex items-center gap-2 px-1.5" style={{ height: ROW_HEIGHT }}>
            {product && <img src={product.logo} alt="" className="h-3.5 w-3.5 shrink-0" />}
            <span className="truncate">{product?.label ?? agent.name}</span>
            <span className="text-foreground-subtle">{agent.window}.{agent.pane}</span>
            <span className="ml-auto whitespace-nowrap text-[11px] text-foreground-muted">{AGENT_STATE_LABELS[state]}</span>
            <StateIcon state={state} />
          </div>
        )
      })}
    </div>,
    document.body,
  )
}

interface AgentBadgesProps {
  serverName?: string | null // this machine if not set
  sessionName?: string | null
  window?: number
}

// Shows whether the coding agents of a tmux session, or of one window, are
// working or waiting for the user.
export function AgentBadges({ serverName, sessionName, window: windowIndex }: AgentBadgesProps) {
  const all = useValue(agents$)
  const agents = (all[serverName ?? ''] ?? []).filter(
    (agent) => agent.session === sessionName && (windowIndex === undefined || agent.window === windowIndex),
  )
  return agents.length > 0 ? <Badges agents={agents} /> : null
}

// Goes away with the last agent, and so does an open popover.
function Badges({ agents }: { agents: Agent[] }) {
  const [anchor, setAnchor] = useState<DOMRect | null>(null)
  const show = (event: PointerEvent<HTMLElement>) => {
    // A tap has no end of hovering to close it, and a pressed button is a drag.
    if (event.pointerType !== 'touch' && event.buttons === 0) setAnchor(event.currentTarget.getBoundingClientRect())
  }
  const hide = () => setAnchor(null)
  return (
    <span
      role="img"
      aria-label={agentsTitle(agents)}
      // Keeps the tooltip of the tab or row from covering the popover.
      title=""
      className="-my-1 inline-flex shrink-0 items-center gap-1.5 py-1 text-[10px] leading-none"
      onPointerEnter={show}
      onPointerLeave={hide}
      onPointerDown={hide}
    >
      {agentSummary(agents).map(({ state, count }) => (
        <span key={state} className="inline-flex items-center gap-0.5 text-foreground-muted">
          <StateIcon state={state} />
          {count > 1 && count}
        </span>
      ))}
      {anchor && <AgentPopover agents={agents} anchor={anchor} />}
    </span>
  )
}
