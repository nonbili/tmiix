import { expect, test } from 'bun:test'
import { selectedSSHIdentity } from './sshIdentity'

const keys = [{ name: 'managed', identityFile: '/app/ssh/managed' }]

test('maps an Android-relative identity to its managed key', () => {
  expect(selectedSSHIdentity('managed', keys, true)).toBe('/app/ssh/managed')
})

test('preserves default, explicit, and desktop relative identities', () => {
  expect(selectedSSHIdentity('', keys, true)).toBe('')
  expect(selectedSSHIdentity('/other/managed', keys, true)).toBe('/other/managed')
  expect(selectedSSHIdentity('managed', keys, false)).toBe('managed')
})
