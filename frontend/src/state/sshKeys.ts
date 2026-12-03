import { observable } from '@legendapp/state'
import { IsNativeSSH, ListSSHKeys } from '../../bindings/tmiix/app'
import type { SSHKeyInfo, SSHServer } from '../../bindings/tmiix/models'

export const sshKeys$ = observable({
  enabled: false,
  managerOpen: false,
  knownHostsOpen: false,
  serverEditor: null as { server?: SSHServer } | null,
  items: [] as SSHKeyInfo[],
  trust: [] as Array<{ id: string; host: { address: string; keyType: string; fingerprint: string } }>,
})

export async function loadSSHKeyCapability() {
  sshKeys$.enabled.set(await IsNativeSSH())
}

export async function refreshSSHKeys() {
  sshKeys$.items.set(await ListSSHKeys())
}
