import { useEffect, useRef, useState } from 'react'
import { CycleTmuxPane, GetTmuxState, SelectTmuxWindow, SetTmuxZoom } from '../../../bindings/tmiix/app'
import type { TmuxState } from '../../../bindings/tmiix/models'
import { isAndroid } from '../../lib/platform'
import { EventsOn } from '../../lib/runtime'
import { holdTabInput } from '../../lib/tabInput'
import type { Tab } from '../../types'

const POLL_MS = 5000
// Keep this the same as in ssh.go. Below this width a window with panes side by side is hard to read, so the
// active pane gets the whole screen.
const ZOOM_BELOW_COLUMNS = 100

// useTmuxWindows follows the tmux session of an Android tab. tmux has no cheap
// way to report changes made elsewhere, so it polls while the tab is in view.
export function useTmuxWindows(tab: Tab, enabled: boolean, columns: () => number) {
  const [state, setState] = useState<TmuxState | null>(null)
  const confirmed = useRef<TmuxState | null>(null)
  const [ready, setReady] = useState(false)
  const session = useRef(0)
  const queue = useRef<Promise<void>>(Promise.resolve())
  const waiting = useRef(0)
  const unseen = useRef(false)
  const refreshTimer = useRef<number | undefined>(undefined)

  const { id, serverName, sessionName } = tab
  const attached = isAndroid() && ready && tab.kind === 'remote' && !!serverName && !!sessionName && (tab.status ?? 'connected') === 'connected'

  useEffect(() => {
    const offReady = EventsOn(`terminal:ready:${id}`, () => setReady(true))
    const offClosed = EventsOn(`terminal:closed:${id}`, () => setReady(false))
    return () => {
      offReady()
      offClosed()
    }
  }, [id])

  // One at a time, so that quick taps and swipes apply in order.
  const run = (call: () => Promise<TmuxState | null>) => {
    const started = session.current
    waiting.current += 1
    queue.current = queue.current.then(async () => {
      try {
        if (started !== session.current) return
        const next = await call()
        // A later call knows better, unless the tab was left in between.
        if (next && started === session.current && waiting.current === 1) {
          confirmed.current = next
          setState(next)
        }
      } catch (error) {
        // Most often the connection is gone, and is about to be replaced. A bar
        // that comes and goes can change its height. But the switch that it may
        // already show did not happen.
        if (started === session.current && waiting.current === 1) setState(confirmed.current)
        console.error('tmux windows failed', error)
      } finally {
        waiting.current -= 1
      }
    })
  }
  // What the user types after a tap or swipe is meant for where that leads, so
  // it goes out after this switch and before the next one.
  const runSwitch = (call: () => Promise<TmuxState | null>) => {
    const started = session.current
    const input = holdTabInput(id)
    let switched = false
    run(async () => {
      await input.ready()
      // The tab may have a new connection by now.
      if (started !== session.current) return null
      const next = await call()
      switched = started === session.current && !!next?.switched
      return next
    })
    queue.current = queue.current.then(() => input.release(switched))
  }
  const zoom = () => columns() < ZOOM_BELOW_COLUMNS
  const refresh = () => {
    if (waiting.current === 0 && document.visibilityState === 'visible') {
      run(() => GetTmuxState(id, false, false))
    }
  }
  // The session may have been used on a wider screen in the meantime, which
  // leaves its window too wide for this one.
  const comeIntoView = () => {
    if (document.visibilityState === 'visible') {
      const first = unseen.current
      unseen.current = false
      run(() => GetTmuxState(id, true, first && zoom()))
    }
  }

  // The pane is zoomed when the tab is first seen after attaching, as tabs can
  // also reconnect in the background. Coming back later leaves it as it is.
  useEffect(() => {
    if (!attached) return
    unseen.current = true
    return () => {
      session.current += 1
      setState(confirmed.current)
      window.clearTimeout(refreshTimer.current)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [attached, id, serverName, sessionName])
  useEffect(() => () => {
    confirmed.current = null
    setState(null)
  }, [id, serverName, sessionName])

  useEffect(() => {
    if (!attached || !enabled) return
    comeIntoView()
    const timer = window.setInterval(refresh, POLL_MS)
    document.addEventListener('visibilitychange', comeIntoView)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', comeIntoView)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [attached, enabled, id, serverName, sessionName])

  return {
    // Kept while reconnecting, as the bar would change its height without it.
    state: attached || tab.status === 'reconnecting' ? state : null,
    // After a tmux key command, without waiting for the next poll.
    refreshSoon: () => {
      if (!attached) return
      window.clearTimeout(refreshTimer.current)
      refreshTimer.current = window.setTimeout(refresh, 500)
    },
    selectWindow: (windowId: string) => {
      if (!attached) return
      setState((current) => current && {
        ...current,
        windows: current.windows.map((item) => ({ ...item, active: item.id === windowId, last: item.active })),
      })
      runSwitch(() => SelectTmuxWindow(id, windowId, zoom()))
    },
    cyclePane: (next: boolean) => {
      const active = state?.windows.find((item) => item.active)
      if (!attached || !active || active.panes < 2) return
      runSwitch(() => CycleTmuxPane(id, active.id, next, zoom()))
    },
    toggleZoom: () => {
      const active = state?.windows.find((item) => item.active)
      if (attached && active) run(() => SetTmuxZoom(id, active.id, !active.zoomed))
    },
  }
}
