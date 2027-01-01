import { useEffect, useLayoutEffect, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react'
import { useValue } from '@legendapp/state/react'
import { Terminal, type FontWeight } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebglAddon } from '@xterm/addon-webgl'
import { UnicodeGraphemesAddon } from '@xterm/addon-unicode-graphemes'
import { GetSettings, PasteClipboardImage, PasteImageData, ResizeTab } from '../../../bindings/tmiix/app'
import { ClipboardGetText, ClipboardSetText, EventsOn } from '../../lib/runtime'
import { isMac, matchAction } from '../../lib/keybindings'
import { getTheme } from '../../themes'
import { ui$ } from '../../state/ui'
import { keyRow$ } from '../../state/keyRow'
import { runbookDialog$, snippetEditor$ } from '../../state/snippets'
import { canOpenTmuxHere, checkTabForSession, handleTabReadyFromBackend, openTmuxHere, reconnectTab, updateTabLabel } from '../../state/tabs'
import type { Tab } from '../../types'
import { useContextMenu } from '../../lib/useContextMenu'
import { SidebarSectionMenu, type SectionMenuItem } from '../sidebar/SidebarSectionMenu'

import { isMobile } from '../../lib/platform'
import { openTerminalLink } from '../../lib/openLink'
import { pasteText } from '../../lib/pasteText'
import { storeTerminalSize } from '../../lib/storage'
import { consumeTerminalModifiers, defaultTerminalModifiers, terminalKeySequence, type TerminalModifiers } from '../../lib/terminalKeys'
import { forgetTabInput, writeTab } from '../../lib/tabInput'
import { symbolFontFallback } from '../../lib/terminalFont'
import { bindTerminalTextInput } from '../../lib/terminalTextInput'
import { bindTerminalTouch, linesPerWheel } from '../../lib/terminalTouch'
import { tmuxPrefixLabel, tmuxPrefixSequence } from '../../lib/tmuxPrefix'
import { AndroidTerminalBar } from './AndroidTerminalBar'
import { useTmuxWindows } from './useTmuxWindows'

