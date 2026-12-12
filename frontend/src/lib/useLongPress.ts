import { useEffect, useRef, type MouseEvent, type PointerEvent } from 'react'

const LONG_PRESS_MS = 450

// Button props that tell a tap from a long press. They also keep the focus, and
// with it the Android keyboard, as it is.
export function useLongPress(onTap: () => void, onLongPress: () => void) {
  const timer = useRef<number | undefined>(undefined)
  const pressed = useRef(false)
  const latest = useRef(onLongPress)
  latest.current = onLongPress
  const cancel = () => window.clearTimeout(timer.current)
  useEffect(() => cancel, [])

  return {
    onPointerDown: (event: PointerEvent) => {
      event.preventDefault()
      pressed.current = false
      cancel()
      timer.current = window.setTimeout(() => {
        pressed.current = true
        latest.current()
      }, LONG_PRESS_MS)
    },
    onPointerUp: cancel,
    onPointerCancel: cancel,
    onPointerLeave: cancel,
    onContextMenu: (event: MouseEvent) => {
      event.preventDefault()
      event.stopPropagation()
    },
    onClick: () => {
      if (!pressed.current) onTap()
      pressed.current = false
    },
  }
}
