import { useValue } from '@legendapp/state/react'
import { useEffect, useRef, useState } from 'react'
import {
  DndContext,
  closestCenter,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  DragEndEvent,
} from '@dnd-kit/core'
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  horizontalListSortingStrategy,
  useSortable,
} from '@dnd-kit/sortable'
import { restrictToHorizontalAxis } from '@dnd-kit/modifiers'
import { CSS } from '@dnd-kit/utilities'
import { PanelLeftClose, PanelLeftOpen, Plus, X } from 'lucide-react'
import { WindowIsFullscreen } from '../../lib/runtime'
import { isMobile } from '../../lib/platform'
import { isMac } from '../../lib/keybindings'

// Only the macOS window has traffic lights to make room for and a title bar to drag.
const macWindow = isMac && !isMobile()
import { useContextMenu } from '../../lib/useContextMenu'
import { pickAndUploadFiles } from '../../lib/upload'
import {
  canOpenTmuxHere,
  closeOtherTabs,
  closeTab,
  closeTabsToRight,
  killRemoteSession,
  killSession,
  openTmuxHere,
  reorderTabs,
  setActiveTabId,
  tabs$,
} from '../../state/tabs'
import { openPalette, toggleSidebar, ui$ } from '../../state/ui'
import { AgentBadges } from '../AgentBadges'
import { MiddleTruncate } from '../MiddleTruncate'
import { SidebarSectionMenu, type SectionMenuItem } from '../sidebar/SidebarSectionMenu'
import { Tab } from '../../types'
import { TopBarMenu } from './TopBarMenu'

interface SortableTabProps {
  tab: Tab
  idx: number
  tabCount: number
  active: boolean
  onClose: (id: string) => void
  onSelect: (id: string) => void
}

function tabMenuItems(tab: Tab, idx: number, tabCount: number, onClose: (id: string) => void): SectionMenuItem[] {
  const items: SectionMenuItem[] = [{ kind: 'button', label: 'Close Tab', onClick: () => onClose(tab.id) }]
  if (tabCount > 1) {
    items.push({ kind: 'button', label: 'Close Other Tabs', onClick: () => closeOtherTabs(tab.id) })
  }
  if (idx < tabCount - 1) {
    items.push({ kind: 'button', label: 'Close Tabs to the Right', onClick: () => closeTabsToRight(tab.id) })
  }
  if (canOpenTmuxHere(tab)) {
    items.push({ kind: 'button', label: 'Open tmux Here', onClick: () => void openTmuxHere(tab.id) })
  }
  items.push({ kind: 'button', label: 'Upload Files…', onClick: () => void pickAndUploadFiles(tab) })
  if (tab.kind === 'session' && tab.sessionName) {
    const sessionName = tab.sessionName
    items.push({ kind: 'button', label: 'Kill Session', danger: true, onClick: () => void killSession(sessionName) })
  } else if (tab.kind === 'remote' && tab.serverName && tab.sessionName) {
    const { serverName, sessionName } = tab
    items.push({
      kind: 'button',
      label: 'Kill Session',
      danger: true,
      onClick: () => void killRemoteSession(serverName, sessionName),
    })
  }
  return items
}

