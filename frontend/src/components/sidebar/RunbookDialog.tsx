import { errorMessage } from '../../lib/errors'
import { useValue } from '@legendapp/state/react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { isAndroid } from '../../lib/platform'
import { canSaveNewTabTarget, defaultNewTabTarget } from '../../lib/snippets'
import { getKnownServers, servers$ } from '../../state/servers'
import { closeRunbookDialog, runbookDialog$, saveRunbookDialog } from '../../state/snippets'
import { openAddServer } from '../../state/sshKeys'
import { Button } from '../button/Button'
import { FieldLabel, Select, TextInput } from '../form/Field'

export function RunbookDialog() {
  const state = useValue(runbookDialog$)
  const servers = useValue(servers$.items)
  const configHosts = useValue(servers$.configHosts)
  const [error, setError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const nameRef = useRef<HTMLInputElement | null>(null)
  const android = isAndroid()
  const knownServers = useMemo(() => getKnownServers(), [servers, configHosts])

  useEffect(() => {
    if (!state.open) return
    setError(null)
    setSubmitting(false)
    window.setTimeout(() => nameRef.current?.focus(), 0)
  }, [state.open])

  useEffect(() => {
    if (!state.open || !android || state.tab !== 'new-tab') return
    const nextTarget = defaultNewTabTarget(
      state.target,
      knownServers.map((server) => server.name),
      true,
    )
    if (nextTarget !== state.target) runbookDialog$.target.set(nextTarget)
  }, [android, knownServers, state.open, state.tab, state.target])

  if (!state.open) return null

  const isEdit = state.oldName !== null
  const hasCustomTarget = android && Boolean(state.target.trim()) && !knownServers.some((s) => s.name === state.target)
  const needsServer = android && state.tab === 'new-tab' && knownServers.length === 0 && !state.target.trim()

  const submit = async () => {
    if (submitting) return
    if (!state.name.trim()) {
      setError('Name is required')
      return
    }
    if (!canSaveNewTabTarget(state.tab, state.target, android)) {
      setError('Add an SSH server to run in a new tab')
      return
    }
    setSubmitting(true)
    setError(null)
    try {
      await saveRunbookDialog()
    } catch (err) {
      setError(errorMessage(err))
      setSubmitting(false)
    }
  }

  return (
    <div
      className="fixed inset-0 grid place-items-center z-50 bg-overlay backdrop-blur-sm px-4"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) closeRunbookDialog()
      }}
      onKeyDown={(event) => {
        if (event.key === 'Escape') closeRunbookDialog()
      }}
    >
      <div
        className="relative w-full max-w-[380px] bg-surface border border-border/90 rounded-[8px] shadow-[0_20px_50px_rgba(0,0,0,0.42)] overflow-hidden animate-in fade-in zoom-in duration-200"
        role="dialog"
        aria-modal="true"
      >
        <div className="p-5">
          <h2 className="text-base font-semibold text-foreground-strong mb-4">
            {isEdit ? 'Edit runbook' : 'New runbook'}
          </h2>

          <FieldLabel>Name</FieldLabel>
          <TextInput
            ref={nameRef}
            className="mb-3"
            value={state.name}
            onChange={(event) => runbookDialog$.name.set(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter') void submit()
            }}
            placeholder="deploy"
          />

          <FieldLabel>Tab</FieldLabel>
          <Select
            className="mb-3"
            value={state.tab}
            onChange={(event) => {
              const nextTab = event.target.value as 'current-tab' | 'new-tab'
              runbookDialog$.tab.set(nextTab)
              if (android && nextTab === 'new-tab') {
                const nextTarget = defaultNewTabTarget(
                  state.target,
                  knownServers.map((server) => server.name),
                  true,
                )
                if (nextTarget !== state.target) runbookDialog$.target.set(nextTarget)
              }
            }}
          >
            <option value="current-tab">Current tab</option>
            <option value="new-tab">New tab</option>
          </Select>

          {state.tab === 'new-tab' ? (
            <>
              <FieldLabel>Target</FieldLabel>
              {needsServer ? (
                <div className="mb-1 flex items-center justify-between gap-2 rounded-[6px] border border-border bg-elevated/60 px-2.5 py-2 text-xs text-foreground-subtle">
                  <span>Add an SSH server to run in a new tab</span>
                  <Button
                    className="shrink-0"
                    onClick={() => {
                      closeRunbookDialog()
                      openAddServer()
                    }}
                  >
                    Add server
                  </Button>
                </div>
              ) : (
                <Select
                  className="mb-1"
                  value={state.target}
                  onChange={(event) => runbookDialog$.target.set(event.target.value)}
                >
                  {!android ? <option value="">Local</option> : null}
                  {hasCustomTarget ? <option value={state.target}>{state.target}</option> : null}
                  {knownServers.map((server) => (
                    <option key={server.name} value={server.name}>
                      {server.name}
                    </option>
                  ))}
                </Select>
              )}
            </>
          ) : null}

          {error ? <div className="mt-2 text-term-red text-xs">{error}</div> : null}

          <div className="mt-5 flex items-center justify-end gap-3">
            <Button onClick={closeRunbookDialog}>Cancel</Button>
            <Button variant="primary" onClick={() => void submit()} disabled={needsServer}>
              {isEdit ? 'Save' : 'Create'}
            </Button>
          </div>
        </div>
      </div>
    </div>
  )
}
