import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { ChevronUp } from 'lucide-react'
import type { TmuxWindow } from '../../../bindings/tmiix/models'
import { AgentBadges } from '../AgentBadges'
import { useLongPress } from '../../lib/useLongPress'

interface TmuxWindowPickerProps {
  inView: boolean
  // The button is a cell of the grid of keys.
  wrap: boolean
  disabled: boolean
  windows: TmuxWindow[]
  serverName?: string | null
  sessionName?: string | null
  onSelect: (id: string) => void
}

function windowLabel(item: TmuxWindow) {
  return `Window ${item.index}: ${item.name}` +
    (item.panes > 1 ? (item.active ? `, pane ${item.pane + 1} of ${item.panes}` : `, ${item.panes} panes`) : '') +
    (item.alert && !item.active ? ', has activity' : '')
}

function PaneDots({ item }: { item: TmuxWindow }) {
  if (item.panes < 2) return null
  return (
    <span aria-hidden className="mt-0.5 flex justify-center gap-0.5">
      {Array.from({ length: Math.min(item.panes, 6) }, (_, pane) => (
        <span key={pane} className={'h-1 w-1 rounded-full bg-current ' + (pane === Math.min(item.pane, 5) ? '' : 'opacity-30')} />
      ))}
    </span>
  )
}

// A menu on narrow screens, and a button for each window on wide ones. The
// parent is the size container and sets the height of the buttons.
export function TmuxWindowPicker({ inView, wrap, disabled, windows, serverName, sessionName, onSelect }: TmuxWindowPickerProps) {
  const [open, setOpen] = useState(false)
  // The menu opens above the bar, which can have several rows.
  const [barHeight, setBarHeight] = useState(0)
  const menuButton = useRef<HTMLButtonElement | null>(null)
  const activeButton = useRef<HTMLButtonElement | null>(null)
  const active = windows.find((item) => item.active)
  useEffect(() => {
    activeButton.current?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }, [active?.id])
  // The bar stays mounted in hidden tabs, where a menu would still count as open.
  useEffect(() => {
    if (!inView || disabled) setOpen(false)
  }, [inView, disabled])
  useLayoutEffect(() => {
    const bar = menuButton.current?.closest<HTMLElement>('[data-key-bar]')
    if (!open || !bar) return
    const measure = () => setBarHeight(bar.offsetHeight)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(bar)
    return () => observer.disconnect()
  }, [open])
  const press = useLongPress(() => setOpen(true), () => {
    const last = windows.find((item) => item.last && !item.active)
    if (last) onSelect(last.id)
  })

  if (windows.length < 2 || !active) return null
  return (
    <>
      <button
        ref={menuButton}
        type="button"
        aria-label={windowLabel(active) + '. Long press for the last window'}
        aria-haspopup="menu"
        disabled={disabled}
        aria-expanded={open}
        className={'relative flex h-(--key-height) shrink-0 items-center gap-1 rounded-md border border-accent-muted bg-accent-soft px-1.5 font-mono text-xs text-accent disabled:opacity-50 @3xl:hidden ' + (wrap ? 'col-span-2 min-w-0' : 'w-[82px]')}
        {...press}
      >
        <span className="min-w-0 flex-1">
          <span className="block truncate text-left">{active.index} {active.name}</span>
          <PaneDots item={active} />
        </span>
        <ChevronUp className="h-3 w-3 shrink-0" />
        {windows.some((item) => item.alert && !item.active) && (
          <span aria-hidden className="absolute top-0.5 right-0.5 h-1.5 w-1.5 rounded-full bg-accent" />
        )}
      </button>
      {open && (
        // Covers the whole tab, so that a tap outside only closes the menu.
        <div
          className="absolute inset-0 z-20 flex flex-col justify-end px-1 pt-1 @3xl:hidden"
          style={{ paddingBottom: barHeight + 4 }}
          onPointerDown={(event) => event.preventDefault()}
          onClick={() => setOpen(false)}
        >
          <div
            role="menu"
            aria-label="tmux windows"
            className="w-72 max-w-full overflow-y-auto overscroll-contain rounded-lg border border-border bg-elevated p-1 shadow-lg"
          >
            {windows.map((item) => (
              <button
                key={item.id}
                type="button"
                role="menuitemradio"
                aria-checked={item.active}
                aria-label={windowLabel(item)}
                className={'flex h-11 w-full items-center gap-3 rounded-md px-3 text-left text-sm ' +
                  (item.active ? 'bg-accent-soft text-accent' : 'text-foreground active:bg-muted')}
                onClick={() => { if (!item.active) onSelect(item.id) }}
              >
                <span className="w-5 shrink-0 text-right font-mono">{item.index}</span>
                <span className="min-w-0 flex-1 truncate font-mono">{item.name}</span>
                <AgentBadges serverName={serverName} sessionName={sessionName} window={item.index} interactive={false} />
                {item.panes > 1 && <span className="shrink-0 text-xs text-foreground-muted">{item.panes} panes</span>}
                <span className={'h-2 w-2 shrink-0 rounded-full ' + (item.alert && !item.active ? 'bg-accent' : '')} />
              </button>
            ))}
          </div>
        </div>
      )}
      <div
        role="group"
        aria-label="tmux windows"
        className="hidden max-w-1/2 shrink-0 touch-pan-x gap-0.5 overflow-x-auto [scrollbar-width:none] @3xl:flex"
      >
        {windows.map((item) => (
          <button
            key={item.id}
            ref={item.active ? activeButton : undefined}
            type="button"
            aria-label={windowLabel(item)}
            aria-pressed={item.active}
            disabled={disabled}
            className={'relative h-(--key-height) disabled:opacity-50 min-w-9 max-w-32 shrink-0 rounded-md border px-1.5 font-mono text-xs ' +
              (item.active ? 'border-accent-muted bg-accent-soft text-accent' : 'border-border bg-elevated text-foreground')}
            onPointerDown={(event) => event.preventDefault()}
            onClick={() => { if (!item.active) onSelect(item.id) }}
          >
            <span className="block truncate">{item.index}{item.active && ` ${item.name}`}</span>
            {item.active && <PaneDots item={item} />}
            {item.alert && !item.active && <span aria-hidden className="absolute top-1 right-1 h-1.5 w-1.5 rounded-full bg-accent" />}
          </button>
        ))}
      </div>
    </>
  )
}
