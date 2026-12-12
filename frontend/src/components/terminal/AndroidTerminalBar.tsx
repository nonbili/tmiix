import { useEffect, useRef, useState } from 'react'
import { CornerDownLeft, Maximize2, Minimize2 } from 'lucide-react'
import type { TmuxWindow } from '../../../bindings/tmiix/models'
import { toggleTerminalCtrl, type TerminalModifiers } from '../../lib/terminalKeys'
import { useLongPress } from '../../lib/useLongPress'
import { TmuxWindowPicker } from './TmuxWindowPicker'

// The first six fit on a phone and are enough to answer a prompt without the
// keyboard. The others are reached by scrolling. ^D has its own key because
// Claude Code exits only if the second one follows quickly, which is hard to do
// with Ctrl and the keyboard.
const keys = [
  ['Esc', 'Esc'], ['Tab', 'Tab'], ['Up', '↑'], ['Down', '↓'], ['Enter', 'Enter'], ['Ctrl', 'Ctrl'],
  ['Ctrl+D', '^D'], ['Alt', 'Alt'], ['Left', '←'], ['Right', '→'],
  ['|', '|'], ['~', '~'], ['/', '/'], ['-', '-'], ['tmux', 'tmux'],
]

const keyClass = 'relative h-9 min-w-10 flex-1 shrink-0 rounded-md border px-1 font-mono text-[11px] disabled:opacity-50 '
const keyColors = (pressed?: boolean) =>
  pressed ? 'bg-accent-soft text-accent border-accent-muted' : 'bg-elevated text-foreground border-border active:bg-muted'

interface AndroidTerminalBarProps {
  disabled: boolean
  windows: TmuxWindow[]
  onSelectWindow: (id: string) => void
  onToggleZoom: () => void
  tmuxPrefix: string
  modifiers: TerminalModifiers
  setModifiers: (modifiers: TerminalModifiers) => void
  sendKey: (key: string) => void
}

export function AndroidTerminalBar({
  disabled, windows, onSelectWindow, onToggleZoom, tmuxPrefix, modifiers, setModifiers, sendKey,
}: AndroidTerminalBarProps) {
  const active = windows.find((item) => item.active)
  const zoomLabel = active?.zoomed ? 'Show all panes' : 'Show only this pane'
  return (
    <div className="@container shrink-0 select-none border-t border-border bg-surface">
      <div className="flex gap-1 px-1 py-0.5">
        <TmuxWindowPicker windows={windows} onSelect={onSelectWindow} />
        <div
          role="group"
          aria-label="Terminal extra keys"
          className="flex min-w-0 flex-1 touch-pan-x gap-0.5 overflow-x-auto [scrollbar-width:none]"
        >
          {keys.map(([key, label]) => {
            if (key === 'Ctrl') {
              return <CtrlKey key={key} disabled={disabled} modifiers={modifiers} setModifiers={setModifiers} onInterrupt={() => sendKey('Interrupt')} />
            }
            const pressed = key === 'Alt' ? modifiers.alt : undefined
            return (
              <button
                key={key}
                type="button"
                aria-label={key === 'tmux' ? `tmux prefix (${tmuxPrefix})` : key}
                aria-pressed={pressed}
                disabled={disabled}
                className={keyClass + keyColors(pressed)}
                onPointerDown={(event) => event.preventDefault()}
                onClick={() => {
                  if (key === 'Alt') setModifiers({ ...modifiers, alt: !modifiers.alt })
                  else sendKey(key)
                }}
              >
                {key === 'Enter' ? <CornerDownLeft className="mx-auto h-4 w-4" /> : label}
              </button>
            )
          })}
        </div>
        {active && active.panes > 1 && (
          <button
            type="button"
            aria-label={zoomLabel}
            title={zoomLabel}
            className="grid h-9 w-9 shrink-0 place-items-center rounded-md border border-border bg-elevated text-foreground"
            onPointerDown={(event) => event.preventDefault()}
            onClick={onToggleZoom}
          >
            {active.zoomed ? <Minimize2 className="h-4 w-4" /> : <Maximize2 className="h-4 w-4" />}
          </button>
        )}
      </div>
    </div>
  )
}

function CtrlKey({ disabled, modifiers, setModifiers, onInterrupt }: {
  disabled: boolean
  modifiers: TerminalModifiers
  setModifiers: (modifiers: TerminalModifiers) => void
  onInterrupt: () => void
}) {
  const lastTap = useRef<number | undefined>(undefined)
  const [interrupted, setInterrupted] = useState(false)
  useEffect(() => {
    if (!interrupted) return
    const timer = window.setTimeout(() => setInterrupted(false), 700)
    return () => window.clearTimeout(timer)
  }, [interrupted])
  const press = useLongPress(() => {
    const now = performance.now()
    const doubleTap = lastTap.current !== undefined && now - lastTap.current < 400
    setModifiers({ ...modifiers, ctrl: toggleTerminalCtrl(modifiers.ctrl, doubleTap) })
    lastTap.current = now
  }, () => {
    if (disabled) return
    setInterrupted(true)
    onInterrupt()
  })
  const locked = modifiers.ctrl === 'locked'
  const pressed = modifiers.ctrl !== 'off'
  return (
    <button
      type="button"
      aria-label={locked ? 'Ctrl locked' : 'Ctrl, double-tap to lock, long press for Ctrl+C'}
      aria-pressed={pressed}
      disabled={disabled}
      className={keyClass + keyColors(pressed || interrupted)}
      {...press}
    >
      {interrupted ? '^C' : 'Ctrl'}
      {locked && <span aria-hidden className="absolute top-0.5 right-0.5 h-1.5 w-1.5 rounded-full bg-accent" />}
    </button>
  )
}