function SortableTab({ tab, idx, tabCount, active, onClose, onSelect }: SortableTabProps) {
  const android = isMobile()
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: tab.id,
    disabled: android,
  })
  const menu = useContextMenu()

  const style = {
    transform: CSS.Translate.toString(transform),
    // While dragging, the active item must track the pointer 1:1 — any transform
    // transition makes it float/lag behind the cursor.
    transition: isDragging ? 'none' : transition,
    zIndex: isDragging ? 10 : undefined,
    opacity: isDragging ? 0.5 : undefined,
    pointerEvents: isDragging ? ('none' as const) : undefined,
    '--wails-draggable': 'no-drag',
  }

  const hotkeyHint = idx < 9 ? ` (Alt+${idx + 1})` : ''

  return (
    <>
      <div
        ref={setNodeRef}
        style={style as any}
        {...attributes}
        {...listeners}
        data-active-tab={active || undefined}
        className={`group relative flex items-center gap-1.5 h-[28px] pl-2.5 pr-1 rounded-[7px] border cursor-move text-xs shrink-0 transition-[background,border-color,color,box-shadow] duration-150 ${android ? 'max-w-[min(200px,44vw)] cursor-pointer' : ''} ${
          active
            ? 'bg-accent-soft border-accent-muted/50 text-foreground-strong'
            : 'bg-transparent border-transparent text-foreground-muted hover:bg-elevated/60 hover:text-foreground hover:border-border/70'
        }`}
        // Taking the focus from the terminal would close the Android keyboard.
        onMouseDown={android ? (event) => event.preventDefault() : undefined}
        onClick={() => onSelect(tab.id)}
        onContextMenu={menu.onContextMenu}
        title={`${tab.label}${hotkeyHint}`}
      >
        {(() => {
          const dotColor =
            tab.status === 'disconnected'
              ? '#f85149'
              : tab.status === 'reconnecting'
                ? '#d29922'
                : tab.color || '#3fb950'
          return (
            <span
              className={`rounded-full shrink-0 transition-all duration-150 w-1.5 h-1.5 ${
                tab.status === 'reconnecting' ? 'animate-pulse' : ''
              } ${active ? '' : 'opacity-70 group-hover:opacity-100'}`}
              style={{
                backgroundColor: dotColor,
                boxShadow: active ? `0 0 8px ${dotColor}80` : 'none',
              }}
            />
          )
        })()}
        <MiddleTruncate text={tab.label} className="max-w-[160px]" />
        {tab.sessionName && (
          <AgentBadges
            serverName={tab.serverName}
            sessionName={tab.sessionName}
            tabId={tab.id}
            onSelectSession={() => onSelect(tab.id)}
          />
        )}
        <button
          className={`${android ? 'w-7 h-7 shrink-0' : 'w-4 h-4'} inline-flex items-center justify-center rounded-[4px] hover:bg-border-strong/70 hover:text-foreground-strong bg-transparent border-0 p-0 ml-0.5 transition-[background,color,opacity] ${
            active
              ? 'text-foreground-muted opacity-100'
              : android ? 'text-foreground-subtle opacity-100' : 'text-foreground-subtle opacity-0 group-hover:opacity-100'
          }`}
          style={{ '--wails-draggable': 'no-drag' } as any}
          onClick={(e) => {
            e.stopPropagation()
            onClose(tab.id)
          }}
          onPointerDown={(e) => e.stopPropagation()}
          title="Close tab"
          aria-label="Close tab"
          type="button"
        >
          <span className="scale-[0.85] inline-flex">
            <X size={10} strokeWidth={1.8} />
          </span>
        </button>
      </div>
      {menu.open ? (
        <SidebarSectionMenu
          items={tabMenuItems(tab, idx, tabCount, onClose)}
          position={menu.position}
          innerRef={menu.ref}
          onClose={menu.close}
        />
      ) : null}
    </>
  )
}

