import { errorMessage } from '../../lib/errors'
import { isMobile } from '../../lib/platform'
import { useEffect, useRef, useState } from 'react'
import { useValue } from '@legendapp/state/react'
import { ArrowRight, Pencil, Plus, Trash2, X } from 'lucide-react'
import { RemovePortForward, RestartPortForward, SavePortForward, StartPortForward, StopPortForward } from '../../../bindings/tmiix/app'
import { PortForward, type PortForwardStatus } from '../../../bindings/tmiix/models'
import { forwards$, refreshForwards } from '../../state/forwards'
import { getKnownServers, refreshServers, servers$ } from '../../state/servers'
import { requestConfirm } from '../../state/ui'
import { Button } from '../button/Button'
import { IconButton } from '../button/IconButton'
import { TextInput } from '../form/Field'
import { PaletteDialog } from '../palette/PaletteDialog'

// The remote end as a person would say it: 127.0.0.1 there is the server itself.
function remoteAddress(forward: PortForwardStatus) {
  const host = ['127.0.0.1', 'localhost'].includes(forward.remoteHost) ? forward.server : forward.remoteHost
  return `${host}:${forward.remotePort}`
}

function stateLabel(forward: PortForwardStatus) {
  if (!forward.running) return ''
  if (forward.connecting) return 'Connecting…'
  if (!forward.connected) return forward.retrying ? 'Reconnecting…' : 'Connects when used'
  if (forward.connections === 1) return '1 connection'
  if (forward.connections > 1) return `${forward.connections} connections`
  return ''
}

function Switch({ forward, label, onClick }: { forward: PortForwardStatus; label: string; onClick: () => void }) {
  const connecting = !forward.connected && (forward.connecting || forward.retrying)
  const track = !forward.running
    ? 'bg-border-strong'
    : connecting ? 'bg-term-yellow animate-pulse' : !forward.connected && forward.error ? 'bg-term-yellow' : 'bg-term-green'
  return (
    <button
      type="button"
      role="switch"
      aria-checked={forward.running}
      aria-label={label}
      title={forward.running ? 'Stop' : 'Start'}
      className={`relative h-[18px] w-8 shrink-0 cursor-pointer rounded-full border-0 transition-colors ${track}`}
      onClick={onClick}
    >
      <span className={`absolute top-[3px] left-[3px] h-3 w-3 rounded-full bg-background transition-transform ${forward.running ? 'translate-x-[14px]' : ''}`} />
    </button>
  )
}

interface RowProps {
  forward: PortForwardStatus
  onToggle: () => void
  onEdit: () => void
  onRemove: () => void
}

function ForwardRow({ forward, onToggle, onEdit, onRemove }: RowProps) {
  const local = `localhost:${forward.localPort}`
  const name = forward.name || local
  const state = stateLabel(forward)
  const mobile = isMobile()
  const iconSize = mobile ? 36 : 24
  const iconClass = 'rounded-[5px] text-foreground-subtle hover:bg-muted hover:text-foreground'
  return (
    <li className="group flex items-start gap-3 px-3 py-2.5">
      <div className="flex h-5 items-center">
        <Switch forward={forward} label={`Forward ${name}`} onClick={onToggle} />
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex min-h-5 items-center gap-2">
          <span className={`min-w-0 truncate text-sm ${forward.running ? 'text-foreground-strong' : 'text-foreground-muted'}`}>{name}</span>
          {forward.autoStart && !mobile && (
            <span className="shrink-0 text-[10px] uppercase tracking-[0.08em] text-foreground-subtle" title="Starts when Tmiix opens">Auto</span>
          )}
        </div>
        <div className="mt-0.5 flex flex-wrap items-center gap-x-1.5 text-[11px] text-foreground-muted">
          {forward.name && <span>{local}</span>}
          <ArrowRight size={10} className="shrink-0" aria-label="to" />
          <span className="break-all">{remoteAddress(forward)}</span>
          {state && <span>· {state}</span>}
        </div>
        {forward.error && <p className="mt-1 break-words text-[11px] leading-[1.5] text-term-red">{forward.error}</p>}
      </div>
      <div className={`flex items-center ${mobile ? '' : 'opacity-0 transition-opacity duration-[120ms] group-hover:opacity-100 group-focus-within:opacity-100'}`}>
        <IconButton icon={<Pencil size={13} />} size={iconSize} className={iconClass} title="Edit" aria-label={`Edit ${name}`} onClick={onEdit} />
        <IconButton icon={<Trash2 size={13} />} size={iconSize} className={`${iconClass} hover:text-term-red`} title="Remove" aria-label={`Remove ${name}`} onClick={onRemove} />
      </div>
    </li>
  )
}

