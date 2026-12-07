import { useMemo, useRef } from 'react'
import { useValue } from '@legendapp/state/react'
import { FileCode2, Terminal } from 'lucide-react'
import { isAndroid } from '../../lib/platform'
import { useContextMenu } from '../../lib/useContextMenu'
import { getKnownServers, servers$ } from '../../state/servers'
import { addServerFromCommand, revealServer } from '../../state/sidebar'
import { closeRemotePalette, openRemotePalette, setSidebarView, setSidebarWidth, ui$ } from '../../state/ui'
import { RemoteServerPalette } from '../palette/RemoteServerPalette'
import { SidebarLocalHeader, SidebarLocalSessions } from './SidebarLocalSection'
import { SidebarSectionMenu, type SectionMenuItem } from './SidebarSectionMenu'
import { SidebarServerSection } from './SidebarServerSection'
import { SidebarSnippetsSection } from './SidebarSnippetsSection'
import { SnippetEditorOverlay } from './SnippetEditorOverlay'

export function Sidebar() {
  const collapsed = useValue(ui$.sidebarCollapsed)
  const view = useValue(ui$.sidebarView)
  const width = useValue(ui$.sidebarWidth)
  const android = isAndroid()
  const swipeStart = useRef<{ x: number; y: number } | undefined>(undefined)
  const closeDrawer = () => ui$.sidebarCollapsed.set(true)

  const startResize = (event: React.PointerEvent<HTMLDivElement>) => {
    event.preventDefault()
    event.currentTarget.setPointerCapture(event.pointerId)
    const startX = event.clientX
    const startWidth = ui$.sidebarWidth.peek()
    const onMove = (move: PointerEvent) => {
      setSidebarWidth(startWidth + move.clientX - startX)
    }
    const onUp = () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
    }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
  }
  const servers = useValue(servers$.items)
  const configHosts = useValue(servers$.configHosts)
  const remotePaletteOpen = useValue(ui$.remotePalette.open)
  const remotePaletteConnectMode = useValue(ui$.remotePalette.connectMode)
  const menu = useContextMenu()

  const knownServers = useMemo(() => getKnownServers(), [configHosts, servers])

  const menuItems: SectionMenuItem[] = [
    { kind: 'button', label: 'Connect to new server', onClick: () => openRemotePalette(false) },
  ]

  return (
    <>
      {android && !collapsed && (
        <button
          type="button"
          aria-label="Close sidebar"
          className="android-drawer-backdrop"
          onPointerDown={(event) => event.preventDefault()}
          onClick={closeDrawer}
        />
      )}
      <aside
        inert={android && collapsed}
        onTouchStart={android ? (event) => {
          const touch = event.touches[0]
          swipeStart.current = event.touches.length === 1 ? { x: touch.clientX, y: touch.clientY } : undefined
        } : undefined}
        onTouchCancel={() => { swipeStart.current = undefined }}
        onTouchEnd={android ? (event) => {
          const start = swipeStart.current
          swipeStart.current = undefined
          if (!start || !window.matchMedia('(max-width: 640px)').matches) return
          const touch = event.changedTouches[0]
          const distance = start.x - touch.clientX
          if (distance > 45 && distance > 1.5 * Math.abs(touch.clientY - start.y)) closeDrawer()
        } : undefined}
        className={`sidebar-panel relative flex flex-col bg-surface/96 border-r border-border min-w-0 overflow-hidden transition-[opacity,border-color] duration-[120ms] ease-in-out ${
          collapsed ? 'opacity-0 pointer-events-none border-r-transparent' : ''
        }`}
        style={{ width: collapsed ? 0 : width }}
      >
        {view === 'sessions' ? (
          <>
            {!isAndroid() && <SidebarLocalHeader />}
            <div className="flex-1 overflow-auto" onContextMenu={menu.onContextMenu}>
              {!isAndroid() && <SidebarLocalSessions />}

              <div data-section="servers">
                {servers.map((srv) => (
                  <SidebarServerSection key={srv.name} server={srv} />
                ))}
              </div>
            </div>
          </>
        ) : (
          <div className="flex-1 flex flex-col overflow-hidden">
            <SidebarSnippetsSection />
          </div>
        )}

        <div className="flex border-t border-border shrink-0">
          <button
            className={`flex-1 flex items-center justify-center gap-1.5 h-9 border-0 border-t-2 cursor-pointer text-[11px] uppercase tracking-[0.06em] transition-colors -mt-px ${
              view === 'sessions'
                ? 'border-t-accent bg-accent-soft text-accent'
                : 'border-t-transparent bg-transparent text-foreground-subtle hover:text-foreground hover:bg-elevated/30'
            }`}
            onClick={() => setSidebarView('sessions')}
            type="button"
          >
            <Terminal size={13} strokeWidth={1.8} />
            Sessions
          </button>
          <button
            className={`flex-1 flex items-center justify-center gap-1.5 h-9 border-0 border-t-2 border-l border-l-border cursor-pointer text-[11px] uppercase tracking-[0.06em] transition-colors -mt-px ${
              view === 'snippets'
                ? 'border-t-accent bg-accent-soft text-accent'
                : 'border-t-transparent bg-transparent text-foreground-subtle hover:text-foreground hover:bg-elevated/30'
            }`}
            onClick={() => setSidebarView('snippets')}
            type="button"
          >
            <FileCode2 size={13} strokeWidth={1.8} />
            Snippets
          </button>
        </div>

        <div
          className="sidebar-resize-handle absolute right-0 inset-y-0 w-1 cursor-col-resize z-10 hover:bg-accent/50 active:bg-accent/50 transition-colors"
          onPointerDown={startResize}
        />
      </aside>

      {!android && !collapsed && view === 'snippets' ? <SnippetEditorOverlay left={width} /> : null}

      {menu.open ? (
        <SidebarSectionMenu
          items={menuItems}
          position={menu.position}
          innerRef={menu.ref}
          onClose={menu.close}
        />
      ) : null}

      <RemoteServerPalette
        open={remotePaletteOpen}
        initialConnectMode={remotePaletteConnectMode}
        servers={knownServers}
        onClose={closeRemotePalette}
        onSelectServer={revealServer}
        onSubmitCommand={addServerFromCommand}
      />
    </>
  )
}
