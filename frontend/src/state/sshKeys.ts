import { observable } from '@legendapp/state'
import { IsNativeSSH, ListSSHKeys } from '../../bindings/tmiix/app'
import type { SSHKeyInfo, SSHServer } from '../../bindings/tmiix/models'
import { openRemotePalette } from './ui'

export const sshKeys$ = observable({
  enabled: false,
  managerOpen: false,
  knownHostsOpen: false,
  serverEditor: null as { server?: SSHServer } | null,
  items: [] as SSHKeyInfo[],
  // Keys that wait for a passphrase or biometrics.
  unlocking: 0,
  trust: [] as Array<{ id: string; host: { address: string; keyType: string; fingerprint: string } }>,
})

export async function loadSSHKeyCapability() {
  sshKeys$.enabled.set(await IsNativeSSH())
}

export async function refreshSSHKeys() {
  sshKeys$.items.set(await ListSSHKeys())
}

export function openAddServer() {
  if (sshKeys$.enabled.peek()) {
    sshKeys$.serverEditor.set({})
    return
  }
  openRemotePalette(true)
}