interface FormProps {
  server: string
  forward?: PortForwardStatus
  onSave: (next: PortForward) => Promise<void>
  onCancel?: () => void
}

function ForwardForm({ server, forward, onSave, onCancel }: FormProps) {
  const [name, setName] = useState(forward?.name ?? '')
  const [remoteHost, setRemoteHost] = useState(forward?.remoteHost ?? '127.0.0.1')
  const [remotePort, setRemotePort] = useState(String(forward?.remotePort ?? ''))
  const [localPort, setLocalPort] = useState(String(forward?.localPort ?? ''))
  const [autoStart, setAutoStart] = useState(!!forward?.autoStart)
  const [otherHost, setOtherHost] = useState(remoteHost !== '127.0.0.1')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const formRef = useRef<HTMLFormElement | null>(null)
  useEffect(() => {
    formRef.current?.scrollIntoView({ block: 'nearest' })
  }, [otherHost, error])
  const mobile = isMobile()
  const inputClass = mobile ? 'h-9 text-sm' : ''
  const buttonClass = mobile ? 'h-9 px-4 text-sm' : ''

  async function submit() {
    setSaving(true)
    setError('')
    try {
      await onSave(PortForward.createFrom({
        id: forward?.id ?? '',
        name,
        server,
        localPort: Number(localPort || remotePort),
        remoteHost,
        remotePort: Number(remotePort),
        autoStart,
      }))
    } catch (err) {
      setError(errorMessage(err))
      setSaving(false)
    }
  }

  const labelClass = 'block min-w-0 text-[11px] text-foreground-subtle'
  return (
    <form ref={formRef} className="space-y-3 bg-background/40 p-3" onSubmit={(event) => { event.preventDefault(); void submit() }}>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-[96px_96px_1fr]">
        <label className={labelClass}>
          <span className="mb-1 block">Server port</span>
          <TextInput autoFocus className={inputClass} required inputMode="numeric" pattern="[0-9]+" title="A port number" placeholder="3000" value={remotePort} onChange={(event) => setRemotePort(event.target.value)} />
        </label>
        <label className={labelClass}>
          <span className="mb-1 block">Local port</span>
          <TextInput className={inputClass} inputMode="numeric" pattern="[0-9]+" title="A port number" placeholder={remotePort || 'Same'} value={localPort} onChange={(event) => setLocalPort(event.target.value)} />
        </label>
        <label className={`${labelClass} col-span-2 sm:col-span-1`}>
          <span className="mb-1 block">Name</span>
          <TextInput className={inputClass} placeholder="Optional" value={name} onChange={(event) => setName(event.target.value)} />
        </label>
      </div>
      {otherHost ? (
        <label className={labelClass}>
          <span className="mb-1 block">Host, as seen from {server}</span>
          <TextInput autoFocus={!forward} className={inputClass} required autoCapitalize="none" spellCheck={false} value={remoteHost} onChange={(event) => setRemoteHost(event.target.value)} />
        </label>
      ) : (
        <button type="button" className={`block cursor-pointer border-0 bg-transparent p-0 text-left text-[11px] text-foreground-subtle underline decoration-border-strong underline-offset-2 hover:text-foreground ${mobile ? 'py-2' : ''}`} onClick={() => setOtherHost(true)}>
          Reach another host through {server}
        </button>
      )}
      {error && <p role="alert" className="break-words text-[11px] leading-[1.5] text-term-red">{error}</p>}
      <div className="flex flex-wrap items-center justify-between gap-2">
        {mobile ? <span /> : (
          <label className="flex cursor-pointer items-center gap-2 text-xs text-foreground">
            <input type="checkbox" className="m-0 accent-accent" checked={autoStart} onChange={(event) => setAutoStart(event.target.checked)} />
            Start when Tmiix opens
          </label>
        )}
        <div className="flex gap-2">
          {onCancel && <Button className={buttonClass} onClick={onCancel}>Cancel</Button>}
          <Button type="submit" variant="primary" className={`${buttonClass} disabled:opacity-50`} disabled={saving}>{forward ? 'Save' : 'Add and start'}</Button>
        </div>
      </div>
    </form>
  )
}

