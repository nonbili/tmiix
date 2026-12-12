import type { Terminal } from '@xterm/xterm'
import { flingDecay, flingStep, flingVelocity, type TouchSample } from './fling'

const STOP_VELOCITY = 0.08

// Lines of finger travel for one wheel step. Most programs scroll several lines
// for each: vim 3, tmux 5. Claude Code scrolls one, and more when they come fast.
export function linesPerWheel(command: string | undefined) {
  return command === 'claude' ? 1 : 3
}

interface Gesture {
  id: number
  x: number
  y: number
  lastY: number
  scrolling: boolean
  swiping: boolean
  stoppedFling: boolean
  samples: TouchSample[]
}

export function bindTerminalTouch(
  host: HTMLElement,
  terminal: Terminal,
  wheelLines: () => number,
  onSwipe: (left: boolean) => void,
) {
  let gesture: Gesture | undefined
  let flingFrame = 0
  // Lines scrolled by the finger but not yet sent.
  let pending = 0

  const scrollTarget = () => {
    if (terminal.modes.mouseTrackingMode !== 'none') return 'mouse'
    return terminal.buffer.active.type === 'normal' ? 'scrollback' : 'arrows'
  }

  const scroll = (pixels: number, clientX: number, clientY: number) => {
    const lineHeight = host.clientHeight / terminal.rows
    if (!lineHeight) return
    pending += pixels / lineHeight
    const target = scrollTarget()
    const step = target === 'mouse' ? wheelLines() : 1
    const steps = Math.trunc(pending / step)
    if (!steps) return
    pending -= steps * step
    if (target === 'scrollback') {
      terminal.scrollLines(steps)
      return
    }
    // Route wheel input through xterm so it uses the negotiated mouse encoding
    // or the alternate-screen arrow fallback. It sends one step per event, and
    // slows down small pixel deltas, so send whole lines one at a time.
    const screen = host.querySelector('.xterm-screen')
    for (let i = 0; i < Math.abs(steps); i++) {
      screen?.dispatchEvent(new WheelEvent('wheel', {
        bubbles: true,
        cancelable: true,
        clientX,
        clientY,
        deltaMode: WheelEvent.DOM_DELTA_LINE,
        deltaY: Math.sign(steps),
      }))
    }
  }

  const stopFling = () => {
    if (!flingFrame) return false
    cancelAnimationFrame(flingFrame)
    flingFrame = 0
    return true
  }

  const fling = (velocity: number, clientX: number, clientY: number) => {
    const target = scrollTarget()
    const decay = flingDecay(velocity)
    let last = performance.now()
    const frame = (now: number) => {
      flingFrame = 0
      const elapsed = Math.max(0, now - last)
      last = now
      // The program changed, or the app was in the background.
      if (scrollTarget() !== target || elapsed > 1000) return
      const step = flingStep(velocity, elapsed, decay)
      velocity = step.velocity
      scroll(step.distance, clientX, clientY)
      if (Math.abs(velocity) >= STOP_VELOCITY) flingFrame = requestAnimationFrame(frame)
    }
    flingFrame = requestAnimationFrame(frame)
  }

  const start = (event: PointerEvent) => {
    // A touch anywhere stops the fling, so it can't carry on into another
    // window or tab.
    const stoppedFling = stopFling()
    if (!event.isPrimary || event.pointerType !== 'touch' || !host.contains(event.target as Node)) return
    gesture = {
      id: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      lastY: event.clientY,
      scrolling: false,
      swiping: false,
      stoppedFling,
      samples: [{ time: event.timeStamp, y: event.clientY }],
    }
  }

  const move = (event: PointerEvent) => {
    if (!gesture || gesture.id !== event.pointerId) return
    if (gesture.swiping) return
    // One event can stand for several, which tell the speed better.
    const events = event.getCoalescedEvents()
    for (const { timeStamp, clientY } of events.length ? events : [event]) {
      gesture.samples.push({ time: timeStamp, y: clientY })
    }
    gesture.samples = gesture.samples.slice(-50)
    if (!gesture.scrolling) {
      const down = Math.abs(event.clientY - gesture.y)
      const across = Math.abs(event.clientX - gesture.x)
      if (across >= 16 && across > down * 2) {
        gesture.swiping = true
        host.setPointerCapture(event.pointerId)
        return
      }
      if (down < 8 || down <= across) return
      gesture.scrolling = true
      host.setPointerCapture(event.pointerId)
      // Send the first wheel step after one line, so scrolling starts at once.
      pending = scrollTarget() === 'mouse' ? Math.sign(gesture.y - event.clientY) * (wheelLines() - 1) : 0
    }
    const pixels = gesture.lastY - event.clientY
    gesture.lastY = event.clientY
    scroll(pixels, event.clientX, event.clientY)
  }

  const end = (event: PointerEvent) => {
    if (!gesture || gesture.id !== event.pointerId) return
    const { x, y, scrolling, swiping, stoppedFling, samples } = gesture
    gesture = undefined
    if (event.type !== 'pointerup') return
    const across = event.clientX - x
    const down = event.clientY - y
    if (swiping) {
      if (Math.abs(across) >= 48 && Math.abs(across) > Math.abs(down)) onSwipe(across < 0)
    } else if (scrolling) {
      const velocity = flingVelocity(samples, event.timeStamp)
      if (velocity) fling(velocity, event.clientX, event.clientY)
    } else if (!stoppedFling && Math.hypot(across, down) < 8) {
      terminal.focus()
    }
  }

  // Typing must reach the program without more scrolling after it.
  const typed = terminal.onKey(stopFling)
  document.addEventListener('pointerdown', start, true)
  document.addEventListener('beforeinput', stopFling, true)
  host.addEventListener('pointermove', move)
  host.addEventListener('pointerup', end)
  host.addEventListener('pointercancel', end)
  // For a lost connection, as the next one may show another program.
  const stop = () => {
    stopFling()
    gesture = undefined
  }
  const dispose = () => {
    stop()
    typed.dispose()
    document.removeEventListener('pointerdown', start, true)
    document.removeEventListener('beforeinput', stopFling, true)
    host.removeEventListener('pointermove', move)
    host.removeEventListener('pointerup', end)
    host.removeEventListener('pointercancel', end)
  }
  return { stop, dispose }
}
