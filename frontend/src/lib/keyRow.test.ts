import { describe, expect, it } from 'bun:test'
import { customizedKeyRow, DEFAULT_KEY_ROW, parseKeyRow, parseRowKey, SUGGESTED_KEYS } from './keyRow'

describe('key row', () => {
  it('falls back to the defaults for anything unusable', () => {
    for (const stored of [null, 'x', 1, [], {}, { keys: 'Esc' }, { keys: [] }, { keys: ['nope', 5] }, { height: '40', gap: null, wrap: 1 }]) {
      expect(parseKeyRow(stored)).toEqual(DEFAULT_KEY_ROW)
    }
  })

  it('drops unknown and repeated keys', () => {
    expect(parseKeyRow({ keys: ['ctrl+d', 'nope', 'Ctrl+D', 'ctrl', 'Esc'] }).keys).toEqual(['Ctrl+D', 'Ctrl', 'Esc'])
  })

  it('keeps the height and gap in range', () => {
    expect(parseKeyRow({ height: 500, gap: -3, wrap: true })).toEqual({ ...DEFAULT_KEY_ROW, height: 56, gap: 0, wrap: true })
    expect(parseKeyRow({ height: 40.4, gap: 6 })).toEqual({ ...DEFAULT_KEY_ROW, height: 40, gap: 6 })
  })

  it('stores only what differs from the defaults', () => {
    expect(customizedKeyRow(DEFAULT_KEY_ROW)).toBeNull()
    expect(customizedKeyRow({ ...DEFAULT_KEY_ROW, height: 44 })).toEqual({ height: 44 })
    const row = { ...DEFAULT_KEY_ROW, keys: ['Esc'] }
    expect(customizedKeyRow(row)).toEqual({ keys: ['Esc'] })
    expect(parseKeyRow(customizedKeyRow(row))).toEqual(row)
  })

  it('offers only keys that work, written as they are stored', () => {
    expect(SUGGESTED_KEYS.map(parseRowKey)).toEqual(SUGGESTED_KEYS)
    expect(new Set(SUGGESTED_KEYS).size).toBe(SUGGESTED_KEYS.length)
  })
})
