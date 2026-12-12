import { errorMessage } from '../../lib/errors'
import { useEffect, useState } from 'react'
import { useValue } from '@legendapp/state/react'
import { ListKnownSSHHosts, RemoveKnownSSHHost } from '../../../bindings/tmiix/app'
import type { KnownSSHHost } from '../../../bindings/tmiix/models'
import { sshKeys$ } from '../../state/sshKeys'
import { requestConfirm } from '../../state/ui'
import { PaletteDialog } from '../palette/PaletteDialog'

export function SSHKnownHosts() {
  const open = useValue(sshKeys$.knownHostsOpen)
  const [hosts, setHosts] = useState<KnownSSHHost[]>([])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (!open) return
    setHosts([])
    setError('')
    void ListKnownSSHHosts().then(setHosts).catch((err) => setError(errorMessage(err)))
  }, [open])

  const close = () => { if (!busy) sshKeys$.knownHostsOpen.set(false) }

  async function remove(host: KnownSSHHost) {
    setBusy(true)
    setError('')
    try {
      if (!await requestConfirm({
        title: 'Remove saved host keys?',
        message: `Remove the saved keys for ${host.address}? A changed host key could indicate a man-in-the-middle attack. Verify the new fingerprint with the server owner before removing this entry or trusting a replacement.`,
        confirmLabel: 'Remove',
        destructive: true,
      })) return
      await RemoveKnownSSHHost(host.token)
      setHosts(await ListKnownSSHHosts())
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <PaletteDialog
      open={open}
      onClose={close}
      ariaLabel="Known hosts"
      overlayClassName="fixed inset-0 z-20 grid place-items-center bg-overlay px-4"
      panelClassName="w-full max-w-xl max-h-[calc(100dvh-32px)] overflow-auto rounded-lg border border-border bg-surface p-4 shadow-xl"
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          event.stopPropagation()
          close()
        }
      }}
      header={
        <div className="mb-4 flex items-center justify-between gap-2">
          <h2 className="font-semibold text-foreground-strong">Known hosts</h2>
          <button type="button" disabled={busy} className="rounded-md border border-border bg-elevated px-3 py-2 text-sm" onClick={close}>Close</button>
        </div>
      }
      body={
        <>
          {error && <p role="alert" className="mb-3 break-words text-sm text-term-red">{error}</p>}
          {!hosts.length && !error && <p className="text-sm text-foreground-subtle">No trusted hosts saved.</p>}
          <ul className="space-y-2">
            {hosts.map((host) => (
              <li key={host.token + host.fingerprint} className="space-y-1 rounded-md border border-border p-3">
                <div className="break-all font-semibold">{host.address}</div>
                <div className="text-xs text-foreground-subtle">{host.keyType}</div>
                <div className="break-all font-mono text-xs">{host.fingerprint}</div>
                <button type="button" disabled={busy} className="mt-2 rounded-md border border-border bg-elevated px-3 py-2 text-sm disabled:opacity-50" onClick={() => void remove(host)}>Remove</button>
              </li>
            ))}
          </ul>
        </>
      }
    />
  )
}
