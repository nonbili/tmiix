import { observable } from '@legendapp/state'
import {
  DeleteRunbook,
  DeleteSnippet,
  ListRunbooks,
  SaveRunbook,
  SaveSnippet,
} from '../../bindings/tmiix/app'
import * as main from '../../bindings/tmiix/models'
import { isMobile } from '../lib/platform'
import {
  canSaveNewTabTarget,
  defaultNewTabTarget,
  LOCAL_SHELL_UNAVAILABLE_ANDROID_MESSAGE,
  normalizeSnippetBody,
  resolveSnippetRunTarget,
  snippetCommand,
} from '../lib/snippets'
import { EventsOn } from '../lib/runtime'
import { writeTab } from '../lib/tabInput'
import { getKnownServers } from './servers'
import { getActiveTab, openLocalShell, openRemoteShell, tabs$ } from './tabs'
import { showToast } from './toasts'
import { requestConfirm } from './ui'

export const snippets$ = observable({
  runbooks: [] as main.Runbook[],
  expanded: {} as Record<string, boolean>,
})

export async function refreshSnippets() {
  try {
    snippets$.runbooks.set(await ListRunbooks())
  } catch {
    /* ignore */
  }
}

export function toggleRunbook(name: string) {
  snippets$.expanded[name].set((expanded) => !expanded)
}

// Until the remote shell starts, ssh may be asking for a password, which must
// not get the input meant for the shell.
function runWhenReady(tabId: string, run: () => void) {
  const stop = () => {
    offReady()
    offClosed()
  }
  const offReady = EventsOn(`terminal:ready:${tabId}`, () => {
    stop()
    run()
  })
  const offClosed = EventsOn(`terminal:closed:${tabId}`, stop)
  return stop
}

export async function runSnippet(snippet: main.Snippet) {
  const command = snippetCommand(snippet.body)
  const resolved = resolveSnippetRunTarget(snippet.tab, snippet.target ?? '', isMobile())

  if (resolved.kind === 'local-unavailable') {
    showToast('error', LOCAL_SHELL_UNAVAILABLE_ANDROID_MESSAGE)
    return
  }

  if (resolved.kind === 'remote' || resolved.kind === 'local') {
    const before = new Set(tabs$.items.peek().map((tab) => tab.id))
    // The tab is there at once, but not what runs in it.
    const opened = resolved.kind === 'remote' ? openRemoteShell(resolved.target) : openLocalShell()
    const newTab = tabs$.items.peek().find((tab) => !before.has(tab.id))
    const run = () => {
      if (newTab) writeTab(newTab.id, command)
    }
    const stopWaiting = newTab && resolved.kind === 'remote' ? runWhenReady(newTab.id, run) : undefined
    await opened
    // It is removed if it could not open.
    if (!tabs$.items.peek().some((tab) => tab.id === newTab?.id)) stopWaiting?.()
    if (resolved.kind === 'local') window.setTimeout(run, 500)
    return
  }

  const activeTab = getActiveTab()
  if (!activeTab) return
  writeTab(activeTab.id, command)
}

// --- Runbook/snippet dialogs -------------------------------------------------

export interface RunbookDialogState {
  open: boolean
  oldName: string | null // null when creating
  name: string
  tab: 'current-tab' | 'new-tab'
  target: string
}

export interface SnippetEditorState {
  open: boolean
  runbook: string
  oldName: string | null // null when creating
  // Bumped on every open, so the editor view can reset its local state when
  // you switch to another snippet without closing it.
  editId: number
  name: string
  tab: '' | 'current-tab' | 'new-tab' // '' = inherit from runbook
  target: string
  body: string
}

export const runbookDialog$ = observable<RunbookDialogState>({
  open: false,
  oldName: null,
  name: '',
  tab: 'new-tab',
  target: '',
})

// The snippet editor is a full-pane view (not a modal) so it can stay open
// while you run/tweak/re-run a snippet against a live tab.
export const snippetEditor$ = observable<SnippetEditorState>({
  open: false,
  runbook: '',
  oldName: null,
  editId: 0,
  name: '',
  tab: '',
  target: '',
  body: '',
})

export function openCreateRunbookDialog() {
  const target = defaultNewTabTarget(
    '',
    getKnownServers().map((server) => server.name),
    isMobile(),
  )
  runbookDialog$.set({ open: true, oldName: null, name: '', tab: 'new-tab', target })
}

export function openEditRunbookDialog(runbook: main.Runbook) {
  const tab = runbook.tab === 'new-tab' ? 'new-tab' : 'current-tab'
  const target =
    tab === 'new-tab'
      ? defaultNewTabTarget(
          runbook.target ?? '',
          getKnownServers().map((server) => server.name),
          isMobile(),
        )
      : (runbook.target ?? '')
  runbookDialog$.set({
    open: true,
    oldName: runbook.name,
    name: runbook.name,
    tab,
    target,
  })
}

