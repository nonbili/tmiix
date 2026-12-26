import { sshKeys$ } from '../../state/sshKeys'
import { isMobile } from '../../lib/platform'
import { useValue } from '@legendapp/state/react'
import { ArrowLeftRight, Pencil, RefreshCw } from 'lucide-react'
import * as main from '../../../bindings/tmiix/models'
import { remoteKey } from '../../lib/session'
import { useContextMenu } from '../../lib/useContextMenu'
import { forwards$, openForwards } from '../../state/forwards'
import { sessions$ } from '../../state/sessions'
import {
  disconnectServer,
  loadServerSessions,
  removeServer,
  sidebar$,
  toggleServer,
  updateServerAutoConnect,
  updateServerColor,
} from '../../state/sidebar'
import {
  attachRemote,
  getActiveRemote,
  getRemoteAttached,
  killRemoteSession,
  openRemoteShell,
  tabs$,
} from '../../state/tabs'
import { IconButton } from '../button/IconButton'
import { SidebarSectionHeader } from './SidebarSectionHeader'
import { SidebarSectionMenu, type SectionMenuItem } from './SidebarSectionMenu'
import { SidebarSessionRow } from './SidebarSessionRow'

interface SidebarServerSectionProps {
  server: main.SSHServer
}

export function SidebarServerSection({ server }: SidebarServerSectionProps) {
  const nativeSSH = useValue(sshKeys$.enabled)
  const state = useValue(sidebar$.servers[server.name])
  const remoteSessions = useValue(sessions$.remote)
  const forwarding = useValue(() => forwards$.items.get().some((f) => f.server === server.name && f.running))
  useValue(tabs$.items)
  const menu = useContextMenu()

  const expanded = state?.expanded ?? false
  const srvSessions = remoteSessions[server.name] ?? []
  const count = srvSessions.length
  const connected = state?.state === 'loaded'
  const remoteAttached = getRemoteAttached()
  const activeRemote = getActiveRemote()

  const status = connected
    ? 'connected'
    : state?.state === 'error'
      ? 'error'
      : state?.state === 'loading'
        ? 'loading'
        : 'idle'

  const items: SectionMenuItem[] = [
    ...(nativeSSH
      ? [
          { kind: 'button' as const, label: 'Edit server', onClick: () => sshKeys$.serverEditor.set({ server }) },
          { kind: 'button' as const, label: 'Port forwards', onClick: () => openForwards(server.name) },
        ]
      : []),
    {
      kind: 'button',
      label: 'Open Shell',
      onClick: () => {
        void openRemoteShell(server.name)
        if (!connected) void loadServerSessions(server.name)
      },
    },
    ...(status !== 'connected' && status !== 'loading'
      ? [{ kind: 'button' as const, label: 'Connect', onClick: () => void loadServerSessions(server.name) }]
      : []),
    ...(status === 'connected' || status === 'error'
      ? [{ kind: 'button' as const, label: 'Disconnect', onClick: () => disconnectServer(server.name) }]
      : []),
    {
      kind: 'toggle',
      label: 'Auto Connect',
      checked: !!server.autoConnect,
      onChange: (checked) => void updateServerAutoConnect(server, checked),
    },
    {
      kind: 'colors',
      value: server.color || undefined,
      onChange: (color) => void updateServerColor(server, color),
    },
    ...(status === 'idle' || status === 'error'
      ? [{ kind: 'button' as const, label: 'Remove', onClick: () => void removeServer(server.name), danger: true }]
      : []),
  ]

  return (
    <div>
      <SidebarSectionHeader
        title={server.name}
        expanded={expanded}
        count={connected ? count : undefined}
        color={server.color || undefined}
        status={status}
        titleTooltip={
          state?.state === 'error'
            ? `${serverTooltip(server)} — ${state.error ?? 'connection failed'}`
            : connected
              ? `${serverTooltip(server)} — connected`
              : serverTooltip(server)
        }
        borderedTop
        onToggle={() => toggleServer(server.name)}
        onContextMenu={menu.onContextMenu}
        onRefresh={
          state?.state === undefined || state?.state === 'idle'
            ? () => void loadServerSessions(server.name)
            : undefined
        }
        onDisconnect={
          connected || state?.state === 'error' ? () => disconnectServer(server.name) : undefined
        }
        rightSlot={
          connected || nativeSSH ? (
            <div className={nativeSSH && isMobile() ? 'flex items-center gap-1' : 'flex items-center gap-1 opacity-0 group-hover:opacity-100 transition-opacity duration-[120ms]'}>
              {nativeSSH && <IconButton
                icon={<ArrowLeftRight size={13} />}
                title={forwarding ? 'Port forwards (running)' : 'Port forwards'}
                size={18}
                className={forwarding ? 'text-term-green' : ''}
                onClick={(e) => {
                  e.stopPropagation()
                  openForwards(server.name)
                }}
              />}
              {nativeSSH && <IconButton icon={<Pencil size={13} />} title="Edit server" size={18} onClick={(e) => {
                e.stopPropagation()
                sshKeys$.serverEditor.set({ server })
              }} />}
              {connected && <IconButton
                icon={<RefreshCw size={14} strokeWidth={1.7} />}
                title="Refresh"
                size={16}
                className="text-foreground-subtle hover:text-foreground"
                onClick={(e) => {
                  e.stopPropagation()
                  void loadServerSessions(server.name)
                }}
              />}
            </div>
          ) : undefined
        }
      />

      {menu.open ? (
        <SidebarSectionMenu items={items} position={menu.position} innerRef={menu.ref} onClose={menu.close} />
      ) : null}

      {expanded ? (
        <div className="py-1.5">
          {state?.state === 'error' ? (
            <div className="mx-1.5 mb-2 rounded-[6px] border border-term-red/30 bg-term-red/10 px-3 py-2 text-term-red text-[11px] leading-[1.5] break-words">
              {state.error ?? 'connection failed'}
              {nativeSSH && <button type="button" className="mt-1 block underline" onClick={() => void loadServerSessions(server.name)}>Retry</button>}
            </div>
          ) : state?.state === 'loaded' && srvSessions.length === 0 ? (
            <div className="mx-1.5 my-1 rounded-[6px] border border-border/70 bg-background/35 px-3 py-2 text-foreground-subtle text-[11px]">
              No sessions.
            </div>
          ) : (
            srvSessions.map((name) => {
              const key = remoteKey(server.name, name)
              const attached = remoteAttached.has(key)
              const active = activeRemote === key
              return (
                <SidebarSessionRow
                  key={name}
                  name={name}
                  serverName={server.name}
                  active={active}
                  attached={attached}
                  color={server.color}
                  onClick={() => void attachRemote(server.name, name)}
                  contextMenuItems={[
                    {
                      kind: 'button',
                      label: 'Kill Session',
                      danger: true,
                      onClick: () => void killRemoteSession(server.name, name),
                    },
                  ]}
                />
              )
            })
          )}
        </div>
      ) : null}
    </div>
  )
}

function serverTooltip(s: main.SSHServer) {
  const target = s.user ? `${s.user}@${s.host}` : s.host
  const port = s.port ? `:${s.port}` : ''
  return `${target}${port}`
}
