import { useRef } from 'react'
import { toggleTerminalCtrl, type TerminalModifiers } from '../../lib/terminalKeys'

const keys = [
  ['Esc', 'Esc'], ['Tab', 'Tab'], ['Ctrl', 'Ctrl'], ['Alt', 'Alt'],
  ['Left', '←'], ['Down', '↓'], ['Up', '↑'], ['Right', '→'],
  ['|', '|'], ['~', '~'], ['/', '/'], ['-', '-'], ['tmux', 'tmux'],
]

interface AndroidTerminalKeysProps {
  disabled: boolean
  modifiers: TerminalModifiers
  setModifiers: (modifiers: TerminalModifiers) => void
  sendKey: (key: string) => void
}

export function AndroidTerminalKeys({ disabled, modifiers, setModifiers, sendKey }: AndroidTerminalKeysProps) {
  const lastCtrlTap = useRef<number | undefined>(undefined)

  return (
    <div
      role="group"
      aria-label="Terminal extra keys"
      className="flex shrink-0 gap-0.5 bg-surface border-t border-border px-1 py-0.5 select-none"
    >
      {keys.map(([key, label]) => {
        const pressed = key === 'Ctrl' ? modifiers.ctrl !== 'off' : key === 'Alt' ? modifiers.alt : undefined
        const locked = key === 'Ctrl' && modifiers.ctrl === 'locked'
        const width = key === 'tmux' ? 'flex-[1.5]' : key === 'Ctrl' || key === 'Alt' ? 'flex-[1.2]' : 'flex-1'
        return (
          <button
            key={key}
            type="button"
            aria-label={key === 'tmux' ? 'tmux prefix (Ctrl+B)' : key === 'Ctrl' ? (locked ? 'Ctrl locked' : 'Ctrl, double-tap to lock') : key}
            aria-pressed={pressed}
            disabled={disabled}
            className={'relative min-w-0 h-9 rounded-md border text-[11px] font-mono disabled:opacity-50 ' + width + ' ' +
              (pressed ? 'bg-accent-soft text-accent border-accent-muted' : 'bg-elevated text-foreground border-border')}
            onPointerDown={(event) => event.preventDefault()}
            onClick={() => {
              if (key === 'Ctrl') {
                const now = performance.now()
                const doubleTap = lastCtrlTap.current !== undefined && now - lastCtrlTap.current < 400
                setModifiers({ ...modifiers, ctrl: toggleTerminalCtrl(modifiers.ctrl, doubleTap) })
                lastCtrlTap.current = now
              } else if (key === 'Alt') {
                setModifiers({ ...modifiers, alt: !modifiers.alt })
              } else {
                sendKey(key)
              }
            }}
          >
            {label}
            {locked && <span aria-hidden className="absolute top-0.5 right-0.5 w-1.5 h-1.5 rounded-full bg-accent" />}
          </button>
        )
      })}
    </div>
  )
}
