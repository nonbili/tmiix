import { expect, test } from 'bun:test'
import { sshHostMismatchMessage } from './sshErrors'

test('extracts the host warning through binding and handshake wrappers', () => {
  const warning = 'The host key for server:22 has changed. New fingerprint: SHA256:new'
  expect(sshHostMismatchMessage(
    'Binding call failed: Bound method returned an error: ssh: handshake failed: SSH host key mismatch: ' + warning,
  )).toBe(warning)
  expect(sshHostMismatchMessage('Binding call failed: connection refused')).toBeUndefined()
})