const XTERM_SECONDARY_DA_RESPONSE = '[>0;276;0c'
const ENABLE_WEBGL = !isMac
// Arrow keys, which scrolling by touch can also send, and mouse clicks.
const MOVES_CURSOR = /^\x1b(?:[O[][A-D]|\[<[0-2];)/
const DEFAULT_FONT = {
  family: '"JetBrains Mono", "SF Mono", "Menlo", "Consolas", monospace',
  size: 13,
  lineHeight: 1,
  letterSpacing: 0,
  weight: '400' as FontWeight,
  boldWeight: '700' as FontWeight,
}

async function handleTerminalPaste(tabId: string, terminal: Terminal) {
  try {
    const path = await PasteClipboardImage(tabId)
    if (path) {
      terminal.paste(path)
      return
    }
  } catch (err) {
    console.error('[tmiix paste] image failed', err)
  }
  try {
    const text = await ClipboardGetText()
    if (text) terminal.paste(text)
  } catch (err) {
    console.error('[tmiix paste] text failed', err)
  }
}

function clipboardImageFile(event: ClipboardEvent): File | null {
  const items = event.clipboardData?.items
  if (!items) return null
  for (const item of items) {
    if (!item.type.startsWith('image/')) continue
    const file = item.getAsFile()
    if (file) return file
  }
  return null
}

function imageExtFromMime(mime: string): string {
  switch (mime.toLowerCase()) {
    case 'image/jpeg':
    case 'image/jpg':
      return 'jpg'
    case 'image/gif':
      return 'gif'
    case 'image/webp':
      return 'webp'
    case 'image/bmp':
      return 'bmp'
    case 'image/png':
    default:
      return 'png'
  }
}

function bytesToBase64(bytes: Uint8Array): string {
  let binary = ''
  const chunkSize = 0x8000
  for (let i = 0; i < bytes.length; i += chunkSize) {
    const chunk = bytes.subarray(i, i + chunkSize)
    binary += String.fromCharCode(...chunk)
  }
  return btoa(binary)
}

async function handleImagePaste(tabId: string, terminal: Terminal, file: File) {
  console.log('[tmiix paste] image file detected', { tabId, type: file.type, size: file.size })
  try {
    const bytes = new Uint8Array(await file.arrayBuffer())
    console.log('[tmiix paste] image bytes read', { tabId, bytes: bytes.length })
    const path = await PasteImageData(tabId, bytesToBase64(bytes), imageExtFromMime(file.type))
    console.log('[tmiix paste] image staged', { tabId, path })
    if (path) terminal.paste(path)
  } catch (err) {
    console.error('[tmiix paste] image failed', err)
  }
}

async function handlePasteEvent(tabId: string, terminal: Terminal, event: ClipboardEvent) {
  console.log('[tmiix paste] paste event', { tabId })
  event.preventDefault()
  event.stopPropagation()

  const file = clipboardImageFile(event)
  if (file) {
    await handleImagePaste(tabId, terminal, file)
    return
  }

  console.log('[tmiix paste] no image file in paste event; trying native clipboard image', { tabId })
  try {
    const path = await PasteClipboardImage(tabId)
    console.log('[tmiix paste] native clipboard image path', { tabId, path })
    if (path) {
      terminal.paste(path)
      return
    }
  } catch (err) {
    console.error('[tmiix paste] native clipboard image failed', err)
  }

  const eventText = event.clipboardData?.getData('text/plain') ?? ''
  console.log('[tmiix paste] falling back to text paste', { tabId, eventTextLength: eventText.length })
  if (eventText) {
    terminal.paste(eventText)
    return
  }

  try {
    const text = await ClipboardGetText()
    console.log('[tmiix paste] runtime clipboard text fallback', { tabId, textLength: text?.length ?? 0 })
    if (text) terminal.paste(text)
  } catch (err) {
    console.error('[tmiix paste] text failed', err)
  }
}

const MODIFIER_ONLY_KEYS = new Set([
  'Shift',
  'Control',
  'Alt',
  'Meta',
  'AltGraph',
  'CapsLock',
  'NumLock',
  'ScrollLock',
  'OS',
  'Super',
  'Hyper',
])

function isAppTextEntry(el: Element | null): boolean {
  if (!el) return false
  if (el.closest('.terminal-host')) return false
  if (el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement) return true
  if (el instanceof HTMLInputElement) {
    return !['button', 'checkbox', 'radio', 'submit', 'reset', 'range', 'color', 'file'].includes(el.type)
  }
  return (el as HTMLElement).isContentEditable === true
}

function isAppInteractiveControl(el: Element | null): boolean {
  if (!el || el === document.body || el === document.documentElement) return false
  if (el.closest('.terminal-host')) return false
  if (el instanceof HTMLButtonElement || el instanceof HTMLAnchorElement || el instanceof HTMLInputElement) {
    return true
  }
  return el instanceof HTMLElement && el.tabIndex >= 0
}

function resizeTab(tabId: string, cols: number, rows: number) {
  void ResizeTab(tabId, cols, rows)
  // The app starts without the keyboard.
  if (isMobile() && !isKeyboardOpen()) storeTerminalSize(cols, rows)
}

function isKeyboardOpen(): boolean {
  return window.innerHeight < window.screen.height * 0.75
}

function hasOpenOverlay(): boolean {
  return document.querySelector('[role="dialog"], [role="menu"]') !== null
}

interface TerminalTabProps {
  tab: Tab
  tabId: string
  active: boolean
  themeId: string
  onClosed: (clean: boolean) => void
}

export function TerminalTab({ tab, tabId, active, themeId, onClosed }: TerminalTabProps) {
  const hostRef = useRef<HTMLDivElement | null>(null)
  const termRef = useRef<Terminal | null>(null)
  const fitRef = useRef<FitAddon | null>(null)
  const android = isMobile()
  const modifiersRef = useRef(defaultTerminalModifiers)
  const bypassModifiers = useRef(false)
  const pendingTmuxKey = useRef(false)
  const textInputRef = useRef<ReturnType<typeof bindTerminalTextInput>>(undefined)
  const [modifiers, setModifierDisplay] = useState(defaultTerminalModifiers)
  const setModifiers = (next: TerminalModifiers) => {
    modifiersRef.current = next
    setModifierDisplay(next)
  }
  const sendUnmodified = (terminal: Terminal, text: string) => {
    bypassModifiers.current = true
    try {
      terminal.input(text, true)
    } finally {
      bypassModifiers.current = false
    }
  }
  const menu = useContextMenu()
  const onClosedRef = useRef(onClosed)
  onClosedRef.current = onClosed
  const tabRef = useRef(tab)
  tabRef.current = tab
  const activeRef = useRef(active)
  activeRef.current = active
  const paletteOpen = useValue(ui$.palette.open)
  const commandPaletteOpen = useValue(ui$.commandPalette.open)
  const remotePaletteOpen = useValue(ui$.remotePalette.open)
  const askpassOpen = useValue(ui$.askpass.open)
  const confirmOpen = useValue(ui$.confirm.open)
  const aboutOpen = useValue(ui$.aboutOpen)
  const shortcutsOpen = useValue(ui$.shortcutsOpen)
  const runbookDialogOpen = useValue(runbookDialog$.open)
  const overlayOpen =
    paletteOpen ||
    commandPaletteOpen ||
    remotePaletteOpen ||
    askpassOpen ||
    confirmOpen ||
    aboutOpen ||
    shortcutsOpen ||
    runbookDialogOpen
  // The desktop snippet editor floats beside the terminal; while it is open the
  // terminal stops pulling focus and redirecting keys, and reclaims focus once
  // it closes.
  const snippetEditorOpen = useValue(snippetEditor$.open)
  const sidebarCollapsed = useValue(ui$.sidebarCollapsed)
  const sidebarView = useValue(ui$.sidebarView)
  // Mirrors when Sidebar renders the overlay.
  const editorHoldsFocus = !android && snippetEditorOpen && !sidebarCollapsed && sidebarView === 'snippets'
  const disconnected = tab.status === 'disconnected'
  const tmux = useTmuxWindows(tab, android && active, () => termRef.current?.cols ?? 80)
  const tmuxRef = useRef(tmux)
  tmuxRef.current = tmux
  // tmux's own default until the session has told us its prefix.
  const tmuxPrefix = tmux.state && tmuxPrefixSequence(tmux.state.prefix) !== undefined ? tmux.state.prefix : 'C-b'

  useEffect(() => {
    if (!hostRef.current) return

    const terminal = new Terminal({
      cursorBlink: true,
      fontFamily: DEFAULT_FONT.family,
      fontSize: DEFAULT_FONT.size,
      lineHeight: DEFAULT_FONT.lineHeight,
      letterSpacing: DEFAULT_FONT.letterSpacing,
      fontWeight: DEFAULT_FONT.weight,
      fontWeightBold: DEFAULT_FONT.boldWeight,
      theme: getTheme(themeId).theme,
      allowTransparency: false,
      convertEol: false,
      drawBoldTextInBrightColors: false,
      scrollback: 5000,
      allowProposedApi: true,
      // The default opens the link with window.open(), which loads it in the
      // app's own WebView on Android.
      linkHandler: { activate: (_event, url) => void openTerminalLink(url) },
    })

    // Every paste goes through here, including those from the text input.
    const paste = terminal.paste.bind(terminal)
    terminal.paste = (text) => paste(pasteText(text))

    const fit = new FitAddon()
    terminal.loadAddon(fit)

    try {
      const unicodeGraphemesAddon = new UnicodeGraphemesAddon()
      terminal.loadAddon(unicodeGraphemesAddon)
      if (terminal.unicode) {
        terminal.unicode.activeVersion = '15-graphemes'
      }
    } catch (e) {
      console.error('Failed to load UnicodeGraphemesAddon:', e)
    }

    terminal.open(hostRef.current)

    const pasteTarget = hostRef.current
    const touch = android ? bindTerminalTouch(
      pasteTarget,
      terminal,
      () => linesPerWheel(tmuxRef.current.state?.windows.find((item) => item.active)?.command),
      (left) => {
        textInputRef.current?.finish()
        tmuxRef.current.cyclePane(left)
      },
    ) : undefined
    const onPaste = (event: ClipboardEvent) => {
      textInputRef.current?.finish()
      void handlePasteEvent(tabId, terminal, event)
    }
    pasteTarget.addEventListener('paste', onPaste, true)

    // Forward mouse drag (held motion) and release to tmux even when the
    // mouse protocol was enabled *after* mousedown. xterm.js only attaches
    // its document-level mousemove/mouseup listeners at mousedown time, so
    // when an app like tmux turns on 1002/1003 in response to the right-
    // click that opened a display-menu, motion-while-held AND the eventual
    // release are otherwise lost (broken hover highlight; slow menu commit).
    // xterm dedupes via its own _lastEvent, so this won't double-send.
    const sendCoreMouse = (ev: MouseEvent, button: number, action: number) => {
      const core = (terminal as unknown as { _core: any })._core
      const coreMouseService = core?.coreMouseService
      const mouseService = core?._mouseService
      const screenElement = core?.screenElement
      if (!coreMouseService?.areMouseEventsActive || !mouseService || !screenElement) return
      const pos = mouseService.getMouseReportCoords(ev, screenElement)
      if (!pos) return
      coreMouseService.triggerMouseEvent({
        col: pos.col,
        row: pos.row,
        x: pos.x,
        y: pos.y,
        button,
        action,
        ctrl: ev.ctrlKey,
        alt: ev.altKey,
        shift: ev.shiftKey,
      })
    }
    const buttonMask = (button: number) => (button === 0 ? 1 : button === 1 ? 4 : button === 2 ? 2 : 0)
    let terminalMouseButtons = 0
    const onDocMouseDown = (ev: MouseEvent) => {
      const mask = buttonMask(ev.button)
      if (!mask) return
      if (pasteTarget.contains(ev.target as Node) && activeRef.current) {
        terminalMouseButtons |= mask
      } else {
        terminalMouseButtons &= ~mask
      }
    }
    const onDocDragMotion = (ev: MouseEvent) => {
      if (!terminalMouseButtons) return
      terminalMouseButtons &= ev.buttons
      if (!terminalMouseButtons || !activeRef.current) return
      const button =
        terminalMouseButtons & 1 ? 0 /* LEFT */ : terminalMouseButtons & 4 ? 1 /* MIDDLE */ : terminalMouseButtons & 2 ? 2 /* RIGHT */ : 3 /* NONE */
      if (button === 3) return
      sendCoreMouse(ev, button, 32 /* MOVE */)
    }
    const onDocMouseUp = (ev: MouseEvent) => {
      const mask = buttonMask(ev.button)
      if (!mask || !(terminalMouseButtons & mask)) return
      terminalMouseButtons &= ~mask
      sendCoreMouse(ev, ev.button, 0 /* UP */)
    }
    document.addEventListener('mousedown', onDocMouseDown, true)
    document.addEventListener('mousemove', onDocDragMotion)
    document.addEventListener('mouseup', onDocMouseUp)

    terminal.attachCustomKeyEventHandler((event) => {
      if (event.type !== 'keydown') return true
      const action = matchAction(event)
      if (android) {
        // The keyboard changed the text, which textInput handles.
        if (event.keyCode === 229) return false
        if (!MODIFIER_ONLY_KEYS.has(event.key)) textInputRef.current?.finish()
      }
      if (action === 'terminal.copy') {
        if (!terminal.hasSelection()) return true
        event.preventDefault()
        void ClipboardSetText(terminal.getSelection())
        return false
      }
      if (action !== 'terminal.paste') return true
      event.preventDefault()
      void handleTerminalPaste(tabId, terminal)
      return false
    })

    terminal.parser.registerOscHandler(52, (data) => {
      const semi = data.indexOf(';')
      if (semi < 0) return true
      const payload = data.slice(semi + 1)
      if (payload === '?') return true
      try {
        const bin = atob(payload)
        const bytes = new Uint8Array(bin.length)
        for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i)
        const text = new TextDecoder().decode(bytes)
        void ClipboardSetText(text)
      } catch {
        // ignore malformed base64
      }
      return true
    })

    if (ENABLE_WEBGL) {
      try {
        const webgl = new WebglAddon(true)
        webgl.onContextLoss(() => webgl.dispose())
        terminal.loadAddon(webgl)
      } catch {
        // WebGL unavailable; fall back to default renderer.
      }
    }

    fit.fit()

    termRef.current = terminal
    fitRef.current = fit

    const sync = () => {
      fit.fit()
      const d = fit.proposeDimensions()
      if (d) resizeTab(tabId, d.cols, d.rows)
    }

    const mapTypedCharacter = (text: string) => {
      const current = modifiersRef.current
      if (!/^[ -~]$/.test(text)) return undefined
      if (current.ctrl === 'off' && !current.alt && !pendingTmuxKey.current) return undefined
      if (pendingTmuxKey.current) tmuxRef.current.refreshSoon()
      pendingTmuxKey.current = false
      const data = terminalKeySequence(text, current, terminal.modes.applicationCursorKeysMode)
      setModifiers(consumeTerminalModifiers(current))
      return data
    }

    const data = terminal.onData((d) => {
      if (d === XTERM_SECONDARY_DA_RESPONSE) return
      if (!bypassModifiers.current && MOVES_CURSOR.test(d)) textInputRef.current?.finish()
      writeTab(tabId, android && !bypassModifiers.current ? mapTypedCharacter(d) ?? d : d)
    })

    const textInput = android ? bindTerminalTextInput(pasteTarget, terminal, {
      send: (text) => sendUnmodified(terminal, text),
      mapCharacter: mapTypedCharacter,
    }) : undefined
    textInputRef.current = textInput

    const title = terminal.onTitleChange((t) => {
      if (t) updateTabLabel(tabId, t)
    })

    // A shell tab entering the alternate screen means a full-screen program
    // just started — possibly a tmux client the app doesn't know about yet
    // (e.g. `tmux new-session` typed by hand or run by a ~/bin script).
    const buffer = terminal.buffer.onBufferChange((buf) => {
      if (buf.type === 'alternate') checkTabForSession(tabId)
    })

    // Debounced so a drag-in-progress doesn't spam the clipboard bridge, and
    // guarded so clearing the selection never wipes the clipboard.
    let copyOnSelect = false
    let copyOnSelectTimer: number | undefined
    const selection = terminal.onSelectionChange(() => {
      if (!copyOnSelect) return
      window.clearTimeout(copyOnSelectTimer)
      copyOnSelectTimer = window.setTimeout(() => {
        const text = terminal.getSelection()
        if (text) void ClipboardSetText(text)
      }, 150)
    })

    const ro = new ResizeObserver(() => sync())
    ro.observe(hostRef.current)

    let resetBeforeData = false
    const offData = EventsOn(`terminal:data:${tabId}`, (chunk: string) => {
      const bin = atob(chunk)
      const bytes = new Uint8Array(bin.length)
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i)
      if (resetBeforeData) terminal.write('\x1bc')
      resetBeforeData = false
      terminal.write(bytes)
    })
    let reconnectingStream = false
    const offClosed = EventsOn(`terminal:closed:${tabId}`, (clean: boolean) => {
      touch?.stop()
      textInput?.discard()
      forgetTabInput(tabId)
      if (clean === false) reconnectingStream = true
      onClosedRef.current(clean ?? true)
    })
    const offReady = EventsOn(`terminal:ready:${tabId}`, () => {
      if (reconnectingStream && (tabRef.current.kind === 'remote' || tabRef.current.kind === 'session')) {
        // tmux repaints from a fresh terminal state. A new plain shell
        // cannot repaint the previous shell's output. Keep the old screen until
        // the new one arrives, rather than show an empty one.
        resetBeforeData = true
      }
      reconnectingStream = false
      sync()
      handleTabReadyFromBackend(tabId)
    })

    window.setTimeout(sync, 50)

    let disposed = false
    void Promise.all([GetSettings(), symbolFontFallback()])
      .then(([settings, symbols]) => {
        if (disposed) return
        copyOnSelect = settings.copyOnSelect ?? false
        terminal.options.fontFamily = (settings.font?.family || DEFAULT_FONT.family) + symbols
        terminal.options.fontSize = settings.font?.size || DEFAULT_FONT.size
        terminal.options.lineHeight = settings.font?.lineHeight || DEFAULT_FONT.lineHeight
        terminal.options.letterSpacing = settings.font?.letterSpacing ?? DEFAULT_FONT.letterSpacing
        terminal.options.fontWeight = DEFAULT_FONT.weight
        terminal.options.fontWeightBold = DEFAULT_FONT.boldWeight
        sync()
      })
      .catch(() => {})

    if (typeof document !== 'undefined' && document.fonts?.ready) {
      void document.fonts.ready.then(() => {
        if (disposed) return
        sync()
        terminal.refresh(0, terminal.rows - 1)
      })
    }

    return () => {
      disposed = true
      forgetTabInput(tabId)
      ro.disconnect()
      touch?.dispose()
      textInput?.dispose()
      textInputRef.current = undefined
      pasteTarget.removeEventListener('paste', onPaste, true)
      document.removeEventListener('mousedown', onDocMouseDown, true)
      document.removeEventListener('mousemove', onDocDragMotion)
      document.removeEventListener('mouseup', onDocMouseUp)
      data.dispose()
      title.dispose()
      buffer.dispose()
      window.clearTimeout(copyOnSelectTimer)
      selection.dispose()
      offData()
      offClosed()
      offReady()
      terminal.dispose()
      termRef.current = null
      fitRef.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tabId])

  useEffect(() => {
    if (termRef.current) termRef.current.options.theme = getTheme(themeId).theme
  }, [themeId])

  useEffect(() => {
    if (!active || overlayOpen || disconnected) return
    const id = window.setTimeout(() => {
      const fit = fitRef.current
      const term = termRef.current
      // WebGL tabs can share a glyph atlas. Repaint this tab without clearing
      // glyphs that another tab still uses.
      term?.refresh(0, term.rows - 1)
      if (fit) {
        fit.fit()
        const d = fit.proposeDimensions()
        if (d) resizeTab(tabId, d.cols, d.rows)
      }
      if (!android && !editorHoldsFocus && !hasOpenOverlay() && !isAppTextEntry(document.activeElement)) term?.focus()
    }, 0)
    return () => window.clearTimeout(id)
  }, [active, tabId, overlayOpen, disconnected, android, editorHoldsFocus])

  // Hand the keyboard over to the new tab before the browser takes the focus from
  // the hidden one. Closing the keyboard would resize every terminal.
  useLayoutEffect(() => {
    if (!android || !active || !isKeyboardOpen()) return
    const focused = document.activeElement
    if (focused?.classList.contains('xterm-helper-textarea') && !hostRef.current?.contains(focused)) termRef.current?.focus()
  }, [android, active])

  // Keep the active terminal receiving input unless focus is legitimately in an
  // app UI input component or an overlay (dialog/menu) is open.
  useEffect(() => {
    if (!active || overlayOpen || editorHoldsFocus || disconnected) return
    let timer: number | undefined
    const scheduleFocusRestore = () => {
      window.clearTimeout(timer)
      timer = window.setTimeout(() => {
        if (hasOpenOverlay()) return
        if (isAppTextEntry(document.activeElement)) return
        const selection = window.getSelection()
        if (selection && !selection.isCollapsed) return
        termRef.current?.focus()
      }, 0)
    }
    const onClick = (event: MouseEvent) => {
      const host = hostRef.current
      if (!host || host.contains(event.target as Node)) return
      scheduleFocusRestore()
    }
    const onPointerEnd = () => {
      const host = hostRef.current
      if (!host || host.contains(document.activeElement)) return
      scheduleFocusRestore()
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented) return
      if (MODIFIER_ONLY_KEYS.has(event.key)) return
      const host = hostRef.current
      const term = termRef.current
      if (!host || !term) return
      const target = event.target instanceof Element ? event.target : null
      if (host.contains(target) || host.contains(document.activeElement)) return
      if (hasOpenOverlay()) return
      if (isAppTextEntry(target) || isAppTextEntry(document.activeElement)) return
      if (isAppInteractiveControl(target) || isAppInteractiveControl(document.activeElement)) return
      if (event.key === 'Tab' && !event.ctrlKey && !event.altKey && !event.metaKey) return

      const selection = window.getSelection()
      if (selection && !selection.isCollapsed && (event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === 'c') {
        return
      }

      term.focus()
      const textarea = term.textarea
      if (!textarea) return
      const forwarded = new KeyboardEvent('keydown', {
        key: event.key,
        code: event.code,
        keyCode: event.keyCode,
        which: event.which,
        location: event.location,
        ctrlKey: event.ctrlKey,
        shiftKey: event.shiftKey,
        altKey: event.altKey,
        metaKey: event.metaKey,
        repeat: event.repeat,
        bubbles: false,
        cancelable: true,
      })
      textarea.dispatchEvent(forwarded)
      if (forwarded.defaultPrevented) {
        event.preventDefault()
      }
    }
    if (!android) {
      document.addEventListener('click', onClick)
      document.addEventListener('pointerup', onPointerEnd)
      document.addEventListener('pointercancel', onPointerEnd)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('click', onClick)
      document.removeEventListener('pointerup', onPointerEnd)
      document.removeEventListener('pointercancel', onPointerEnd)
      window.removeEventListener('keydown', onKeyDown)
      window.clearTimeout(timer)
    }
  }, [active, overlayOpen, editorHoldsFocus, disconnected, android])

  useEffect(() => {
    if (android || tab.status !== 'connected') return
    const id = window.setTimeout(() => {
      const fit = fitRef.current
      if (fit) {
        fit.fit()
        const size = fit.proposeDimensions()
        if (size) resizeTab(tabId, size.cols, size.rows)
      }
      if (
        active &&
        !overlayOpen &&
        !hasOpenOverlay() &&
        !editorHoldsFocus &&
        !isAppTextEntry(document.activeElement)
      ) {
        termRef.current?.focus()
      }
    }, 50)
    return () => window.clearTimeout(id)
  }, [android, tab.status, tabId, active, overlayOpen, editorHoldsFocus])

  // Without its key, a modifier could not be seen or turned off.
  const rowKeys = useValue(keyRow$.row.keys)
  useEffect(() => {
    const current = modifiersRef.current
    const ctrl = rowKeys.includes('Ctrl') ? current.ctrl : 'off'
    const alt = rowKeys.includes('Alt') && current.alt
    if (ctrl !== current.ctrl || alt !== current.alt) setModifiers({ ctrl, alt })
  }, [rowKeys])

  const sendExtraKey = (key: string) => {
    const terminal = termRef.current
    if (!terminal) return
    textInputRef.current?.finish()
    const current = modifiersRef.current
    const data = key === 'tmux'
      ? tmuxPrefixSequence(tmuxPrefix) ?? '\x02'
      : terminalKeySequence(key, current, terminal.modes.applicationCursorKeysMode)
    if (pendingTmuxKey.current) tmux.refreshSoon()
    pendingTmuxKey.current = key === 'tmux'
    sendUnmodified(terminal, data)
    setModifiers(consumeTerminalModifiers(current))
  }

  const contextItems: SectionMenuItem[] = canOpenTmuxHere(tab)
    ? [{ kind: 'button', label: 'Open tmux session here', onClick: () => void openTmuxHere(tab.id) }]
    : []
  const handleContextMenu = (event: ReactMouseEvent) => {
    if (active && contextItems.length > 0) {
      menu.onContextMenu(event)
      return
    }
    event.preventDefault()
    event.stopPropagation()
  }

  return (
    <div
      className={`absolute inset-0 ${android ? 'flex flex-col' : ''} ${active ? '' : 'invisible pointer-events-none'}`}
      onContextMenu={handleContextMenu}
    >
      <div
        ref={hostRef}
        inert={disconnected}
        className={'terminal-host isolate overflow-hidden ' + (android ? 'terminal-host-bottom relative flex-1 min-h-0 touch-none' : 'absolute inset-0')}
      />
      {/* Also in hidden tabs, so that switching to one does not resize it. */}
      {android && (
        <AndroidTerminalBar
          active={active}
          disabled={disconnected || tab.status === 'reconnecting'}
          windows={tmux.state?.windows ?? []}
          serverName={tab.serverName}
          sessionName={tab.sessionName}
          onSelectWindow={(id) => {
            textInputRef.current?.finish()
            tmux.selectWindow(id)
          }}
          onToggleZoom={tmux.toggleZoom}
          tmuxPrefix={tmuxPrefixLabel(tmuxPrefix)}
          modifiers={modifiers}
          setModifiers={setModifiers}
          sendKey={sendExtraKey}
        />
      )}
      {tab.status === 'reconnecting' ? (
        <div role="status" className="pointer-events-none absolute top-3 right-3 flex items-center gap-2 rounded-lg border border-border bg-surface/95 px-3 py-2 text-sm text-foreground shadow-lg">
          <span className="h-4 w-4 animate-spin rounded-full border-2 border-border-strong border-t-transparent" />
          Reconnecting… {tab.reconnectAttempt ? `(attempt ${tab.reconnectAttempt})` : ''}
        </div>
      ) : disconnected ? (
        <div className="absolute inset-0 flex items-center justify-center bg-background/70 backdrop-blur-[2px]">
          <div className="flex flex-col items-center gap-3 rounded-lg border border-border bg-surface/95 px-6 py-5 text-center shadow-lg">
            <div className="text-sm text-foreground-strong">{tab.locked ? 'Locked' : 'Connection lost'}</div>
            <div className="text-xs text-foreground-muted max-w-[240px]">
              {tab.locked
                ? `Unlock your SSH key to reconnect to ${tab.serverName}.`
                : `Couldn't reconnect to ${tab.serverName ?? 'the server'}.`}
            </div>
            <button
              className="mt-1 inline-flex items-center justify-center rounded-[6px] border border-accent-muted/60 bg-accent-soft px-3 py-1.5 text-xs text-foreground-strong hover:bg-accent-soft/80 transition-colors"
              style={{ '--wails-draggable': 'no-drag' } as any}
              onClick={() => reconnectTab(tabId)}
              type="button"
            >
              {tab.locked ? 'Unlock' : 'Reconnect'}
            </button>
          </div>
        </div>
      ) : null}
      {active && menu.open && contextItems.length > 0 ? (
        <SidebarSectionMenu items={contextItems} position={menu.position} innerRef={menu.ref} onClose={menu.close} />
      ) : null}
    </div>
  )
}
