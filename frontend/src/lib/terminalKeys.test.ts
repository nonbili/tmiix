import { describe, expect, it } from 'bun:test'
import {
  consumeTerminalModifiers,
  defaultTerminalModifiers,
  parseTerminalKey,
  terminalKeyLabel,
  terminalKeySequence,
  toggleTerminalCtrl,
} from './terminalKeys'

describe('terminal extra keys', () => {
  const ctrl = { ctrl: 'once', alt: false } as const
  const alt = { ctrl: 'off', alt: true } as const

  it('maps control, escape, tab and meta characters', () => {
    expect(terminalKeySequence('c', ctrl, false)).toBe('\x03')
    expect(terminalKeySequence(' ', ctrl, false)).toBe('\x00')
    expect(terminalKeySequence('?', ctrl, false)).toBe('\x7f')
    expect(terminalKeySequence('x', alt, false)).toBe('\x1bx')
    expect(terminalKeySequence('Esc', defaultTerminalModifiers, false)).toBe('\x1b')
    expect(terminalKeySequence('Tab', defaultTerminalModifiers, false)).toBe('\t')
    expect(terminalKeySequence('|', defaultTerminalModifiers, false)).toBe('|')
  })

  it('respects cursor mode and encodes modified arrows', () => {
    expect(terminalKeySequence('Up', defaultTerminalModifiers, false)).toBe('\x1b[A')
    expect(terminalKeySequence('Right', defaultTerminalModifiers, true)).toBe('\x1bOC')
    expect(terminalKeySequence('Left', ctrl, true)).toBe('\x1b[1;5D')
    expect(terminalKeySequence('Down', { ...ctrl, alt: true }, false)).toBe('\x1b[1;7B')
  })

  it('sends Enter and an interrupt', () => {
    expect(terminalKeySequence('Enter', defaultTerminalModifiers, false)).toBe('\r')
    expect(terminalKeySequence('Enter', { ctrl: 'off', alt: true }, false)).toBe('\x1b\r')
    expect(terminalKeySequence('Ctrl+C', { ctrl: 'once', alt: true }, false)).toBe('\x03')
  })

  it('sends Ctrl+D whatever the modifiers', () => {
    expect(terminalKeySequence('Ctrl+D', defaultTerminalModifiers, false)).toBe('\x04')
    expect(terminalKeySequence('Ctrl+D', { ctrl: 'locked', alt: true }, false)).toBe('\x04')
  })

  it('supports one-shot and double-tap lock', () => {
    expect(toggleTerminalCtrl('off', false)).toBe('once')
    expect(toggleTerminalCtrl('once', false)).toBe('off')
    expect(toggleTerminalCtrl('once', true)).toBe('locked')
    expect(toggleTerminalCtrl('locked', false)).toBe('off')
    expect(consumeTerminalModifiers({ ...ctrl, alt: true })).toEqual(defaultTerminalModifiers)
    expect(consumeTerminalModifiers({ ctrl: 'locked', alt: true })).toEqual({ ctrl: 'locked', alt: false })
  })

  it('encodes keys with their own modifiers and function keys', () => {
    const send = (key: string, applicationCursor = false) => terminalKeySequence(key, defaultTerminalModifiers, applicationCursor)
    expect(send('Shift+Tab')).toBe('\x1b[Z')
    expect(send('Alt+b')).toBe('\x1bb')
    expect(send('Ctrl+Alt+X')).toBe('\x1b\x18')
    expect(send('Ctrl+Shift+Left')).toBe('\x1b[1;6D')
    expect(send('Home', true)).toBe('\x1bOH')
    expect(send('PageUp')).toBe('\x1b[5~')
    expect(send('Ctrl+Delete')).toBe('\x1b[3;5~')
    expect(send('F1')).toBe('\x1bOP')
    expect(send('Alt+F4')).toBe('\x1b[1;3S')
    expect(send('F12')).toBe('\x1b[24~')
    expect(send('Backspace')).toBe('\x7f')
    expect(send('+')).toBe('+')
    expect(['3', '7', '8', '/'].map((key) => send('Ctrl+' + key))).toEqual(['\x1b', '\x1f', '\x7f', '\x1f'])
    expect(send('Alt++')).toBe('\x1b+')
  })

  it('sends a key without Ctrl when terminals have no such combination', () => {
    expect(terminalKeySequence('1', ctrl, false)).toBe('1')
    expect(terminalKeySequence('Enter', ctrl, false)).toBe('\r')
  })

  it('normalizes keys and rejects those that cannot be sent', () => {
    expect(parseTerminalKey('ctrl+d')).toBe('Ctrl+D')
    expect(parseTerminalKey('Alt+Ctrl+left')).toBe('Ctrl+Alt+Left')
    expect(parseTerminalKey('Alt+b')).toBe('Alt+b')
    expect(parseTerminalKey('Alt+B')).toBe('Alt+B')
    expect(parseTerminalKey('+')).toBe('+')
    expect(parseTerminalKey('Ctrl+ ')).toBe('Ctrl+Space')
    expect(parseTerminalKey('é')).toBe('é')
    for (const key of ['', 'Ctrl+', 'ab', 'Ctrl+1', 'Ctrl+Enter', 'Shift+a', 'Shift+Enter', '\n', 'toString']) {
      expect(parseTerminalKey(key)).toBeUndefined()
    }
  })

  it('labels keys', () => {
    expect(terminalKeyLabel('Up')).toBe('↑')
    expect(terminalKeyLabel('Ctrl+D')).toBe('^D')
    expect(terminalKeyLabel('Shift+Tab')).toBe('⇧Tab')
    expect(terminalKeyLabel('Alt+b')).toBe('Alt+b')
    expect(terminalKeyLabel('tmux')).toBe('tmux')
  })
})
