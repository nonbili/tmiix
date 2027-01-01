import { errorMessage } from '../../lib/errors'
import { isMobile } from '../../lib/platform'
import { defaultSSHKeyName, selectedSSHIdentity } from '../../lib/sshIdentity'
import { useEffect, useState } from 'react'
import { useValue } from '@legendapp/state/react'
import { AddSSHServer } from '../../../bindings/tmiix/app'
import { SSHServer } from '../../../bindings/tmiix/models'
import { refreshSSHKeys, sshKeys$ } from '../../state/sshKeys'
import { refreshServers, servers$ } from '../../state/servers'
import { disconnectServer, loadServerSessions } from '../../state/sidebar'
import { PaletteDialog } from '../palette/PaletteDialog'

const inputClass = 'mt-1 w-full rounded-md border border-border bg-background px-3 py-2 text-sm'

export function SSHServerEditor() {
  const editor = useValue(sshKeys$.serverEditor)
  const keys = useValue(sshKeys$.items)
  const [server, setServer] = useState(() => SSHServer.createFrom({}))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!editor) return
    setServer(SSHServer.createFrom(editor.server ?? {}))
    setError('')
    void refreshSSHKeys().catch((err) => setError(errorMessage(err)))
  }, [editor])

  const close = () => { if (!busy) sshKeys$.serverEditor.set(null) }
  const identity = server.identityFile ?? ''
  const defaultKey = isMobile() ? defaultSSHKeyName(keys) : undefined
  const selected = selectedSSHIdentity(identity, keys, isMobile())

  const save = async () => {
    const host = server.host.trim()
    const name = server.name.trim() || host
    if (isMobile() && !server.user?.trim()) {
      setError('Enter the SSH username.')
      return
    }
    if (!editor?.server && servers$.items.peek().some((item) => item.name === name)) {
      setError(`A server named "${name}" already exists.`)
      return
    }
    setBusy(true)
    setError('')
    try {
      await AddSSHServer(SSHServer.createFrom({ ...server, host, name }))
      await refreshServers()
      await disconnectServer(name)
      sshKeys$.serverEditor.set(null)
      void loadServerSessions(name)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <PaletteDialog
      open={Boolean(editor)}
      onClose={close}
      ariaLabel="SSH server"
      overlayClassName="fixed inset-0 z-20 grid place-items-center bg-overlay px-4"
      panelClassName="w-full max-w-md max-h-[calc(100dvh-32px)] overflow-auto rounded-lg border border-border bg-surface p-4 shadow-xl"
      header={<h2 className="mb-3 font-semibold">{editor?.server ? 'Edit SSH server' : 'Add SSH server'}</h2>}
      body={
        <form className="space-y-3" onSubmit={(event) => { event.preventDefault(); void save() }}>
          <label className="block text-sm">Name<input className={inputClass} disabled={Boolean(editor?.server)} value={server.name} onChange={(event) => setServer({ ...server, name: event.target.value })} /></label>
          <label className="block text-sm">Host<input className={inputClass} required value={server.host} onChange={(event) => setServer({ ...server, host: event.target.value })} autoCapitalize="none" /></label>
          <label className="block text-sm">Username<input className={inputClass} value={server.user ?? ''} onChange={(event) => setServer({ ...server, user: event.target.value })} autoCapitalize="none" /></label>
          <label className="block text-sm">Port<input className={inputClass} type="number" min={1} max={65535} placeholder="22" value={server.port || ''} onChange={(event) => setServer({ ...server, port: Number(event.target.value) })} /></label>
          <label className="block text-sm">SSH key
            <select className={inputClass} value={selected} onChange={(event) => setServer({ ...server, identityFile: event.target.value })}>
              <option value="">{defaultKey ? `Default (${defaultKey})` : 'Default'}</option>
              {selected && !keys.some((key) => key.identityFile === selected) && <option value={selected}>{selected}</option>}
              {keys.map((key) => <option key={key.name} value={key.identityFile}>{key.name}</option>)}
            </select>
          </label>
          {error && <p role="alert" className="text-sm text-term-red break-words">{error}</p>}
          <div className="flex justify-end gap-2">
            <button type="button" onClick={close} disabled={busy} className="rounded-md border border-border px-3 py-2">Cancel</button>
            <button type="submit" disabled={busy} className="rounded-md bg-accent px-3 py-2 text-background">Save and connect</button>
          </div>
        </form>
      }
    />
  )
}
