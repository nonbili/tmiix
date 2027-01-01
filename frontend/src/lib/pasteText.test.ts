import { expect, it } from 'bun:test'
import { pasteText } from './pasteText'

it('removes an end mark for bracketed paste', () => {
  expect(pasteText('a\x1b[201~\nrm x\n')).toBe('a[201~\nrm x\n')
  expect(pasteText('a\x9b201~\n')).toBe('a201~\n')
  expect(pasteText('a\x03\x7fb')).toBe('ab')
})

it('keeps ordinary text', () => {
  const text = 'if x:\r\n\tprint("日本語 é 👩‍💻")\n'
  expect(pasteText(text)).toBe(text)
})
