import { useEffect, useState } from 'react'
import { useValue } from '@legendapp/state/react'
import {
  CreateSSHKey, DeleteSSHKey, ExportSSHPublicKey, ImportSSHKeyFile, ImportSSHKeyText, ShareSSHPublicKey,
} from '../../../bindings/tmiix/app'
import type { SSHKeyInfo } from '../../../bindings/tmiix/models'
import { isAndroid } from '../../lib/platform'
import { ClipboardGetText, ClipboardSetText } from '../../lib/runtime'
import { refreshSSHKeys, sshKeys$ } from '../../state/sshKeys'
import { showToast } from '../../state/toasts'
import { requestConfirm } from '../../state/ui'
import { PaletteDialog } from '../palette/PaletteDialog'

const actionClass = 'rounded-md border border-border bg-elevated px-3 py-2 text-sm disabled:opacity-50'
const inputClass = 'mt-1 w-full rounded-md border border-border bg-background px-3 py-2 text-sm'

export function SSHKeyManager() {
  const open = useValue(sshKeys$.managerOpen)
  const keys = useValue(sshKeys$.items)
  const [mode, setMode] = useState<'create' | 'file' | 'paste' | null>(null)
  const [name, setName] = useState('')
  const [passphrase, setPassphrase] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (open) void refreshSSHKeys().catch((err) => setError(String(err)))
  }, [open])

  const choose = (next: typeof mode) => {
    setMode(next)
    setName('')
    setPassphrase('')
    setConfirmation('')
    setText('')
    setError('')
  }

  // Locking the app also closes the manager. Never keep a typed key or
  // passphrase around.
  useEffect(() => {
    if (!open) choose(null)
  }, [open])

  const close = () => {
    if (busy) return
    sshKeys$.managerOpen.set(false)
  }

  const act = async (run: () => Promise<void>) => {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      await run()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const save = () => act(async () => {
    const keyName = name.trim()
    if (!keyName) throw new Error('Enter a key name.')
    if (mode === 'create' && passphrase !== confirmation) throw new Error('Passphrases do not match.')
    const existing = keys.find((key) => key.name === keyName)
    const replace = existing !== undefined
    if (existing && !await requestConfirm({
      title: 'Replace SSH key?',
      message: 'The existing private key will be replaced. Servers that use it may lose access.',
      confirmLabel: 'Replace',
      destructive: true,
    })) return
    if (mode === 'create') await CreateSSHKey(keyName, passphrase, replace)
    else if (mode === 'paste') await ImportSSHKeyText(keyName, text, replace)
    else if (!await ImportSSHKeyFile(keyName, replace)) return
    choose(null)
    await refreshSSHKeys()
  })

  const remove = (key: SSHKeyInfo) => act(async () => {
    const references = key.referencedBy.length ? ` Servers using this key: ${key.referencedBy.join(', ')}.` : ''
    if (!await requestConfirm({
      title: 'Delete SSH key?',
      message: `Delete “${key.name}”?${references}`,
      confirmLabel: 'Delete',
      destructive: true,
    })) return
    await DeleteSSHKey(key.name)
    await refreshSSHKeys()
  })

  return (
    <PaletteDialog
      open={open}
      onClose={close}
      ariaLabel="SSH keys"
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
          <h2 className="font-semibold text-foreground-strong">SSH keys</h2>
          <button className={actionClass} type="button" onClick={close} disabled={busy}>Close</button>
        </div>
      }
      body={
        <>
          {error && <p role="alert" className="mb-3 break-words text-sm text-term-red">{error}</p>}
          <div className="flex flex-wrap gap-2">
            <button className={actionClass} type="button" disabled={busy} onClick={() => choose('create')}>Create key</button>
            <button className={actionClass} type="button" disabled={busy} onClick={() => choose('file')}>Import file</button>
            <button className={actionClass} type="button" disabled={busy} onClick={() => choose('paste')}>Import text</button>
          </div>
          {mode && (
            <form className="mt-4 space-y-2 border-t border-border pt-3" onSubmit={(event) => { event.preventDefault(); void save() }}>
              <label className="block text-sm">Key name<input className={inputClass} required value={name} onChange={(event) => setName(event.target.value)} autoCapitalize="none" /></label>
              {mode === 'create' && (
                <>
                  <label className="block text-sm">Passphrase (optional)<input type="password" className={inputClass} value={passphrase} onChange={(event) => setPassphrase(event.target.value)} autoComplete="new-password" /></label>
                  <label className="block text-sm">Confirm passphrase<input type="password" className={inputClass} value={confirmation} onChange={(event) => setConfirmation(event.target.value)} autoComplete="new-password" /></label>
                </>
              )}
              {mode === 'paste' && (
                <>
                  <label className="block text-sm">Private key text<textarea className={inputClass} rows={3} value={text} onChange={(event) => setText(event.target.value)} required spellCheck={false} autoCapitalize="none" /></label>
                  <button className={actionClass} type="button" disabled={busy} onClick={() => void act(async () => setText(await ClipboardGetText()))}>Paste from clipboard</button>
                </>
              )}
              <div className="flex flex-wrap gap-2">
                <button className={actionClass} type="submit" disabled={busy}>{mode === 'create' ? 'Generate' : mode === 'file' ? 'Choose file' : 'Import key'}</button>
                <button className={actionClass} type="button" disabled={busy} onClick={() => choose(null)}>Cancel</button>
              </div>
            </form>
          )}
          <ul className="mt-4 space-y-3">
            {keys.map((key) => (
              <li key={key.name} className="space-y-2 rounded-md border border-border p-3">
                <div className="break-all text-sm font-semibold">{key.name}</div>
                <div className="break-all text-xs text-foreground-subtle">{key.keyType || 'Unknown type'} · {key.encrypted ? 'Encrypted' : 'Unencrypted'}{key.comment && ` · ${key.comment}`}</div>
                <div className="break-all font-mono text-xs">{key.fingerprint || 'Public fingerprint unavailable'}</div>
                <div className="flex flex-wrap gap-2">
                  <button className={actionClass} type="button" disabled={busy} onClick={() => void act(async () => {
                    await ClipboardSetText(await ExportSSHPublicKey(key.name))
                    showToast('success', 'Public key copied')
                  })}>Copy public key</button>
                  {isAndroid() && <button className={actionClass} type="button" disabled={busy} onClick={() => void act(() => ShareSSHPublicKey(key.name))}>Share</button>}
                  <button className={actionClass} type="button" disabled={busy} onClick={() => void remove(key)}>Delete</button>
                </div>
              </li>
            ))}
          </ul>
        </>
      }
    />
  )
}
