import { expect, it } from 'bun:test'
import { tmuxPrefixLabel, tmuxPrefixSequence } from './tmuxPrefix'

it('encodes tmux prefixes', () => {
  expect(tmuxPrefixSequence('C-b')).toBe('\x02')
  expect(tmuxPrefixSequence('C-g')).toBe('\x07')
  expect(tmuxPrefixSequence('C-Space')).toBe('\x00')
  expect(tmuxPrefixSequence('C-\\')).toBe('\x1c')
  expect(tmuxPrefixSequence('M-a')).toBe('\x1ba')
  expect(tmuxPrefixSequence('C-M-a')).toBe('\x1b\x01')
  expect(tmuxPrefixSequence('`')).toBe('`')
  expect(tmuxPrefixSequence('-')).toBe('-')
  expect(tmuxPrefixSequence('F12')).toBeUndefined()
  expect(tmuxPrefixSequence('None')).toBeUndefined()
  expect(tmuxPrefixSequence('')).toBeUndefined()
})

it('names tmux prefixes', () => {
  expect(tmuxPrefixLabel('C-g')).toBe('Ctrl+G')
  expect(tmuxPrefixLabel('C-Space')).toBe('Ctrl+Space')
  expect(tmuxPrefixLabel('`')).toBe('`')
})
