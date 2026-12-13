import { CancelPassphrase, CheckAutoLock, LockNow, ResolveSSHHostTrust } from '../../bindings/tmiix/app'
import { clearAllRemoteSessions } from './sessions'
import { sidebar$ } from './sidebar'
import { sshKeys$ } from './sshKeys'
import { getTabs, lockTabs } from './tabs'
import { closeAskpassPrompt, resolveConfirm, ui$ } from './ui'

// Null until the first check.
let appliedGeneration: number | null = null

// The backend reports each lock by event and by the calls below, whichever
// arrives first. The generation makes sure a lock is applied only once.
export function applyLock(generation: number) {
  if (appliedGeneration !== null && generation <= appliedGeneration) return
  appliedGeneration = generation
  lockTabs()
  // A prompt can open after the lock, for example for a port forward that
  // connects again. Closing it without an answer would leave it waiting.
  const askpassId = ui$.askpass.id.peek()
  if (askpassId) void CancelPassphrase(askpassId).catch(() => {})
  closeAskpassPrompt()
  resolveConfirm(false)
  sshKeys$.managerOpen.set(false)
  // The same goes for host key prompts.
  for (const item of sshKeys$.trust.peek()) void ResolveSSHHostTrust(item.id, false).catch(() => {})
  sshKeys$.trust.set([])
  clearAllRemoteSessions()
  sidebar$.servers.set({})
}

export async function lockNow() {
  applyLock(await LockNow())
}

export async function checkAutoLock() {
  const generation = await CheckAutoLock()
  // Locks from before this page loaded do not concern it, but if it already has
  // tabs, one may have happened since.
  if (appliedGeneration === null && getTabs().length === 0) appliedGeneration = generation
  else if (generation > 0) applyLock(generation)
}
