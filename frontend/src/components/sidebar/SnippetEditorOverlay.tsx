import { useValue } from '@legendapp/state/react'
import { useEffect, useRef } from 'react'
import { MIN_SNIPPET_EDITOR_WIDTH } from '../../lib/storage'
import { closeSnippetEditor, snippetEditor$ } from '../../state/snippets'
import { setSnippetEditorWidth, ui$ } from '../../state/ui'
import { SnippetEditorPane } from './SnippetEditorPane'

// Always leave this much of the terminal visible to the right of the editor.
const TERMINAL_PEEK = 48

interface SnippetEditorOverlayProps {
  left: number
}

function hasOpenOverlay(): boolean {
  return document.querySelector('[role="dialog"], [role="menu"]') !== null
}

// Floats the snippet editor over the terminal, next to the sidebar, so it can be
// wide without resizing the sidebar (which would reflow the terminal).
export function SnippetEditorOverlay({ left }: SnippetEditorOverlayProps) {
  const open = useValue(snippetEditor$.open)
  const editId = useValue(snippetEditor$.editId)
  const width = useValue(ui$.snippetEditorWidth)
  const panelRef = useRef<HTMLElement | null>(null)
  const stopResizeRef = useRef<(() => void) | null>(null)

  useEffect(() => {
    if (!open) return
    // Listen on the window: focus may be in the sidebar (or nowhere), not inside
    // the panel. Esc typed into the terminal is left alone, and Esc meant for an
    // open menu or dialog only closes that. Capture phase, so this runs before
    // the terminal's handler redirects stray keys into xterm.
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.isComposing || event.defaultPrevented || hasOpenOverlay()) return
      const target = event.target instanceof Element ? event.target : null
      const inPanel = target ? panelRef.current?.contains(target) : false
      const inSidebar = target?.closest('.sidebar-panel')
      const unfocused = !target || target === document.body
      if (!inPanel && !inSidebar && !unfocused) return
      event.preventDefault()
      closeSnippetEditor()
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [open])

  // Move focus into the editor each time a snippet is opened, so Esc and typing
  // land here rather than in the terminal.
  useEffect(() => {
    if (!open) return
    const panel = panelRef.current
    const field = panel?.querySelector<HTMLElement>(snippetEditor$.oldName.peek() === null ? 'input' : 'textarea')
    ;(field ?? panel)?.focus({ preventScroll: true })
  }, [open, editId])

  // End a drag in progress if the panel closes or unmounts mid-resize.
  useEffect(() => {
    if (!open) return
    return () => stopResizeRef.current?.()
  }, [open])

  if (!open) return null

  const startResize = (event: React.PointerEvent<HTMLDivElement>) => {
    const panel = panelRef.current
    const container = panel?.parentElement
    if (!panel || !container) return
    event.preventDefault()
    event.currentTarget.setPointerCapture(event.pointerId)
    const startX = event.clientX
    // Start from the rendered width: the stored width may exceed what fits.
    const startWidth = panel.getBoundingClientRect().width
    const maxWidth = Math.max(MIN_SNIPPET_EDITOR_WIDTH, container.clientWidth - left - TERMINAL_PEEK)
    const onMove = (move: PointerEvent) => {
      setSnippetEditorWidth(Math.min(maxWidth, startWidth + move.clientX - startX))
    }
    const stop = () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', stop)
      window.removeEventListener('pointercancel', stop)
      stopResizeRef.current = null
    }
    stopResizeRef.current?.()
    stopResizeRef.current = stop
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', stop)
    window.addEventListener('pointercancel', stop)
  }

  return (
    <section
      ref={panelRef}
      tabIndex={-1}
      aria-label="Snippet editor"
      className="absolute inset-y-0 z-20 flex flex-col bg-surface border-r border-border outline-none shadow-[8px_0_24px_-12px_rgba(0,0,0,0.35)] animate-in slide-in-from-left-2"
      style={{ left, width, maxWidth: `calc(100% - ${left}px - ${TERMINAL_PEEK}px)` }}
    >
      <SnippetEditorPane key={editId} />
      <div
        className="absolute right-0 inset-y-0 w-1 cursor-col-resize z-10 hover:bg-accent/50 active:bg-accent/50 transition-colors"
        onPointerDown={startResize}
      />
    </section>
  )
}
