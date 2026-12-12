import { describe, expect, it } from 'bun:test'
import { ROOT_COMMAND_ITEMS, filterCommandItems, getRootCommandItems } from './commandItems'

const item = (label: string, aliases: string[] = [], detail = '') => ({ label, aliases, detail })

describe('filterCommandItems', () => {
  it('ranks an exact label ahead of an earlier substring match', () => {
    const items = [item('Change UI theme', ['light']), item('ig', ['inks'])]

    expect(filterCommandItems(items, 'ig').map(({ label }) => label)).toEqual(['ig', 'Change UI theme'])
  })

  it('ranks exact aliases and prefixes ahead of substring matches', () => {
    const items = [item('Substring', ['bright']), item('Prefix item'), item('Alias item', ['pre'])]

    expect(filterCommandItems(items, 'pre').map(({ label }) => label)).toEqual([
      'Alias item',
      'Prefix item',
    ])
  })

  it('preserves source order for matches with the same rank', () => {
    const items = [item('First', ['light']), item('Second', ['night'])]

    expect(filterCommandItems(items, 'ight')).toEqual(items)
  })
})

describe('getRootCommandItems', () => {
  it('hides only Android commands on desktop', () => {
    expect(getRootCommandItems(false)).toEqual(ROOT_COMMAND_ITEMS.filter(({ id }) => !['customize-key-row', 'lock-now'].includes(id)))
  })

  it('hides desktop-only commands on Android', () => {
    const ids = getRootCommandItems(true).map(({ id }) => id)
    expect(ids).not.toContain('toggle-fullscreen')
    expect(ids).not.toContain('open-snippets-folder')
    expect(ids).not.toContain('reload-settings')
    expect(ids).not.toContain('quit-app')
    expect(ids).toContain('about')
    expect(ids).toContain('lock-now')
    expect(ids).toContain('customize-key-row')
    expect(ids).toContain('change-theme')
  })
})
