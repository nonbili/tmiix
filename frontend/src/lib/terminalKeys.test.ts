import { describe, expect, it } from 'bun:test'
import {
  consumeTerminalModifiers,
  defaultTerminalModifiers,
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
    expect(terminalKeySequence('Interrupt', { ctrl: 'once', alt: true }, false)).toBe('\x03')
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
})
