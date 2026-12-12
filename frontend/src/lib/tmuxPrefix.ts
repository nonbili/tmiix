// tmuxPrefixSequence turns a key in tmux notation, such as "C-g", into what the
// terminal sends for it. It returns undefined for keys it does not know.
export function tmuxPrefixSequence(key: string): string | undefined {
  const match = /^((?:[CM]-)*)(.+)$/.exec(key)
  if (!match) return undefined
  const ctrl = match[1].includes('C-')
  const meta = match[1].includes('M-')
  let text = ({ Space: ' ', Escape: '\x1b', Tab: '\t', Enter: '\r', BSpace: '\x7f' } as Record<string, string>)[match[2]] ?? match[2]
  if (!/^[\x00-\x7f]$/.test(text)) return undefined
  if (ctrl) {
    if (text === ' ') text = '\x00'
    else if (text === '?') text = '\x7f'
    else if (/^[a-z@[\\\]^_]$/i.test(text)) text = String.fromCharCode(text.toUpperCase().charCodeAt(0) & 31)
    else return undefined
  }
  return meta ? '\x1b' + text : text
}

export function tmuxPrefixLabel(key: string): string {
  return key.replace(/C-/g, 'Ctrl+').replace(/M-/g, 'Alt+').replace(/\+([a-z])$/, (_, letter: string) => '+' + letter.toUpperCase())
}
