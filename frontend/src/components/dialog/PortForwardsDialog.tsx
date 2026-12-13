import { errorMessage } from '../../lib/errors'
import { useEffect, useState } from 'react'
import { useValue } from '@legendapp/state/react'
import { RemovePortForward, SavePortForward, StartPortForward, StopPortForward } from '../../../bindings/tmiix/app'
import { PortForward, type PortForwardStatus } from '../../../bindings/tmiix/models'
import { forwards$, refreshForwards } from '../../state/forwards'
import { requestConfirm } from '../../state/ui'
import { PaletteDialog } from '../palette/PaletteDialog'

const inputClass = 'mt-1 w-full rounded-md border border-border bg-background px-3 py-2 text-sm'
const buttonClass = 'rounded-md border border-border bg-elevated px-3 py-2 text-sm disabled:opacity-50'

function stateLabel(forward: PortForwardStatus) {
  if (!forward.running) return forward.error ? 'Stopped' : 'Off'
  if (forward.connecting) return 'Connecting…'
  if (!forward.connected) return forward.error ? 'Disconnected' : 'On · connects when used'
  if (forward.connections === 1) return 'On · 1 connection'
  if (forward.connections > 1) return `On · ${forward.connections} connections`
  return 'On'
}

function stateColor(forward: PortForwardStatus) {
  if (forward.running && forward.connecting) return 'bg-term-yellow animate-pulse'
  if (forward.error) return 'bg-term-red'
  if (forward.running) return 'bg-term-green'
  return 'bg-foreground-subtle/40'
}

export function PortForwardsDialog() {
  const server = useValue(forwards$.dialogServer)
  const all = useValue(forwards$.items)
  const [draft, setDraft] = useState({ localPort: '', remoteHost: '127.0.0.1', remotePort: '' })
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!server) return
    setError('')
    setDraft({ localPort: '', remoteHost: '127.0.0.1', remotePort: '' })
    void refreshForwards().catch((err) => setError(errorMessage(err)))
  }, [server])

  const forwards = all.filter((forward) => forward.server === server)
  const close = () => forwards$.dialogServer.set(null)

  // An action may end after the dialog has moved on to another server.
  const showError = (forServer: string | null, err: unknown) => {
    if (forwards$.dialogServer.peek() === forServer) setError(errorMessage(err))
  }

  async function run(id: string, action: () => Promise<unknown>) {
    const forServer = server
    setBusy(id)
    setError('')
    try {
      await action()
    } catch (err) {
      showError(forServer, err)
    } finally {
      setBusy(null)
      await refreshForwards().catch(() => {})
    }
  }

  // Stop does not take busy: it stays available while a start waits.
  async function stop(id: string) {
    const forServer = server
    setError('')
    try {
      await StopPortForward(id)
    } catch (err) {
      showError(forServer, err)
    } finally {
      await refreshForwards().catch(() => {})
    }
  }

  const add = () => run('new', async () => {
    const localPort = Number(draft.localPort)
    const remotePort = Number(draft.remotePort || draft.localPort)
    await SavePortForward(PortForward.createFrom({ server: server ?? '', localPort, remoteHost: draft.remoteHost, remotePort }))
    setDraft({ localPort: '', remoteHost: '127.0.0.1', remotePort: '' })
  })

  const remove = (forward: PortForwardStatus) => run(forward.id, async () => {
    if (!await requestConfirm({
      title: 'Remove port forward?',
      message: `Remove the forward from localhost:${forward.localPort} to ${forward.remoteHost}:${forward.remotePort}?`,
      confirmLabel: 'Remove',
      destructive: true,
    })) return
    await RemovePortForward(forward.id)
  })

  return (
    <PaletteDialog
      open={Boolean(server)}
      onClose={close}
      ariaLabel="Port forwards"
      overlayClassName="fixed inset-0 z-20 grid place-items-center bg-overlay px-4"
      panelClassName="w-full max-w-lg max-h-[calc(100dvh-32px)] overflow-auto rounded-lg border border-border bg-surface p-4 shadow-xl"
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          event.stopPropagation()
          close()
        }
      }}
      header={
        <div className="mb-3 flex items-center justify-between gap-2">
          <h2 className="font-semibold text-foreground-strong">Port forwards · {server}</h2>
          <button type="button" className={buttonClass} onClick={close}>Close</button>
        </div>
      }
      body={
        <>
          <p className="mb-3 text-xs text-foreground-subtle">
            Apps on this device connect to localhost, and the server connects onward. Forwards keep running in the
            background and after an automatic lock; locking by hand stops them.
          </p>
          {error && <p role="alert" className="mb-3 break-words text-sm text-term-red">{error}</p>}
          {!forwards.length && <p className="mb-3 text-sm text-foreground-subtle">No port forwards.</p>}
          <ul className="mb-4 space-y-2">
            {forwards.map((forward) => (
              <li key={forward.id} className="rounded-md border border-border p-3">
                <div className="flex items-center gap-2">
                  <span className={`h-2 w-2 shrink-0 rounded-full ${stateColor(forward)}`} />
                  <span className="min-w-0 flex-1 break-all font-mono text-sm">
                    localhost:{forward.localPort} → {forward.remoteHost}:{forward.remotePort}
                  </span>
                </div>
                <div className="mt-1 pl-4 text-xs text-foreground-subtle">{stateLabel(forward)}</div>
                {forward.error && <div className="mt-1 break-words pl-4 text-xs text-term-red">{forward.error}</div>}
                <div className="mt-2 flex gap-2 pl-4">
                  {forward.running ? (
                    <button type="button" className={buttonClass} onClick={() => void stop(forward.id)}>Stop</button>
                  ) : (
                    <button type="button" disabled={busy !== null} className="rounded-md bg-accent px-3 py-2 text-sm text-background disabled:opacity-50" onClick={() => void run(forward.id, () => StartPortForward(forward.id))}>
                      {busy === forward.id ? 'Starting…' : 'Start'}
                    </button>
                  )}
                  <button type="button" disabled={busy !== null} className={`${buttonClass} text-term-red`} onClick={() => void remove(forward)}>Remove</button>
                </div>
              </li>
            ))}
          </ul>
          <form className="space-y-2 rounded-md border border-border p-3" onSubmit={(event) => { event.preventDefault(); void add() }}>
            <div className="text-sm font-semibold">Add forward</div>
            <div className="grid grid-cols-[1fr_2fr_1fr] gap-2">
              <label className="block text-xs">Local port
                <input className={inputClass} type="number" min={1024} max={65535} required placeholder="13389" value={draft.localPort} onChange={(event) => setDraft({ ...draft, localPort: event.target.value })} />
              </label>
              <label className="block text-xs">Remote host
                <input className={inputClass} required autoCapitalize="none" value={draft.remoteHost} onChange={(event) => setDraft({ ...draft, remoteHost: event.target.value })} />
              </label>
              <label className="block text-xs">Remote port
                <input className={inputClass} type="number" min={1} max={65535} placeholder={draft.localPort || '3389'} value={draft.remotePort} onChange={(event) => setDraft({ ...draft, remotePort: event.target.value })} />
              </label>
            </div>
            <p className="text-xs text-foreground-subtle">The remote host is resolved on {server}: 127.0.0.1 is the server itself.</p>
            <div className="flex justify-end">
              <button type="submit" disabled={busy !== null} className={buttonClass}>Add</button>
            </div>
          </form>
        </>
      }
    />
  )
}
