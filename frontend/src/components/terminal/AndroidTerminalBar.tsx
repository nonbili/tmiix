import { useEffect, useRef, useState } from 'react'
import { useValue } from '@legendapp/state/react'
import { Maximize2, Minimize2 } from 'lucide-react'
import type { TmuxWindow } from '../../../bindings/tmiix/models'
import { toggleTerminalCtrl, type TerminalModifiers } from '../../lib/terminalKeys'
import { useLongPress } from '../../lib/useLongPress'
import { keyRow$ } from '../../state/keyRow'
import { keyBarClasses, keyClass, keyRowStyle } from './keyRowLayout'
import { TerminalKeyLabel } from './TerminalKeyLabel'
import { TmuxWindowPicker } from './TmuxWindowPicker'

const keyColors = (pressed?: boolean) =>
  pressed ? 'bg-accent-soft text-accent border-accent-muted' : 'bg-elevated text-foreground border-border active:bg-muted'

interface AndroidTerminalBarProps {
  active: boolean
  disabled: boolean
  windows: TmuxWindow[]
  serverName?: string | null
  sessionName?: string | null
  onSelectWindow: (id: string) => void
  onToggleZoom: () => void
  tmuxPrefix: string
  modifiers: TerminalModifiers
  setModifiers: (modifiers: TerminalModifiers) => void
  sendKey: (key: string) => void
}

export function AndroidTerminalBar({
  active: inView, disabled, windows, serverName, sessionName, onSelectWindow, onToggleZoom, tmuxPrefix, modifiers, setModifiers, sendKey,
}: AndroidTerminalBarProps) {
  const row = useValue(keyRow$.row)
  const classes = keyBarClasses(row)
  const active = windows.find((item) => item.active)
  const zoomLabel = active?.zoomed ? 'Show all panes' : 'Show only this pane'
  return (
    <div
      className="@container shrink-0 select-none border-t border-border bg-surface"
      style={keyRowStyle(row)}
      data-key-bar
    >
      <div className={'px-1 py-0.5 ' + classes.bar}>
        <TmuxWindowPicker inView={inView} wrap={row.wrap} disabled={disabled} windows={windows} serverName={serverName} sessionName={sessionName} onSelect={onSelectWindow} />
        <div
          role="group"
          aria-label="Terminal extra keys"
          className={classes.keys}
        >
          {row.keys.map((key) => {
            if (key === 'Ctrl') {
              return <CtrlKey key={key} className={keyClass(row, key)} disabled={disabled} modifiers={modifiers} setModifiers={setModifiers} onInterrupt={() => sendKey('Ctrl+C')} />
            }
            const pressed = key === 'Alt' ? modifiers.alt : undefined
            return (
              <button
                key={key}
                type="button"
                aria-label={key === 'tmux' ? `tmux prefix (${tmuxPrefix})` : key}
                aria-pressed={pressed}
                disabled={disabled}
                className={keyClass(row, key) + 'disabled:opacity-50 ' + keyColors(pressed)}
                onPointerDown={(event) => event.preventDefault()}
                onClick={() => {
                  if (key === 'Alt') setModifiers({ ...modifiers, alt: !modifiers.alt })
                  else sendKey(key)
                }}
              >
                <TerminalKeyLabel name={key} />
              </button>
            )
          })}
        </div>
        {active && active.panes > 1 && (
          <button
            type="button"
            aria-label={zoomLabel}
            title={zoomLabel}
            disabled={disabled}
            className={'grid h-(--key-height) shrink-0 place-items-center rounded-md border border-border bg-elevated text-foreground disabled:opacity-50 ' + (row.wrap ? '@3xl:w-9' : 'w-9')}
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

function CtrlKey({ className, disabled, modifiers, setModifiers, onInterrupt }: {
  className: string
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
      className={className + 'disabled:opacity-50 ' + keyColors(pressed || interrupted)}
      {...press}
    >
      {interrupted ? '^C' : 'Ctrl'}
      {locked && <span aria-hidden className="absolute top-0.5 right-0.5 h-1.5 w-1.5 rounded-full bg-accent" />}
    </button>
  )
}
