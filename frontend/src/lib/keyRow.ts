import { parseTerminalKey } from './terminalKeys'

export interface KeyRow {
  keys: string[]
  // In pixels.
  height: number
  gap: number
  // Shows all keys in as many rows as they need, instead of one that scrolls.
  wrap: boolean
}

export const KEY_HEIGHT = { min: 28, max: 56 }
export const KEY_GAP = { min: 0, max: 10 }

// The first six fit on a phone and are enough to answer a prompt without the
// keyboard. The others are reached by scrolling. ^D has its own key because
// Claude Code exits only if the second one follows quickly, which is hard to do
// with Ctrl and the keyboard.
export const DEFAULT_KEY_ROW: KeyRow = {
  keys: [
    'Esc', 'Tab', 'Up', 'Down', 'Enter', 'Ctrl', 'Ctrl+D', 'Alt', 'Left', 'Right', '|', '~', '/', '-', 'tmux',
  ],
  height: 36,
  gap: 4,
  wrap: false,
}

// Offered in the editor, where any other key can be typed.
export const SUGGESTED_KEYS = [
  ...DEFAULT_KEY_ROW.keys,
  'Shift+Tab', 'Ctrl+C', 'Ctrl+R', 'Ctrl+Z', 'Ctrl+L', 'Home', 'End', 'PageUp', 'PageDown', 'Delete', 'Backspace',
]

const clamp = (value: number, { min, max }: { min: number; max: number }) => Math.min(max, Math.max(min, Math.round(value)))

// The width and the text follow the height.
export function keyMetrics(height: number): { minWidth: number; fontSize: number } {
  return { minWidth: Math.round(height * 1.1), fontSize: clamp(height * 0.3, { min: 10, max: 15 }) }
}

// Modifiers for the next key, and the tmux prefix, are not keys a terminal knows.
const SPECIAL_KEYS = ['Ctrl', 'Alt', 'tmux']

export function parseRowKey(key: string): string | undefined {
  return SPECIAL_KEYS.find((item) => item.toLowerCase() === key.toLowerCase()) ?? parseTerminalKey(key)
}

// parseKeyRow makes a usable row of what was stored, perhaps by another version.
export function parseKeyRow(stored: unknown): KeyRow {
  const { keys, height, gap, wrap } = (stored && typeof stored === 'object' ? stored : {}) as Record<keyof KeyRow, unknown>
  const known = (Array.isArray(keys) ? keys : []).flatMap((key) => {
    const parsed = typeof key === 'string' ? parseRowKey(key) : undefined
    return parsed === undefined ? [] : [parsed]
  })
  return {
    keys: known.length > 0 ? [...new Set(known)] : DEFAULT_KEY_ROW.keys,
    height: typeof height === 'number' ? clamp(height, KEY_HEIGHT) : DEFAULT_KEY_ROW.height,
    gap: typeof gap === 'number' ? clamp(gap, KEY_GAP) : DEFAULT_KEY_ROW.gap,
    wrap: typeof wrap === 'boolean' ? wrap : DEFAULT_KEY_ROW.wrap,
  }
}

// Leaves out what is not changed, so that it follows the defaults of later
// versions. Returns null if nothing is.
export function customizedKeyRow(row: KeyRow): Partial<KeyRow> | null {
  const changed = Object.entries(row).filter(
    ([name, value]) => JSON.stringify(value) !== JSON.stringify(DEFAULT_KEY_ROW[name as keyof KeyRow]),
  )
  return changed.length > 0 ? Object.fromEntries(changed) : null
}
