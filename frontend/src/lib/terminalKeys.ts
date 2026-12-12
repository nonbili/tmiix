export type CtrlMode = 'off' | 'once' | 'locked'

export interface TerminalModifiers {
  ctrl: CtrlMode
  alt: boolean
}

export const defaultTerminalModifiers: TerminalModifiers = { ctrl: 'off', alt: false }

export function toggleTerminalCtrl(mode: CtrlMode, doubleTap: boolean): CtrlMode {
  if (mode === 'once' && doubleTap) return 'locked'
  return mode === 'off' ? 'once' : 'off'
}

export function consumeTerminalModifiers({ ctrl }: TerminalModifiers): TerminalModifiers {
  return { ctrl: ctrl === 'locked' ? 'locked' : 'off', alt: false }
}

const arrows: Record<string, string> = { Up: 'A', Down: 'B', Right: 'C', Left: 'D' }

export function terminalKeySequence(key: string, modifiers: TerminalModifiers, applicationCursor: boolean): string {
  if (key === 'Interrupt') return '\x03'
  if (key === 'Ctrl+D') return '\x04'
  const ctrl = modifiers.ctrl !== 'off'
  const { alt } = modifiers
  if (Object.hasOwn(arrows, key)) {
    const arrow = arrows[key]
    if (ctrl || alt) return '\x1b[1;' + (1 + (ctrl ? 4 : 0) + (alt ? 2 : 0)) + arrow
    return '\x1b' + (applicationCursor ? 'O' : '[') + arrow
  }

  let text = key === 'Esc' ? '\x1b' : key === 'Tab' ? '\t' : key === 'Enter' ? '\r' : key
  if (ctrl && /^[a-z@\[\\\]\^_]$/i.test(text)) {
    text = String.fromCharCode(text.toUpperCase().charCodeAt(0) & 31)
  } else if (ctrl && text === ' ') {
    text = '\x00'
  } else if (ctrl && text === '?') {
    text = '\x7f'
  }
  return alt ? '\x1b' + text : text
}
