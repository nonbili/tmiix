import { errorMessage } from '../../lib/errors'
import { useEffect, useState } from 'react'
import { useValue } from '@legendapp/state/react'
import { ArrowLeft, ChevronDown, ClipboardPaste, Copy, KeyRound, Plus, Share2, Trash2, TriangleAlert, X } from 'lucide-react'
import {
  CreateSSHKey, DeleteSSHKey, DisableBiometricUnlock, ExportSSHPublicKey, ImportSSHKeyFile, ImportSSHKeyText,
  ShareSSHPublicKey,
} from '../../../bindings/tmiix/app'
import type { SSHKeyInfo } from '../../../bindings/tmiix/models'
import { isAndroid } from '../../lib/platform'
import { ClipboardGetText, ClipboardSetText } from '../../lib/runtime'
import { sshKeyTypeLabel } from '../../lib/sshKeyType'
import { refreshSSHKeys, sshKeys$ } from '../../state/sshKeys'
import { showToast } from '../../state/toasts'
import { requestConfirm } from '../../state/ui'
import { Button } from '../button/Button'
import { IconButton } from '../button/IconButton'
import { PaletteDialog } from '../palette/PaletteDialog'

type Mode = 'create' | 'file' | 'paste'

const modes: Array<{ mode: Mode; label: string }> = [
  { mode: 'create', label: 'Generate' },
  { mode: 'file', label: 'File' },
  { mode: 'paste', label: 'Paste' },
]

const fieldClass = 'w-full rounded-[6px] border border-border bg-elevated px-2.5 py-2 text-[13px] text-foreground-strong outline-0 focus:border-accent-muted'
const iconButtonClass = 'rounded-[6px] text-foreground-subtle hover:bg-muted hover:text-foreground-strong disabled:opacity-50'

