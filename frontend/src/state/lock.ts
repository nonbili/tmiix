import { CheckAutoLock, LockNow } from '../../bindings/tmiix/app'
import { clearAllRemoteSessions } from './sessions'
import { sidebar$ } from './sidebar'
import { sshKeys$ } from './sshKeys'
import { getTabs, lockTabs } from './tabs'
import { closeAskpassPrompt, resolveConfirm } from './ui'

// Null until the first check.
let appliedGeneration: number | null = null

// The backend reports each lock by event and by the calls below, whichever
// arrives first. The generation makes sure a lock is applied only once.
export function applyLock(generation: number) {
  if (appliedGeneration !== null && generation <= appliedGeneration) return
  appliedGeneration = generation
  lockTabs()
  closeAskpassPrompt()
  resolveConfirm(false)
  sshKeys$.managerOpen.set(false)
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
