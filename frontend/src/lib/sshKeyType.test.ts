import { expect, it } from 'bun:test'
import { sshKeyTypeLabel } from './sshKeyType'

it('labels SSH key types and falls back to the raw name', () => {
  expect(sshKeyTypeLabel('ssh-mldsa44-ed25519')).toBe('ML-DSA-44 + Ed25519')
  expect(sshKeyTypeLabel('ssh-future')).toBe('ssh-future')
  expect(sshKeyTypeLabel('')).toBe('Unknown type')
})
