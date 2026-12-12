import { errorMessage } from '../lib/errors'
import { observable } from '@legendapp/state'
import { AddSSHServer, RemoveSSHServer } from '../../bindings/tmiix/app'
import * as main from '../../bindings/tmiix/models'
import { parseSSHCommand } from '../lib/ssh'
import { TAB_COLORS } from '../lib/session'
import { refreshServers, servers$ } from './servers'
import { clearRemoteSessions, refreshRemoteSessions, remoteSessionsEpoch } from './sessions'
import { showToast } from './toasts'
import { requestConfirm, ui$ } from './ui'
import { sshHostMismatchMessage } from '../lib/sshErrors'

export type LoadState = 'idle' | 'loading' | 'loaded' | 'error'

export interface ServerSidebarState {
  state: LoadState
  error?: string
  expanded: boolean
}

export const sidebar$ = observable({
  localExpanded: true,
  servers: {} as Record<string, ServerSidebarState>,
  rememberedColors: {} as Record<string, string>,
})

export function toggleLocalExpanded() {
  sidebar$.localExpanded.set((v) => !v)
}

function patchServer(name: string, patch: Partial<ServerSidebarState>) {
  const current = sidebar$.servers[name].get() ?? { state: 'idle' as LoadState, expanded: false }
  sidebar$.servers[name].set({ ...current, ...patch })
}

function deleteServer(name: string) {
  const next = { ...sidebar$.servers.get() }
  delete next[name]
  sidebar$.servers.set(next)
}

export async function loadServerSessions(name: string, options: { prompt?: boolean; silent?: boolean } = {}) {
  const previous = sidebar$.servers[name].get()
  const previousState = previous?.state
  const epoch = remoteSessionsEpoch()
  patchServer(name, { state: 'loading', expanded: options.silent ? (previous?.expanded ?? false) : true })
  try {
    await refreshRemoteSessions(name, { prompt: options.prompt })
    sidebar$.servers[name].set({ state: 'loaded', expanded: true })
    if (!options.silent && previousState !== 'loaded') {
      showToast('success', `Connected to ${name}`)
    }
  } catch (e) {
    // The app was locked meanwhile, which reset the sidebar.
    if (epoch !== remoteSessionsEpoch()) return
    if (options.silent) {
      // A quiet boot probe (BatchMode) couldn't authenticate without
      // prompting. Leave the server idle rather than surfacing an error —
      // the user can connect manually, which prompts for a passphrase.
      sidebar$.servers[name].set({ state: 'idle', expanded: previous?.expanded ?? false })
      return
    }
    const message = errorMessage(e)
    const mismatch = sshHostMismatchMessage(message)
    sidebar$.servers[name].set({ state: 'error', error: mismatch ?? message, expanded: true })
    if (mismatch) ui$.sidebarCollapsed.set(false)
    else showToast('error', `Failed to connect to ${name}: ${message}`)
  }
}

export function toggleServer(name: string) {
  const current = sidebar$.servers[name].get()
  if (current?.expanded) {
    patchServer(name, { expanded: false })
    return
  }
  if (!current || current.state === 'idle') {
    void loadServerSessions(name)
    return
  }
  patchServer(name, { expanded: true })
}

export function disconnectServer(name: string) {
  clearRemoteSessions(name)
  deleteServer(name)
}

export async function removeServer(name: string) {
  const confirmed = await requestConfirm({
    title: 'Remove server',
    message: `Remove server "${name}"? This cannot be undone.`,
    confirmLabel: 'Remove',
    destructive: true,
  })
  if (!confirmed) return
  try {
    const server = servers$.items.get().find((candidate) => candidate.name === name)
    if (server?.color) {
      sidebar$.rememberedColors[name].set(server.color)
    }
    await RemoveSSHServer(name)
    deleteServer(name)
    await refreshServers()
  } catch {
    /* ignore */
  }
}

export async function updateServerColor(server: main.SSHServer, color: string) {
  try {
    await AddSSHServer(main.SSHServer.createFrom({ ...server, color }))
    await refreshServers()
  } catch {
    /* ignore */
  }
}

export async function updateServerAutoConnect(server: main.SSHServer, autoConnect: boolean) {
  try {
    await AddSSHServer(main.SSHServer.createFrom({ ...server, autoConnect }))
    await refreshServers()
  } catch {
    /* ignore */
  }
}

export async function revealServer(server: main.SSHServer) {
  const remembered = sidebar$.rememberedColors[server.name].get()
  const color = server.color || remembered || TAB_COLORS[Math.floor(Math.random() * TAB_COLORS.length)]
  await AddSSHServer(main.SSHServer.createFrom({ ...server, color }))
  await refreshServers()
  await loadServerSessions(server.name)
}

export async function addServerFromCommand(command: string) {
  const parsed = parseSSHCommand(command)
  const configMatch = servers$.configHosts.get().find((server) => server.name === parsed.name)
  await revealServer(configMatch ?? parsed)
}
