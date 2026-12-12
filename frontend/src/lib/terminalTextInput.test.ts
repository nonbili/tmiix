import { describe, expect, it } from 'bun:test'
import { textChange } from './terminalTextInput'

describe('textChange', () => {
  it('finds new text at the end', () => {
    expect(textChange('', 'ls')).toEqual({ deleted: 0, inserted: 'ls' })
    expect(textChange('ls', 'ls -l')).toEqual({ deleted: 0, inserted: ' -l' })
    expect(textChange('ls', 'ls')).toEqual({ deleted: 0, inserted: '' })
  })

  it('replaces only the corrected end', () => {
    expect(textChange('seems i', 'seems I ')).toEqual({ deleted: 1, inserted: 'I ' })
    expect(textChange('on an', 'on Android')).toEqual({ deleted: 2, inserted: 'Android' })
    expect(textChange('end  ', 'end. ')).toEqual({ deleted: 2, inserted: '. ' })
  })

  it('counts what the user sees as one character', () => {
    expect(textChange('a 👍🏽', 'a ')).toEqual({ deleted: 1, inserted: '' })
    expect(textChange('e', 'é')).toEqual({ deleted: 1, inserted: 'é' })
  })

  it('finds a change after a long text', () => {
    const long = 'word 👍🏽 '.repeat(5000)
    expect(textChange(long + 'i', long + 'I ')).toEqual({ deleted: 1, inserted: 'I ' })
    expect(textChange(long + '👍', long + '👍🏽')).toEqual({ deleted: 1, inserted: '👍🏽' })
    expect(textChange(long, 'x')).toEqual({ deleted: 35000, inserted: 'x' })
  })

  it('keeps a long character whole', () => {
    const accents = 'e' + '\u0301'.repeat(70)
    expect(textChange(accents, accents + '\u0301')).toEqual({ deleted: 1, inserted: accents + '\u0301' })
    expect(textChange('ab' + accents + 'c', 'ab' + accents + 'd')).toEqual({ deleted: 1, inserted: 'd' })
  })
})
