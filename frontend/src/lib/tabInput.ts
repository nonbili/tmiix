import { WriteTab } from '../../bindings/tmiix/app'

interface Held {
  data: string
}

interface TabInput {
  outgoing: string
  sent: Promise<void>
  held: Held[]
  closed: boolean
}

const inputs = new Map<string, TabInput>()

function inputOf(tabId: string): TabInput {
  let input = inputs.get(tabId)
  if (!input) {
    input = { outgoing: '', sent: Promise.resolve(), held: [], closed: false }
    inputs.set(tabId, input)
  }
  return input
}

function send(input: TabInput, tabId: string, data: string) {
  input.sent = input.sent
    .then(() => (input.closed ? undefined : WriteTab(tabId, data)))
    .catch((error) => console.error('terminal write failed', error))
}

// Sends input to the program in the tab, in order. A fast scroll makes many
// small writes at once, so those made together are sent together.
export function writeTab(tabId: string, data: string) {
  const input = inputOf(tabId)
  const held = input.held.at(-1)
  if (held) {
    held.data += data
    return
  }
  if (!input.outgoing) {
    queueMicrotask(() => {
      const all = input.outgoing
      input.outgoing = ''
      send(input, tabId, all)
    })
  }
  input.outgoing += data
}

// Call this when the user switches to another program in the same tab. Input
// from then on is meant for that one, so it is held until release tells whether
// the switch worked, and dropped if not. Earlier input goes out before ready.
export function holdTabInput(tabId: string) {
  const input = inputOf(tabId)
  const held: Held = { data: '' }
  input.held.push(held)
  return {
    ready: () => input.sent,
    release: (switched: boolean) => {
      input.held = input.held.filter((item) => item !== held)
      if (switched && held.data) send(input, tabId, held.data)
      return input.sent
    },
  }
}

// Drops what is still waiting. A tab that reconnects keeps its id, and must not
// get input from before.
export function forgetTabInput(tabId: string) {
  const input = inputs.get(tabId)
  if (input) input.closed = true
  inputs.delete(tabId)
}