export function PortForwardsDialog() {
  const server = useValue(forwards$.dialogServer)
  const all = useValue(forwards$.items)
  // The ID of the forward being edited, or 'new'.
  const [form, setForm] = useState<string | null>(null)
  const [error, setError] = useState('')
  const serversLoaded = useValue(servers$.loaded)
  useValue(servers$.items)
  useValue(servers$.configHosts)

  const close = () => forwards$.dialogServer.set(null)

  useEffect(() => {
    if (!server) return
    setError('')
    setForm(null)
    void refreshServers()
    void refreshForwards().catch((err) => setError(errorMessage(err)))
  }, [server])

  useEffect(() => {
    if (!server) return
    const onKeyDown = (event: KeyboardEvent) => {
      // A dialog above this one handles its own Escape.
      if (event.key !== 'Escape' || event.defaultPrevented || document.querySelectorAll('[role="dialog"]').length > 1) return
      event.preventDefault()
      if (form) setForm(null)
      else close()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [server, form])

  if (!server) return null
  const forwards = all.filter((forward) => forward.server === server)
  // A host can be renamed in or removed from ~/.ssh/config. Its forwards still
  // hold their local ports, and no server in the sidebar leads to them.
  const known = new Set(getKnownServers().map((item) => item.name))
  const orphans = serversLoaded ? all.filter((forward) => forward.server !== server && !known.has(forward.server)) : []

  async function run(id: string, action: () => Promise<unknown>) {
    const forServer = server
    setError('')
    let failure: unknown
    try {
      await action()
    } catch (err) {
      failure = err
    }
    await refreshForwards().catch(() => {})
    // The row shows the error of its forward. The dialog may also have moved on.
    if (!failure || forwards$.dialogServer.peek() !== forServer) return
    if (!forwards$.items.peek().find((forward) => forward.id === id)?.error) setError(errorMessage(failure))
  }

  const toggle = (forward: PortForwardStatus) =>
    void run(forward.id, () => forward.running ? StopPortForward(forward.id) : StartPortForward(forward.id))

  async function save(next: PortForward, previous?: PortForwardStatus) {
    const saved = await SavePortForward(next)
    setForm(null)
    // A running forward keeps its old address until it starts again.
    const moved = previous && (previous.localPort !== saved.localPort || previous.remoteHost !== saved.remoteHost || previous.remotePort !== saved.remotePort)
    void run(saved.id, async () => {
      if (!previous) await StartPortForward(saved.id)
      else if (moved) await RestartPortForward(saved.id)
    })
  }

  const adopt = (forward: PortForwardStatus) => void run(forward.id, async () => {
    await SavePortForward(PortForward.createFrom({
      id: forward.id,
      name: forward.name,
      server: server ?? '',
      localPort: forward.localPort,
      remoteHost: forward.remoteHost,
      remotePort: forward.remotePort,
      autoStart: forward.autoStart,
    }))
    await RestartPortForward(forward.id)
  })

  async function remove(forward: PortForwardStatus) {
    const local = `localhost:${forward.localPort}`
    if (!await requestConfirm({
      title: 'Remove port forward?',
      message: `${forward.name ? `${forward.name} (${local})` : local} will stop and leave this list.`,
      confirmLabel: 'Remove',
      destructive: true,
    })) return
    await run(forward.id, () => RemovePortForward(forward.id))
  }

  return (
    <PaletteDialog
      open
      onClose={close}
      ariaLabel="Port forwards"
      overlayClassName="fixed inset-0 z-20 grid place-items-center bg-overlay px-4 backdrop-blur-sm"
      panelClassName="relative w-full max-w-[520px] max-h-[calc(100dvh-32px)] flex flex-col overflow-hidden rounded-[8px] border border-border/90 bg-surface shadow-[0_20px_50px_rgba(0,0,0,0.42)] animate-in fade-in zoom-in duration-200"
      header={
        <div className="flex shrink-0 items-center justify-between gap-3 px-5 pt-4 pb-3">
          <h2 className="min-w-0 truncate text-base font-semibold text-foreground-strong">
            Port forwards <span className="font-normal text-foreground-subtle">{server}</span>
          </h2>
          <IconButton icon={<X size={14} strokeWidth={1.8} />} size={isMobile() ? 36 : 26} className="rounded-[5px] text-foreground-subtle hover:bg-muted hover:text-foreground" aria-label="Close" onClick={close} />
        </div>
      }
      body={
        <div className="min-h-0 overflow-y-auto px-5 pb-5 [scrollbar-color:var(--color-border-strong)_transparent] [scrollbar-width:thin]">
          {!forwards.length && (
            <p className="mb-3 text-xs leading-relaxed text-foreground-subtle">
              Open a port of {server} on this device. Forward port 3000, and localhost:3000 here reaches the program there.
            </p>
          )}
          {error && <p role="alert" className="mb-3 break-words text-xs leading-relaxed text-term-red">{error}</p>}
          <div className="overflow-hidden rounded-[6px] border border-border divide-y divide-border/60">
            {!!forwards.length && (
              <ul className="m-0 list-none divide-y divide-border/60 p-0">
                {forwards.map((forward) => form === forward.id ? (
                  <li key={forward.id}>
                    <ForwardForm server={server} forward={forward} onSave={(next) => save(next, forward)} onCancel={() => setForm(null)} />
                  </li>
                ) : (
                  <ForwardRow key={forward.id} forward={forward} onToggle={() => toggle(forward)} onEdit={() => setForm(forward.id)} onRemove={() => void remove(forward)} />
                ))}
              </ul>
            )}
            {form === 'new' || !forwards.length ? (
              <ForwardForm key="new" server={server} onSave={(next) => save(next)} onCancel={forwards.length ? () => setForm(null) : undefined} />
            ) : (
              <button type="button" className={`flex w-full cursor-pointer items-center gap-3 border-0 bg-transparent px-3 text-left text-xs text-foreground-subtle transition-colors hover:bg-muted hover:text-foreground focus-visible:-outline-offset-2 ${isMobile() ? 'h-11' : 'h-9'}`} onClick={() => setForm('new')}>
                <span className="flex w-8 justify-center"><Plus size={14} /></span>
                Add a port
              </button>
            )}
          </div>
          {!!orphans.length && (
            <section className="mt-4">
              <h3 className="mb-1.5 text-[11px] uppercase tracking-[0.08em] text-foreground-subtle">Server not found</h3>
              <ul className="m-0 list-none divide-y divide-border/60 rounded-[6px] border border-border p-0">
                {orphans.map((forward) => (
                  <li key={forward.id} className="flex items-center gap-2 px-3 py-2">
                    <div className="min-w-0 flex-1 text-[11px] text-foreground-muted">
                      {forward.name && <div className="truncate text-sm">{forward.name}</div>}
                      <span className="break-all">localhost:{forward.localPort} → {remoteAddress(forward)}</span>
                    </div>
                    <Button onClick={() => adopt(forward)}>Move to {server}</Button>
                    <IconButton icon={<Trash2 size={13} />} size={isMobile() ? 36 : 24} className="rounded-[5px] text-foreground-subtle hover:bg-muted hover:text-term-red" title="Remove" aria-label={`Remove ${forward.name || `localhost:${forward.localPort}`}`} onClick={() => void remove(forward)} />
                  </li>
                ))}
              </ul>
            </section>
          )}
          {isMobile() && !!forwards.length && (
            <p className="mt-3 text-[11px] leading-relaxed text-foreground-subtle">
              Forwards keep running in the background and after an automatic lock. Locking by hand stops them.
            </p>
          )}
        </div>
      }
    />
  )
}