export function TopBar() {
  const sidebarCollapsed = useValue(ui$.sidebarCollapsed)
  const tabs = useValue(tabs$.items)
  const activeTabId = useValue(tabs$.activeTabId)
  const [fullscreen, setFullscreen] = useState(false)
  const android = isMobile()
  const tabStripRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const strip = tabStripRef.current
    if (!android || !strip) return
    const reveal = () => strip.querySelector('[data-active-tab]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    reveal()
    const observer = new ResizeObserver(reveal)
    observer.observe(strip)
    return () => observer.disconnect()
  }, [android, activeTabId, tabs.length])

  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: {
        distance: 5,
      },
    }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    }),
  )

  function handleDragEnd(event: DragEndEvent) {
    const { active, over } = event

    if (over && active.id !== over.id) {
      const oldIndex = tabs.findIndex((t) => t.id === active.id)
      const newIndex = tabs.findIndex((t) => t.id === over.id)
      reorderTabs(oldIndex, newIndex)
    }
  }

  useEffect(() => {
    if (!macWindow) return

    let cancelled = false
    const refreshFullscreen = () => {
      WindowIsFullscreen()
        .then((isFullscreen) => {
          if (!cancelled) setFullscreen(isFullscreen)
        })
        .catch(() => {
          if (!cancelled) setFullscreen(false)
        })
    }
    const refreshAfterTransition = () => {
      refreshFullscreen()
      window.setTimeout(refreshFullscreen, 500)
    }

    refreshFullscreen()
    window.addEventListener('resize', refreshAfterTransition)
    window.addEventListener('focus', refreshFullscreen)
    document.addEventListener('visibilitychange', refreshFullscreen)

    return () => {
      cancelled = true
      window.removeEventListener('resize', refreshAfterTransition)
      window.removeEventListener('focus', refreshFullscreen)
      document.removeEventListener('visibilitychange', refreshFullscreen)
    }
  }, [])

  const newSessionButton = (
    <button
      className="w-7 h-7 inline-flex items-center justify-center rounded-[6px] text-foreground-muted hover:text-foreground-strong hover:bg-elevated bg-transparent border border-transparent hover:border-border shrink-0 transform-gpu transition-colors"
      style={{ '--wails-draggable': 'no-drag' } as any}
      onClick={() => openPalette('new')}
      title="New session (Ctrl+T)"
      aria-label="New session"
      type="button"
    >
      <Plus size={14} strokeWidth={1.8} />
    </button>
  )

  return (
    <header
      className={`flex gap-1 bg-surface/95 ${android ? 'min-w-0' : ''} border-b border-border select-none rounded-none ${
        macWindow && !fullscreen ? 'h-9 items-center pl-[92px] pr-1' : 'h-9 items-center px-1'
      }`}
      style={macWindow ? ({ '--wails-draggable': 'drag' } as any) : undefined}
    >
      <button
        className="w-7 h-7 text-foreground-muted hover:text-foreground-strong hover:bg-elevated hover:border-border inline-flex items-center justify-center rounded-[6px] border border-transparent shrink-0 transform-gpu transition-colors"
        style={macWindow ? ({ '--wails-draggable': 'no-drag' } as any) : undefined}
        onClick={toggleSidebar}
        title={sidebarCollapsed ? 'Show sidebar (Ctrl+\\)' : 'Hide sidebar (Ctrl+\\)'}
        aria-label={sidebarCollapsed ? 'Show sidebar' : 'Hide sidebar'}
        type="button"
      >
        {sidebarCollapsed ? <PanelLeftOpen size={14} strokeWidth={1.7} /> : <PanelLeftClose size={14} strokeWidth={1.7} />}
      </button>

      <div
        ref={tabStripRef}
        className={'flex items-center gap-0.5 min-w-0 overflow-x-auto flex-1' + (android ? ' touch-pan-x [scrollbar-width:none]' : '')}
        style={macWindow ? ({ '--wails-draggable': 'drag' } as any) : undefined}
      >
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          onDragEnd={handleDragEnd}
          modifiers={[restrictToHorizontalAxis]}
        >
          <SortableContext items={tabs.map((t) => t.id)} strategy={horizontalListSortingStrategy}>
            {tabs.map((tab, idx) => (
              <SortableTab
                key={tab.id}
                tab={tab}
                idx={idx}
                tabCount={tabs.length}
                active={tab.id === activeTabId}
                onClose={closeTab}
                onSelect={setActiveTabId}
              />
            ))}
          </SortableContext>
        </DndContext>
        {!android && newSessionButton}
      </div>

      {android && newSessionButton}
      <div className={android ? 'shrink-0' : undefined} style={{ '--wails-draggable': 'no-drag' } as any}>
        <TopBarMenu />
      </div>
    </header>
  )
}