export function closeRunbookDialog() {
  runbookDialog$.open.set(false)
}

export async function saveRunbookDialog() {
  const state = runbookDialog$.peek()
  if (!canSaveNewTabTarget(state.tab, state.target, isMobile())) {
    throw new Error('Add an SSH server to run in a new tab')
  }
  const name = state.name.trim()
  await SaveRunbook(state.oldName ?? '', name, state.tab, state.target.trim())
  closeRunbookDialog()
  await refreshSnippets()
  if (state.oldName !== null && snippetEditor$.runbook.peek() === state.oldName) {
    snippetEditor$.runbook.set(name)
  }
}

export async function deleteRunbook(name: string) {
  const confirmed = await requestConfirm({
    title: 'Delete runbook',
    message: `Delete runbook "${name}" and all its snippets? This cannot be undone.`,
    confirmLabel: 'Delete',
    destructive: true,
  })
  if (!confirmed) return
  await DeleteRunbook(name)
  if (snippetEditor$.open.peek() && snippetEditor$.runbook.peek() === name) closeSnippetEditor()
  await refreshSnippets()
}

export function openCreateSnippetEditor(runbook: string) {
  snippetEditor$.set({
    open: true,
    runbook,
    oldName: null,
    editId: snippetEditor$.editId.peek() + 1,
    name: '',
    tab: '',
    target: '',
    body: '',
  })
}

export function openEditSnippetEditor(snippet: main.Snippet) {
  const tab = (snippet.ownTab as '' | 'current-tab' | 'new-tab') || ''
  const target =
    tab === 'new-tab'
      ? defaultNewTabTarget(
          snippet.ownTarget ?? '',
          getKnownServers().map((server) => server.name),
          isMobile(),
        )
      : (snippet.ownTarget ?? '')
  snippetEditor$.set({
    open: true,
    runbook: snippet.runbook,
    oldName: snippet.name,
    editId: snippetEditor$.editId.peek() + 1,
    name: snippet.name,
    tab,
    target,
    body: snippet.body,
  })
}

export function closeSnippetEditor() {
  snippetEditor$.open.set(false)
}

export async function saveSnippetEditor() {
  const state = snippetEditor$.peek()
  if (!canSaveNewTabTarget(state.tab, state.target, isMobile())) {
    throw new Error('Add an SSH server to run in a new tab')
  }
  const body = normalizeSnippetBody(state.body)
  await SaveSnippet(
    state.runbook,
    state.oldName ?? '',
    state.name.trim(),
    body,
    state.tab,
    state.target.trim(),
  )
  await refreshSnippets()
  // A different snippet was opened while saving: leave its editor state alone.
  if (!snippetEditor$.open.peek() || snippetEditor$.editId.peek() !== state.editId) return
  // Keep editing (now as an edit of the just-saved snippet) rather than
  // closing, so Save + Run-to-test can be repeated in a loop.
  snippetEditor$.oldName.set(state.name.trim())
  if (snippetEditor$.body.peek() === state.body) {
    snippetEditor$.body.set(body)
  }
}

export function getRunbookDefaults(runbookName: string): { tab: 'current-tab' | 'new-tab'; target: string } {
  const runbook = snippets$.runbooks.peek().find((r) => r.name === runbookName)
  return { tab: runbook?.tab === 'new-tab' ? 'new-tab' : 'current-tab', target: runbook?.target ?? '' }
}

// Runs the snippet editor's current (possibly unsaved) draft, so you can
// tweak the body and re-run without saving first.
export async function runSnippetEditorDraft() {
  const state = snippetEditor$.peek()
  const defaults = getRunbookDefaults(state.runbook)
  const tab = state.tab || defaults.tab
  const target = state.tab === '' ? defaults.target : state.target.trim()
  await runSnippet(
    main.Snippet.createFrom({
      runbook: state.runbook,
      name: state.name.trim() || '(draft)',
      body: state.body,
      tab,
      target,
    }),
  )
}

export async function deleteSnippet(snippet: { runbook: string; name: string }) {
  const confirmed = await requestConfirm({
    title: 'Delete snippet',
    message: `Delete snippet "${snippet.name}"? This cannot be undone.`,
    confirmLabel: 'Delete',
    destructive: true,
  })
  if (!confirmed) return
  await DeleteSnippet(snippet.runbook, snippet.name)
  const editor = snippetEditor$.peek()
  if (editor.open && editor.runbook === snippet.runbook && editor.oldName === snippet.name) closeSnippetEditor()
  await refreshSnippets()
}
