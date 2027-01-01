import { useValue } from '@legendapp/state/react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Eye, EyeOff, X } from 'lucide-react'
import { CancelPassphrase, SubmitPassphrase } from '../../../bindings/tmiix/app'
import { isMobile } from '../../lib/platform'
import { EventsOn } from '../../lib/runtime'
import { showToast } from '../../state/toasts'
import { closeAskpassPrompt, setAskpassError, setAskpassSubmitting, showAskpassPrompt, ui$ } from '../../state/ui'

function parsePrompt(prompt: string) {
  const match = prompt.match(/Enter passphrase for key '([^']+)'/i)
  const keyPath = match?.[1] ?? ''
  return { keyPath, line: prompt.trim().replace(/:\s*$/, ':') }
}

export function AskpassDialog() {
  const askpass = useValue(ui$.askpass)
  const [passphrase, setPassphrase] = useState('')
  const [reveal, setReveal] = useState(false)
  const [remember, setRemember] = useState(false)
  const inputRef = useRef<HTMLInputElement | null>(null)
  const parsed = useMemo(() => parsePrompt(askpass.prompt), [askpass.prompt])

  useEffect(() => {
    const offPrompt = EventsOn('ssh:passphrase', (payload: { id?: string; prompt?: string; offerRemember?: boolean }) => {
      showAskpassPrompt(payload?.id ?? '', payload?.prompt ?? 'SSH passphrase required', payload?.offerRemember)
    })
    const offFailed = EventsOn('ssh:remember-failed', () => {
      showToast('error', 'Could not set up biometric unlock')
    })
    const offDone = EventsOn('ssh:passphrase-done', closeAskpassPrompt)
    return () => {
      offPrompt()
      offDone()
      offFailed()
    }
  }, [])

  useEffect(() => {
    // Another request can replace the open one. What was typed or ticked for
    // one key must not apply to the next.
    setPassphrase('')
    setReveal(false)
    setRemember(false)
    if (!askpass.open) return
    window.setTimeout(() => {
      inputRef.current?.focus()
      inputRef.current?.select()
    }, 0)
  }, [askpass.open, askpass.id])

  useEffect(() => {
    if (!askpass.open) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !askpass.submitting) {
        event.preventDefault()
        void handleCancel()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [askpass.open, askpass.submitting, askpass.id])

  const handleCancel = async () => {
    const id = ui$.askpass.id.peek()
    if (!id) {
      closeAskpassPrompt(id)
      return
    }
    try {
      await CancelPassphrase(id)
    } finally {
      closeAskpassPrompt(id)
    }
  }

  const handleSubmit = async () => {
    const id = ui$.askpass.id.peek()
    if (!id || askpass.submitting) return
    setAskpassSubmitting(true)
    setAskpassError('')
    try {
      await SubmitPassphrase(id, passphrase, askpass.offerRemember && remember)
      closeAskpassPrompt(id)
    } catch {
      if (ui$.askpass.id.peek() !== id) return
      setAskpassSubmitting(false)
      setAskpassError('Passphrase was rejected. Try again.')
      setPassphrase('')
      window.setTimeout(() => inputRef.current?.focus(), 0)
    }
  }

  if (!askpass.open) return null

  return (
    <div className="fixed top-3 left-0 right-0 grid place-items-center z-30 pointer-events-none">
      <div
        className="pointer-events-auto w-[min(480px,calc(100vw-32px))] bg-surface border border-border/90 rounded-[8px] shadow-[0_12px_40px_rgba(0,0,0,0.40)] overflow-hidden"
        role="dialog"
        aria-modal="true"
      >
        <form
          onSubmit={(event) => {
            event.preventDefault()
            void handleSubmit()
          }}
        >
          <div className="flex items-center gap-2 px-3 pt-2 pb-1">
            <span className="font-mono text-[13px] text-foreground-muted truncate">{parsed.line}</span>
          </div>
          <div className="flex items-center gap-2 px-3 pb-2 border-b border-border">
            <input
              ref={inputRef}
              type={reveal ? 'text' : 'password'}
              value={passphrase}
              onChange={(event) => setPassphrase(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Escape' && !askpass.submitting) {
                  event.preventDefault()
                  void handleCancel()
                }
              }}
              className="flex-1 bg-transparent border-none outline-none font-mono text-[13px] text-foreground-strong"
              autoComplete="off"
              spellCheck={false}
              disabled={askpass.submitting}
            />
            <button
              type="button"
              onClick={() => setReveal((r) => !r)}
              className="text-foreground-subtle hover:text-foreground-strong px-1 grid place-items-center"
              title={reveal ? 'Hide' : 'Show'}
              tabIndex={-1}
            >
              {reveal ? <EyeOff size={14} strokeWidth={1.7} /> : <Eye size={14} strokeWidth={1.7} />}
            </button>
          </div>
          {askpass.offerRemember && (
            <label className="flex items-start gap-2 px-3 pt-2 text-xs text-foreground-muted">
              <input
                type="checkbox"
                className="mt-0.5"
                checked={remember}
                onChange={(event) => setRemember(event.target.checked)}
                disabled={askpass.submitting}
              />
              <span>
                Use biometrics next time
                <span className="block text-foreground-subtle">
                  Any face or fingerprint enrolled on this device will unlock this key.
                </span>
              </span>
            </label>
          )}
          <div className="flex items-center justify-between px-3 py-1.5 text-xs text-foreground-subtle">
            <button
              type="button"
              onClick={() => void handleCancel()}
              disabled={askpass.submitting}
              className="flex items-center gap-1.5 hover:text-foreground-strong disabled:opacity-50"
            >
              <X size={14} strokeWidth={1.8} />
              Cancel
            </button>
            {isMobile() && !askpass.error ? (
              <button
                type="submit"
                disabled={askpass.submitting}
                className="px-2 py-1 text-accent disabled:opacity-50"
              >
                Unlock
              </button>
            ) : (
              <span className="font-mono">
                {askpass.error ? (
                  <span className="text-term-red">{askpass.error}</span>
                ) : (
                  'SSH authentication'
                )}
              </span>
            )}
          </div>
        </form>
      </div>
    </div>
  )
}
