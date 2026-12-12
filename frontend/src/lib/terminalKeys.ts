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

interface KeyParts {
  ctrl: boolean
  alt: boolean
  shift: boolean
  base: string
}

// Keys that xterm sends as a letter or a number, which takes modifiers.
const letterKeys: Record<string, string> = { Up: 'A', Down: 'B', Right: 'C', Left: 'D', Home: 'H', End: 'F' }
const functionLetterKeys: Record<string, string> = { F1: 'P', F2: 'Q', F3: 'R', F4: 'S' }
const numberKeys: Record<string, number> = {
  Insert: 2, Delete: 3, PageUp: 5, PageDown: 6, F5: 15, F6: 17, F7: 18, F8: 19, F9: 20, F10: 21, F11: 23, F12: 24,
}
const textKeys: Record<string, string> = { Esc: '\x1b', Tab: '\t', Enter: '\r', Space: ' ', Backspace: '\x7f' }

const namedKeys = [letterKeys, functionLetterKeys, numberKeys, textKeys].flatMap((keys) => Object.keys(keys))

function splitTerminalKey(key: string): KeyParts {
  const [, prefix, base] = /^((?:(?:Ctrl|Alt|Shift)\+)*)([^]*)$/i.exec(key)!
  const modifiers = prefix.toLowerCase()
  return {
    ctrl: modifiers.includes('ctrl+'), alt: modifiers.includes('alt+'), shift: modifiers.includes('shift+'), base,
  }
}

function controlCharacter(text: string): string | undefined {
  if (/^[a-z@\[\\\]\^_]$/i.test(text)) return String.fromCharCode(text.toUpperCase().charCodeAt(0) & 31)
  if (/^[3-7]$/.test(text)) return String.fromCharCode(Number(text) + 24)
  if (text === '8') return '\x7f'
  if (text === '/') return '\x1f'
  if (text === ' ') return '\x00'
  if (text === '?') return '\x7f'
  if (text === '\x7f') return '\x08'
  return undefined
}

// Returns undefined if terminals have no way to send the key with these
// modifiers.
function encodeKey({ ctrl, alt, shift, base }: KeyParts, applicationCursor: boolean): string | undefined {
  const modifier = 1 + (shift ? 1 : 0) + (alt ? 2 : 0) + (ctrl ? 4 : 0)
  if (Object.hasOwn(letterKeys, base)) {
    return modifier > 1 ? `\x1b[1;${modifier}${letterKeys[base]}` : `\x1b${applicationCursor ? 'O' : '['}${letterKeys[base]}`
  }
  if (Object.hasOwn(functionLetterKeys, base)) {
    return modifier > 1 ? `\x1b[1;${modifier}${functionLetterKeys[base]}` : `\x1bO${functionLetterKeys[base]}`
  }
  if (Object.hasOwn(numberKeys, base)) {
    return `\x1b[${numberKeys[base]}${modifier > 1 ? `;${modifier}` : ''}~`
  }
  let text: string | undefined = Object.hasOwn(textKeys, base) ? textKeys[base] : base
  if (shift) {
    if (base !== 'Tab' || ctrl) return undefined
    text = '\x1b[Z'
  }
  if (ctrl) text = controlCharacter(text)
  return text === undefined ? undefined : (alt ? '\x1b' : '') + text
}

// A key is a character or a name, such as "Left". With modifiers of its own,
// such as "Ctrl+D", it ignores the ones the user has turned on.
export function terminalKeySequence(key: string, modifiers: TerminalModifiers, applicationCursor: boolean): string {
  const parts = splitTerminalKey(key)
  if (parts.ctrl || parts.alt || parts.shift) return encodeKey(parts, applicationCursor) ?? ''
  const ctrl = modifiers.ctrl !== 'off'
  return encodeKey({ ...parts, ctrl, alt: modifiers.alt }, applicationCursor) ??
    encodeKey({ ...parts, alt: modifiers.alt }, applicationCursor)!
}

// parseTerminalKey returns the one way to write a key that can be sent, or
// undefined for any other text.
export function parseTerminalKey(key: string): string | undefined {
  const parts = splitTerminalKey(key)
  const { ctrl, alt, shift } = parts
  let base = parts.base === ' ' ? 'Space' : parts.base
  if ([...base].length === 1) {
    if (/[\s\p{C}\p{M}]/u.test(base)) return undefined
    // Terminals do not tell Ctrl+d from Ctrl+D.
    if (ctrl && /^[a-z]$/.test(base)) base = base.toUpperCase()
  } else {
    const name = namedKeys.find((item) => item.toLowerCase() === base.toLowerCase())
    if (!name) return undefined
    base = name
  }
  if (encodeKey({ ...parts, base }, false) === undefined) return undefined
  return (ctrl ? 'Ctrl+' : '') + (alt ? 'Alt+' : '') + (shift ? 'Shift+' : '') + base
}

const keyLabels: Record<string, string> = {
  Up: '↑', Down: '↓', Left: '←', Right: '→', Delete: 'Del', Insert: 'Ins', PageUp: 'PgUp', PageDown: 'PgDn',
}

export function terminalKeyLabel(key: string): string {
  const { ctrl, alt, shift, base } = splitTerminalKey(key)
  const label = Object.hasOwn(keyLabels, base) ? keyLabels[base] : base
  return (alt ? 'Alt+' : '') + (ctrl ? '^' : '') + (shift ? '⇧' : '') + label
}
