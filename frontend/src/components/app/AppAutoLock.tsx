import { useValue } from '@legendapp/state/react'
import { useEffect } from 'react'
import { EventsOn } from '../../lib/runtime'
import { applyLock, checkAutoLock } from '../../state/lock'
import { ui$ } from '../../state/ui'

// Covers the app while it is in the background, so returning to an expired
// session never shows the old terminal before the lock is applied.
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
        if (current === visit) ui$.covered.set(false)
      } catch (error) {
        // Stay covered: a lock may have been missed.
        console.error('auto-lock check failed', error)
        if (current === visit) retryTimer = window.setTimeout(() => void uncoverWhenChecked(current), 500)
      }
    }
    const onVisibilityChange = () => {
      window.clearTimeout(retryTimer)
      visit += 1
      if (document.hidden) ui$.covered.set(true)
      else void uncoverWhenChecked(visit)
    }
    const offLocked = EventsOn<number>('app:locked', applyLock)
    document.addEventListener('visibilitychange', onVisibilityChange)
    onVisibilityChange()
    return () => {
      visit += 1
      window.clearTimeout(retryTimer)
      offLocked()
      document.removeEventListener('visibilitychange', onVisibilityChange)
    }
  }, [])

  return covered ? <div className="fixed inset-0 z-[100] bg-background" /> : null
}