export function SSHKeyManager() {
  const open = useValue(sshKeys$.managerOpen)
  const keys = useValue(sshKeys$.items)
  const [mode, setMode] = useState<Mode | null>(null)
  const [expanded, setExpanded] = useState('')
  const [added, setAdded] = useState('')
  const [name, setName] = useState('')
  const [passphrase, setPassphrase] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  // Fingers need larger targets than a mouse pointer.
  const android = isAndroid()
  const buttonClass = `inline-flex items-center justify-center gap-1.5 disabled:opacity-50 ${android ? 'h-10! px-3.5! text-[13px]!' : 'h-8!'}`
  const iconSize = android ? 40 : 30

  useEffect(() => {
    if (open) void refreshSSHKeys().catch((err) => setError(errorMessage(err)))
  }, [open])

  const choose = (next: Mode | null) => {
    setMode(next)
    setPassphrase('')
    setConfirmation('')
    setText('')
    setError('')
    if (!next) setName('')
  }

  // Locking the app also closes the manager. Never keep a typed key or
  // passphrase around.
  useEffect(() => {
    if (open) return
    choose(null)
    setExpanded('')
    setAdded('')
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
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const save = () => act(async () => {
    const keyName = name.trim()
    if (!keyName) throw new Error('Enter a key name.')
    if (mode === 'create' && passphrase && passphrase !== confirmation) throw new Error('Passphrases do not match.')
    const replace = keys.some((key) => key.name === keyName)
    if (replace && !await requestConfirm({
      title: 'Replace SSH key?',
      message: 'The existing private key will be replaced. Servers that use it may lose access.',
      confirmLabel: 'Replace',
      destructive: true,
    })) return
    if (mode === 'create') await CreateSSHKey(keyName, passphrase, replace)
    else if (mode === 'paste') await ImportSSHKeyText(keyName, text, replace)
    else if (!await ImportSSHKeyFile(keyName, replace)) return
    choose(null)
    // The app may have locked while a file picker was open.
    if (!sshKeys$.managerOpen.peek()) return
    setExpanded(keyName)
    setAdded(keyName)
    await refreshSSHKeys()
  })

  const copy = (key: SSHKeyInfo) => act(async () => {
    await ClipboardSetText(await ExportSSHPublicKey(key.name))
    showToast('success', 'Public key copied')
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

  const list = keys.length === 0 ? (
    <div className="flex flex-col items-center px-4 py-8 text-center">
      <KeyRound size={28} strokeWidth={1.5} className="mb-3 text-foreground-subtle" />
      <p className="text-sm text-foreground-strong">No SSH keys yet</p>
      <p className="mt-1 mb-5 max-w-[320px] text-xs leading-relaxed text-foreground-muted">
        Generate a key on this device, or import one you already use.
      </p>
      <div className="flex gap-2">
        <Button className={buttonClass} onClick={() => choose('file')}>Import</Button>
        <Button className={buttonClass} variant="primary" onClick={() => choose('create')}>Generate key</Button>
      </div>
    </div>
  ) : (
    <ul className="divide-y divide-border/60 rounded-[6px] border border-border">
      {keys.map((key) => {
        const isExpanded = expanded === key.name
        return (
          <li key={key.name}>
            <div className="flex items-center pr-1.5">
              <button
                type="button"
                aria-expanded={isExpanded}
                className="flex min-w-0 flex-1 items-center gap-2.5 px-3 py-2.5 text-left"
                onClick={() => {
                  setExpanded(isExpanded ? '' : key.name)
                  setAdded('')
                }}
              >
                <ChevronDown size={14} className={`shrink-0 text-foreground-subtle transition-transform ${isExpanded ? '' : '-rotate-90'}`} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[13px] font-semibold text-foreground-strong">{key.name}</span>
                  <span className="mt-0.5 block text-xs text-foreground-muted">
                    {sshKeyTypeLabel(key.keyType)}
                    {' · '}
                    {key.encrypted
                      ? key.biometricUnlock ? 'Biometric unlock' : 'Passphrase'
                      : <span className="text-term-yellow">No passphrase</span>}
                  </span>
                  {key.referencedBy.length > 0 && (
                    <span className="mt-0.5 block truncate text-xs text-foreground-subtle">Used by {key.referencedBy.join(', ')}</span>
                  )}
                </span>
              </button>
              {!isExpanded && (
                <IconButton
                  icon={<Copy size={15} strokeWidth={1.8} />}
                  size={iconSize}
                  title="Copy public key"
                  aria-label={`Copy public key of ${key.name}`}
                  className={iconButtonClass}
                  disabled={busy}
                  onClick={() => void copy(key)}
                />
              )}
            </div>
            {isExpanded && (
              <div className="space-y-3 px-3 pt-0.5 pb-3 pl-9">
                {added === key.name && (
                  <p className="rounded-[6px] bg-accent-soft px-2.5 py-2 text-xs leading-relaxed text-foreground">
                    Copy the public key and add it to <code>~/.ssh/authorized_keys</code> on your server.
                  </p>
                )}
                {!key.encrypted && (
                  <p className="flex gap-2 text-xs leading-relaxed text-foreground-muted">
                    <TriangleAlert size={14} className="mt-0.5 shrink-0 text-term-yellow" />
                    Anyone who can open this app can connect with this key.
                  </p>
                )}
                <dl className="space-y-2 text-xs">
                  <div>
                    <dt className="text-foreground-subtle">SHA256 fingerprint</dt>
                    <dd className="mt-0.5 break-all text-foreground">{key.fingerprint.replace(/^SHA256:/, '') || 'Unavailable'}</dd>
                  </div>
                  {key.comment && (
                    <div>
                      <dt className="text-foreground-subtle">Comment</dt>
                      <dd className="mt-0.5 break-all text-foreground">{key.comment}</dd>
                    </div>
                  )}
                </dl>
                {key.biometricUnlock && (
                  <div className="flex items-center justify-between gap-3 text-xs">
                    <span className="text-foreground">
                      Biometric unlock
                      <span className="block text-foreground-subtle">Off means typing the passphrase.</span>
                    </span>
                    <button
                      type="button"
                      role="switch"
                      aria-checked
                      aria-label="Biometric unlock"
                      disabled={busy}
                      className="flex h-6 w-10 shrink-0 items-center justify-end rounded-full bg-accent p-0.5 disabled:opacity-50"
                      onClick={() => void act(async () => {
                        await DisableBiometricUnlock(key.name)
                        await refreshSSHKeys()
                      })}
                    >
                      <span className="h-5 w-5 rounded-full bg-background" />
                    </button>
                  </div>
                )}
                <div className="flex items-center gap-2">
                  <Button className={buttonClass} disabled={busy} aria-label="Copy public key" onClick={() => void copy(key)}>
                    <Copy size={13} /> Copy<span className="-ml-1.5 hidden whitespace-pre min-[440px]:inline"> public key</span>
                  </Button>
                  {android && (
                    <Button className={buttonClass} disabled={busy} onClick={() => void act(() => ShareSSHPublicKey(key.name))}>
                      <Share2 size={13} /> Share
                    </Button>
                  )}
                  <IconButton
                    icon={<Trash2 size={15} strokeWidth={1.8} />}
                    size={iconSize}
                    title="Delete key"
                    aria-label={`Delete ${key.name}`}
                    className="ml-auto rounded-[6px] text-term-red hover:bg-term-red/10 disabled:opacity-50"
                    disabled={busy}
                    onClick={() => void remove(key)}
                  />
                </div>
              </div>
            )}
          </li>
        )
      })}
    </ul>
  )

  const form = mode && (
    <form className="space-y-3" onSubmit={(event) => { event.preventDefault(); void save() }}>
      <div className="grid grid-cols-3 gap-1 rounded-[6px] border border-border bg-background p-1" role="tablist">
        {modes.map((item) => (
          <button
            key={item.mode}
            type="button"
            role="tab"
            aria-selected={mode === item.mode}
            disabled={busy}
            className={`rounded-[4px] text-xs transition-colors ${android ? 'h-9' : 'h-7'} ${
              mode === item.mode ? 'bg-elevated font-medium text-foreground-strong' : 'text-foreground-muted hover:text-foreground'
            }`}
            onClick={() => { if (mode !== item.mode) choose(item.mode) }}
          >
            {item.label}
          </button>
        ))}
      </div>
      <label className="block text-xs text-foreground-muted">
        Name
        <input
          className={`mt-1 ${fieldClass}`}
          required
          autoFocus
          placeholder={mode === 'create' ? 'id_ed25519' : 'my-key'}
          value={name}
          onChange={(event) => setName(event.target.value)}
          autoCapitalize="none"
          autoComplete="off"
          spellCheck={false}
        />
      </label>
      {mode === 'create' && (
        <>
          <label className="block text-xs text-foreground-muted">
            Passphrase
            <input type="password" className={`mt-1 ${fieldClass}`} value={passphrase} onChange={(event) => setPassphrase(event.target.value)} autoComplete="new-password" />
          </label>
          {passphrase ? (
            <label className="block text-xs text-foreground-muted">
              Confirm passphrase
              <input type="password" className={`mt-1 ${fieldClass}`} value={confirmation} onChange={(event) => setConfirmation(event.target.value)} autoComplete="new-password" />
            </label>
          ) : (
            <p className="text-xs leading-relaxed text-foreground-subtle">
              Recommended. Without one, anyone who can open this app can connect with this key.
            </p>
          )}
        </>
      )}
      {mode === 'file' && (
        <p className="text-xs leading-relaxed text-foreground-subtle">
          Pick the private key file, not the one ending in .pub. tmiix keeps its own copy.
        </p>
      )}
      {mode === 'paste' && (
        <div className="text-xs text-foreground-muted">
          <div className="flex items-center justify-between">
            <label htmlFor="ssh-key-text">Private key</label>
            <button
              type="button"
              disabled={busy}
              className={`inline-flex items-center gap-1.5 text-accent disabled:opacity-50 ${android ? 'h-9' : 'h-6'}`}
              onClick={() => void act(async () => setText(await ClipboardGetText()))}
            >
              <ClipboardPaste size={13} /> Paste
            </button>
          </div>
          <textarea
            id="ssh-key-text"
            className={`resize-none ${fieldClass}`}
            rows={5}
            placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
            value={text}
            onChange={(event) => setText(event.target.value)}
            required
            spellCheck={false}
            autoCapitalize="none"
          />
        </div>
      )}
      <div className="flex justify-end pt-1">
        <Button type="submit" variant="primary" className={buttonClass} disabled={busy}>
          {mode === 'create' ? 'Generate key' : mode === 'file' ? 'Choose file…' : 'Import key'}
        </Button>
      </div>
    </form>
  )

  return (
    <PaletteDialog
      open={open}
      onClose={close}
      ariaLabel="SSH keys"
      overlayClassName="fixed inset-0 z-20 grid place-items-center bg-overlay backdrop-blur-sm px-4"
      panelClassName="w-full max-w-[480px] max-h-[calc(100dvh-32px)] flex flex-col overflow-hidden rounded-[8px] border border-border/90 bg-surface shadow-[0_20px_50px_rgba(0,0,0,0.42)]"
      onKeyDown={(event) => {
        if (event.key !== 'Escape') return
        event.stopPropagation()
        if (!mode) close()
        else if (!busy) choose(null)
      }}
      header={
        <div className="flex shrink-0 items-center gap-1 px-4 pt-3 pb-2">
          {mode && (
            <IconButton
              icon={<ArrowLeft size={16} strokeWidth={1.8} />}
              size={iconSize}
              className={`-ml-2 ${iconButtonClass}`}
              aria-label="Back"
              disabled={busy}
              onClick={() => choose(null)}
            />
          )}
          <h2 className="flex-1 text-base font-semibold text-foreground-strong">{mode ? 'Add SSH key' : 'SSH keys'}</h2>
          {!mode && keys.length > 0 && (
            <Button className={buttonClass} disabled={busy} onClick={() => choose('create')}>
              <Plus size={14} /> Add
            </Button>
          )}
          <IconButton
            icon={<X size={16} strokeWidth={1.8} />}
            size={iconSize}
            className={`-mr-2 ${iconButtonClass}`}
            aria-label="Close"
            disabled={busy}
            onClick={close}
          />
        </div>
      }
      body={
        <div className="min-h-0 overflow-y-auto px-4 pt-1 pb-4">
          {error && (
            <p role="alert" className="mb-3 rounded-[6px] bg-term-red/10 px-2.5 py-2 text-xs leading-relaxed break-words text-term-red">{error}</p>
          )}
          {form || list}
        </div>
      }
    />
  )
}
