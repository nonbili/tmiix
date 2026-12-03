import { describe, expect, it } from 'bun:test'
import {
  canSaveNewTabTarget,
  defaultNewTabTarget,
  formatInheritedTabLabel,
  normalizeSnippetBody,
  resolveSnippetRunTarget,
  snippetCommand,
} from './snippets'

describe('normalizeSnippetBody', () => {
  it('removes spaces after continuation backslashes and normalizes CRLF', () => {
    expect(normalizeSnippetBody('echo \\ \t\r\n  hello \t\r\n\r\n \t')).toBe('echo \\\n  hello')
  })

  it('preserves indentation, interior whitespace, and blank lines', () => {
    expect(normalizeSnippetBody('  echo "a  b"\n\n\techo done\n')).toBe('  echo "a  b"\n\n\techo done')
  })
})

describe('snippetCommand', () => {
  it('normalizes Windows line endings in continued commands', () => {
    expect(snippetCommand('echo \\\r\n  hello\r\n')).toBe('echo \\\n  hello\n')
  })

  it('preserves trailing whitespace in heredocs and multiline strings on Run', () => {
    const body = 'cat <<\'EOF\'\nfirst line  \nEOF\nprintf "%s" "col1   \ncol2"'
    expect(snippetCommand(body)).toBe(`${body}\n`)
  })
})

describe('resolveSnippetRunTarget', () => {
  it('resolves current-tab on both desktop and Android', () => {
    expect(resolveSnippetRunTarget('current-tab', '', false)).toEqual({ kind: 'current-tab' })
    expect(resolveSnippetRunTarget('current-tab', '', true)).toEqual({ kind: 'current-tab' })
  })

  it('resolves remote target when specified', () => {
    expect(resolveSnippetRunTarget('new-tab', 'prod', false)).toEqual({ kind: 'remote', target: 'prod' })
    expect(resolveSnippetRunTarget('new-tab', '  prod  ', true)).toEqual({ kind: 'remote', target: 'prod' })
  })

  it('resolves empty new-tab target to local on desktop and local-unavailable on Android', () => {
    expect(resolveSnippetRunTarget('new-tab', '', false)).toEqual({ kind: 'local' })
    expect(resolveSnippetRunTarget('new-tab', '   ', false)).toEqual({ kind: 'local' })
    expect(resolveSnippetRunTarget('new-tab', '', true)).toEqual({ kind: 'local-unavailable' })
    expect(resolveSnippetRunTarget('new-tab', '   ', true)).toEqual({ kind: 'local-unavailable' })
  })
})

describe('defaultNewTabTarget', () => {
  it('leaves target unchanged on desktop', () => {
    expect(defaultNewTabTarget('', ['alpha', 'beta'], false)).toBe('')
    expect(defaultNewTabTarget('beta', ['alpha', 'beta'], false)).toBe('beta')
  })

  it('defaults empty target to first server on Android', () => {
    expect(defaultNewTabTarget('', ['alpha', 'beta'], true)).toBe('alpha')
    expect(defaultNewTabTarget('   ', ['alpha', 'beta'], true)).toBe('alpha')
  })

  it('keeps existing target or returns empty when no servers exist on Android', () => {
    expect(defaultNewTabTarget('beta', ['alpha', 'beta'], true)).toBe('beta')
    expect(defaultNewTabTarget('custom', ['alpha'], true)).toBe('custom')
    expect(defaultNewTabTarget('', [], true)).toBe('')
  })
})

describe('canSaveNewTabTarget', () => {
  it('allows empty new-tab target on desktop', () => {
    expect(canSaveNewTabTarget('new-tab', '', false)).toBe(true)
  })

  it('disallows empty new-tab target on Android but allows non-empty or other tab modes', () => {
    expect(canSaveNewTabTarget('new-tab', '', true)).toBe(false)
    expect(canSaveNewTabTarget('new-tab', '   ', true)).toBe(false)
    expect(canSaveNewTabTarget('new-tab', 'prod', true)).toBe(true)
    expect(canSaveNewTabTarget('current-tab', '', true)).toBe(true)
    expect(canSaveNewTabTarget('', '', true)).toBe(true)
  })
})

describe('formatInheritedTabLabel', () => {
  it('formats current-tab and named remote targets identically across platforms', () => {
    expect(formatInheritedTabLabel({ tab: 'current-tab', target: '' }, false)).toBe('Current tab')
    expect(formatInheritedTabLabel({ tab: 'current-tab', target: '' }, true)).toBe('Current tab')
    expect(formatInheritedTabLabel({ tab: 'new-tab', target: 'prod' }, false)).toBe('New tab: prod')
    expect(formatInheritedTabLabel({ tab: 'new-tab', target: 'prod' }, true)).toBe('New tab: prod')
  })

  it('marks Local as unavailable on Android', () => {
    expect(formatInheritedTabLabel({ tab: 'new-tab', target: '' }, false)).toBe('New tab: Local')
    expect(formatInheritedTabLabel({ tab: 'new-tab', target: '' }, true)).toBe(
      'New tab: Local (unavailable on Android)',
    )
  })
})
