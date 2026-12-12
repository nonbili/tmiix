import { errorMessage } from '../../lib/errors'
import { useValue } from '@legendapp/state/react'
import { sshKeys$ } from '../../state/sshKeys'
import { useEffect, useRef, useState } from 'react'
import { FileSliders, Info, Keyboard, KeyRound, Lock, Menu, Palette, Plus, Power, RefreshCw, Shield } from 'lucide-react'
import { Quit } from '../../lib/runtime'
import { OpenSettingsFile } from '../../../bindings/tmiix/app'
import { openAbout, openCommandPalette, openRemotePalette, openShortcuts } from '../../state/ui'
import { showToast } from '../../state/toasts'
import { reloadSettings } from '../../lib/reloadSettings'
import { isAndroid } from '../../lib/platform'
import { openKeyRowEditor } from '../../state/keyRow'
import { lockNow } from '../../state/lock'
import { IconButton } from '../button/IconButton'

interface MenuItemProps {
  icon: React.ReactNode
  label: string
  onClick: () => void
}

function MenuItem({ icon, label, onClick }: MenuItemProps) {
  return (
    <button
      className="w-full flex items-center gap-2.5 text-left text-[12px] leading-5 normal-case tracking-normal text-foreground hover:text-foreground-strong hover:bg-muted bg-transparent border-0 cursor-pointer rounded-[4px] px-2.5 py-1.5 transition-colors group whitespace-nowrap"
      onClick={onClick}
      type="button"
    >
      <span className="text-foreground-subtle group-hover:text-foreground shrink-0">{icon}</span>
      <span>{label}</span>
    </button>
  )
}

export function TopBarMenu() {
  const nativeSSH = useValue(sshKeys$.enabled)
  const android = isAndroid()
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    if (!open) return

    const handlePointerDown = (event: MouseEvent) => {
      if (ref.current?.contains(event.target as Node)) return
      setOpen(false)
    }
    const handleEscape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }

    window.addEventListener('mousedown', handlePointerDown)
    window.addEventListener('contextmenu', handlePointerDown)
    window.addEventListener('keydown', handleEscape)
    return () => {
      window.removeEventListener('mousedown', handlePointerDown)
      window.removeEventListener('contextmenu', handlePointerDown)
      window.removeEventListener('keydown', handleEscape)
    }
  }, [open])

  const close = () => setOpen(false)

  return (
    <div ref={ref} className="relative shrink-0">
      <IconButton
        icon={<Menu size={14} strokeWidth={1.8} />}
        title="App menu"
        aria-label="App menu"
        aria-expanded={open}
        size={28}
        className="text-foreground-muted hover:text-foreground-strong hover:bg-elevated border border-transparent hover:border-border rounded-[6px]"
        onClick={() => setOpen((v) => !v)}
      />
      {open ? (
        <div role="menu" className="absolute top-[calc(100%+6px)] right-0 z-40 min-w-[216px] rounded-[8px] border border-border/90 bg-elevated/98 p-1.5 shadow-[0_18px_48px_rgba(0,0,0,0.38)] animate-in slide-in-from-top-2 duration-150">
          <MenuItem
            icon={<Palette size={13} strokeWidth={1.7} />}
            label="Terminal theme"
            onClick={() => {
              close()
              openCommandPalette('theme')
            }}
          />
          <MenuItem
            icon={<Palette size={13} strokeWidth={1.7} />}
            label="UI theme"
            onClick={() => {
              close()
              openCommandPalette('ui-theme')
            }}
          />
          <MenuItem
            icon={<Plus size={13} strokeWidth={1.8} />}
            label="Connect to server"
            onClick={() => {
              close()
              openRemotePalette(false)
            }}
          />
          {nativeSSH && (
            <>
              <MenuItem icon={<Plus size={13} />} label="Add SSH server" onClick={() => {
                close()
                sshKeys$.serverEditor.set({})
              }} />
              <MenuItem icon={<KeyRound size={13} />} label="SSH keys" onClick={() => {
                close()
                sshKeys$.managerOpen.set(true)
              }} />
              <MenuItem icon={<Shield size={13} />} label="Known hosts" onClick={() => {
                close()
                sshKeys$.knownHostsOpen.set(true)
              }} />
            </>
          )}
          {android && (
            <>
              <MenuItem icon={<Keyboard size={13} strokeWidth={1.7} />} label="Key row" onClick={() => {
                close()
                openKeyRowEditor()
              }} />
              <MenuItem icon={<Lock size={13} />} label="Lock now" onClick={() => {
                close()
                void lockNow()
              }} />
            </>
          )}
          <div className="mx-1 my-1 border-t border-border/60" />
          {!android && (
            <>
              <MenuItem
                icon={<Keyboard size={13} strokeWidth={1.7} />}
                label="Keyboard shortcuts"
                onClick={() => {
                  close()
                  openShortcuts()
                }}
              />
              <MenuItem
                icon={<FileSliders size={13} strokeWidth={1.8} />}
                label="Open settings file"
                onClick={() => {
                  close()
                  OpenSettingsFile().catch((err) => {
                    const message = errorMessage(err)
                    showToast('error', `Failed to open settings: ${message}`)
                  })
                }}
              />
              <MenuItem
                icon={<RefreshCw size={13} strokeWidth={1.8} />}
                label="Reload settings"
                onClick={() => {
                  close()
                  reloadSettings()
                    .then(() => showToast('success', 'Settings reloaded'))
                    .catch((err) => {
                      const message = errorMessage(err)
                      showToast('error', `Failed to reload settings: ${message}`)
                    })
                }}
              />
            </>
          )}
          <MenuItem
            icon={<Info size={13} strokeWidth={1.7} />}
            label="About"
            onClick={() => {
              close()
              openAbout()
            }}
          />
          {!android && (
            <>
              <div className="mx-1 my-1 border-t border-border/60" />
              <MenuItem
                icon={<Power size={13} strokeWidth={1.7} />}
                label="Quit"
                onClick={() => {
                  close()
                  Quit()
                }}
              />
            </>
          )}
        </div>
      ) : null}
    </div>
  )
}
