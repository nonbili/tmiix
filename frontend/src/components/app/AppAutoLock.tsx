import { useValue } from '@legendapp/state/react'
import { useEffect } from 'react'
import { EventsOn } from '../../lib/runtime'
import { applyLock, checkAutoLock } from '../../state/lock'
import { pauseReconnects, resumeReconnects } from '../../state/tabs'
import { sshKeys$ } from '../../state/sshKeys'
import { ui$ } from '../../state/ui'

// Covers the app while it is in the background, so returning to an expired
// session never shows the old terminal before the lock is applied. Reconnecting
// also waits for that.
export function AppAutoLock() {
  const covered = useValue(ui$.covered)

  useEffect(() => {
    let retryTimer: number | undefined
    // A check can answer after the app was hidden and shown again, when its
    // result is out of date. Only the latest visit may remove the cover.
    let visit = 0
    const uncoverWhenChecked = async (current: number) => {
      try {
        await checkAutoLock()
        if (current !== visit) return
        ui$.covered.set(false)
        resumeReconnects()
      } catch (error) {
        // Stay covered: a lock may have been missed.
        console.error('auto-lock check failed', error)
        if (current === visit) retryTimer = window.setTimeout(() => void uncoverWhenChecked(current), 500)
      }
    }
    const onVisibilityChange = () => {
      window.clearTimeout(retryTimer)
      visit += 1
      if (document.hidden) {
        ui$.covered.set(true)
        pauseReconnects()
      } else void uncoverWhenChecked(visit)
    }
    const onOnline = () => {
      if (!document.hidden && !ui$.covered.peek()) resumeReconnects()
    }
    const offLocked = EventsOn<number>('app:locked', applyLock)
    const offUnlocking = EventsOn<number>('ssh:unlocking', (count) => sshKeys$.unlocking.set(count))
    document.addEventListener('visibilitychange', onVisibilityChange)
    window.addEventListener('online', onOnline)
    onVisibilityChange()
    return () => {
      visit += 1
      window.clearTimeout(retryTimer)
      offLocked()
      offUnlocking()
      window.removeEventListener('online', onOnline)
      document.removeEventListener('visibilitychange', onVisibilityChange)
    }
  }, [])

  return covered ? <div className="fixed inset-0 z-[100] bg-background" /> : null
}
