import { isAndroid } from './platform'

const SYMBOLS = '"Tmiix Symbols"'

// Android has no font for some symbols that command-line programs use. This
// returns the family to add after the terminal font, which fills in those only.
// It is loaded first, because the terminal keeps the glyphs it has drawn.
export async function symbolFontFallback(): Promise<string> {
  if (!isAndroid()) return ''
  try {
    const loaded = await document.fonts.load(`13px ${SYMBOLS}`, '⏵')
    return loaded.length > 0 ? `, ${SYMBOLS}` : ''
  } catch (error) {
    console.error('symbol font failed', error)
    return ''
  }
}
