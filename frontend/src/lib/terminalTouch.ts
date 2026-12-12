import type { Terminal } from '@xterm/xterm'

export function bindTerminalTouch(host: HTMLElement, terminal: Terminal, onSwipe: (left: boolean) => void) {
  let gesture: { id: number; x: number; y: number; scrolling: boolean; swiping: boolean } | undefined

  const start = (event: PointerEvent) => {
    if (!event.isPrimary || event.pointerType !== 'touch') return
    gesture = { id: event.pointerId, x: event.clientX, y: event.clientY, scrolling: false, swiping: false }
  }

  const move = (event: PointerEvent) => {
    if (!gesture || gesture.id !== event.pointerId) return
    if (gesture.swiping) return
    const delta = gesture.y - event.clientY
    if (!gesture.scrolling) {
      const across = Math.abs(event.clientX - gesture.x)
      if (across >= 16 && across > Math.abs(delta) * 2) {
        gesture.swiping = true
        host.setPointerCapture(event.pointerId)
        return
      }
      if (Math.abs(delta) < 8 || Math.abs(delta) <= Math.abs(event.clientX - gesture.x)) return
      gesture.scrolling = true
      host.setPointerCapture(event.pointerId)
    }
    const lineHeight = host.clientHeight / terminal.rows
    if (!lineHeight) return
    const lines = Math.trunc(delta / lineHeight)
    if (!lines) return
    gesture.y -= lines * lineHeight

    if (terminal.modes.mouseTrackingMode === 'none' && terminal.buffer.active.type === 'normal') {
      terminal.scrollLines(lines)
      return
    }
    // Route wheel input through xterm so it uses the negotiated mouse encoding
    // or the alternate-screen arrow fallback.
    host.querySelector('.xterm-screen')?.dispatchEvent(new WheelEvent('wheel', {
      bubbles: true,
      cancelable: true,
      clientX: event.clientX,
      clientY: event.clientY,
      deltaY: lines * lineHeight,
    }))
  }

  const end = (event: PointerEvent) => {
    if (!gesture || gesture.id !== event.pointerId) return
    const across = event.clientX - gesture.x
    if (event.type === 'pointerup' && gesture.swiping && Math.abs(across) >= 48 &&
      Math.abs(across) > Math.abs(event.clientY - gesture.y)) onSwipe(across < 0)
    if (event.type === 'pointerup' && !gesture.scrolling &&
      Math.hypot(event.clientX - gesture.x, event.clientY - gesture.y) < 8) terminal.focus()
    gesture = undefined
  }
  host.addEventListener('pointerdown', start)
  host.addEventListener('pointermove', move)
  host.addEventListener('pointerup', end)
  host.addEventListener('pointercancel', end)
  return () => {
    host.removeEventListener('pointerdown', start)
    host.removeEventListener('pointermove', move)
    host.removeEventListener('pointerup', end)
    host.removeEventListener('pointercancel', end)
  }
}
