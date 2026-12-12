import { expect, it } from 'bun:test'
import { errorMessage } from './errors'

it('drops the runtime prefix from backend errors', () => {
  const text = 'Binding call failed: Bound method returned an error: Wrong passphrase for SSH key "a".'
  expect(errorMessage(new Error(text))).toBe('Wrong passphrase for SSH key "a".')
  expect(errorMessage('RuntimeError: ' + text)).toBe('Wrong passphrase for SSH key "a".')
  expect(errorMessage(new Error('Enter a key name.'))).toBe('Enter a key name.')
})
