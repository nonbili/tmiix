import { errorMessage } from '../../lib/errors'
import { useValue } from '@legendapp/state/react'
import { useEffect, useRef, useState } from 'react'
import { ResolveSSHHostTrust } from '../../../bindings/tmiix/app'
import { EventsOn } from '../../lib/runtime'
import { sshKeys$ } from '../../state/sshKeys'

type TrustRequest = ReturnType<typeof sshKeys$.trust.get>[number]

export function SSHHostTrustDialog() {
  const [request] = useValue(sshKeys$.trust)
  const [error, setError] = useState('')
  const cancelButton = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    const offPrompt = EventsOn<TrustRequest>('ssh:host-trust', (prompt) => {
      sshKeys$.trust.set((pending) => [...pending, prompt])
    })
    const offDone = EventsOn<string>('ssh:host-trust-done', (id) => {
      sshKeys$.trust.set((pending) => pending.filter((item) => item.id !== id))
    })
    return () => {
      offPrompt()
      offDone()
    }
  }, [])

  useEffect(() => {
    if (!request) return
    setError('')
    cancelButton.current?.focus()
  }, [request?.id])

  if (!request) return null

  const resolve = async (trust: boolean) => {
    try {
      await ResolveSSHHostTrust(request.id, trust)
    } catch (err) {
      setError(errorMessage(err))
    }
  }

  return (
    <div className="fixed inset-0 grid place-items-center z-[55] bg-overlay px-4">
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Trust SSH host"
        className="w-full max-w-md rounded-lg border border-border bg-surface p-5 shadow-xl"
        onKeyDown={(event) => {
          if (event.key === 'Escape') {
            event.preventDefault()
            event.stopPropagation()
            void resolve(false)
          }
        }}
      >
        <h2 className="text-base font-semibold text-foreground-strong">Trust this SSH host?</h2>
        <p className="mt-2 text-sm text-foreground-subtle">Verify the fingerprint with the server owner before trusting it.</p>
        <dl className="mt-3 space-y-1 font-mono text-xs break-all">
          <div><dt className="sr-only">Address</dt><dd>{request.host.address}</dd></div>
          <div><dt className="sr-only">Key type</dt><dd>{request.host.keyType}</dd></div>
          <div><dt className="sr-only">Fingerprint</dt><dd>{request.host.fingerprint}</dd></div>
        </dl>
        {error && <p role="alert" className="mt-3 text-sm text-term-red">{error}</p>}
        <div className="mt-5 flex justify-end gap-2">
          <button ref={cancelButton} type="button" className="rounded-md border border-border px-4 py-2" onClick={() => void resolve(false)}>Cancel</button>
          <button type="button" className="rounded-md bg-accent px-4 py-2 text-background" onClick={() => void resolve(true)}>Trust</button>
        </div>
      </div>
    </div>
  )
}
