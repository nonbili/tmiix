import { observable } from '@legendapp/state'
import { ListPortForwards } from '../../bindings/tmiix/app'
import type { PortForwardStatus } from '../../bindings/tmiix/models'
import { EventsOn } from '../lib/runtime'

export const forwards$ = observable({
  // The server whose forwards the dialog shows.
  dialogServer: null as string | null,
  items: [] as PortForwardStatus[],
})

let latestRequest = 0

// Responses can arrive out of order: only the latest request's counts.
export async function refreshForwards() {
  const request = ++latestRequest
  const items = await ListPortForwards('')
  if (request === latestRequest) forwards$.items.set(items)
}

let listening = false

// The backend reports every change of a forward, including those that happen
// while the app is in the background.
export function watchForwards() {
  if (listening) return
  listening = true
  EventsOn('forwards:changed', () => void refreshForwards().catch(() => {}))
  void refreshForwards().catch(() => {})
}

export function openForwards(server: string) {
  forwards$.dialogServer.set(server)
}
