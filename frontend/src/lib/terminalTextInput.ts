import type { Terminal } from '@xterm/xterm'

const graphemes = new Intl.Segmenter(undefined, { granularity: 'grapheme' })
const split = (text: string) => Array.from(graphemes.segment(text), (item) => item.segment)

function changeFrom(start: number, from: string, to: string) {
  const before = split(from.slice(start))
  const after = split(to.slice(start))
  let same = 0
  while (same < before.length && same < after.length && before[same] === after[same]) same += 1
  return { same, deleted: before.length - same, inserted: after.slice(same).join('') }
}

// textChange tells how to turn the end of one text into another: how many
// characters to delete, and what to type then.
export function textChange(from: string, to: string): { deleted: number; inserted: string } {
  // The text can be long, and most of it stays. So split it into characters only
  // from a little before the first difference.
  let start = 0
  while (start < from.length && start < to.length && from.charCodeAt(start) === to.charCodeAt(start)) start += 1
  start = Math.max(0, start - 64)
  let change = changeFrom(start, from, to)
  // That may be inside a character. After the end of one it makes no difference.
  if (start > 0 && change.same === 0) change = changeFrom(0, from, to)
  return { deleted: change.deleted, inserted: change.inserted }
}

interface TextInputOptions {
  // Sends data to the program in the terminal as it is.
  send: (data: string) => void
  // Returns what to send for a typed character if a modifier from the key row
  // applies to it.
  mapCharacter: (text: string) => string | undefined
}

// An Android keyboard edits the text in xterm's textarea. It may also change
// words that were typed before, for example to correct them. xterm expects only
// new text at the end, and sends everything again after such a change. So this
// sends the difference, and keeps xterm from sending any of that text.
//
// Text in composition is sent when it is complete, as input methods for Chinese
// or Japanese need. Until then xterm shows it at the cursor.
export function bindTerminalTextInput(host: HTMLElement, terminal: Terminal, { send, mapCharacter }: TextInputOptions) {
  const textarea = terminal.textarea!
  // What the program has of the text in the textarea.
  let sent = ''
  // The text after the last event. xterm empties the textarea at times, such as
  // when it loses the focus, or puts selected output there.
  let last = ''
  let composing = false

  const sync = (text: string) => {
    const { deleted, inserted } = textChange(sent, text)
    sent = text
    if (deleted > 0) send('\x7f'.repeat(deleted))
    if (inserted === '\n') send('\r')
    // Several lines come from the clipboard of the keyboard.
    else if (inserted.includes('\n')) terminal.paste(inserted)
    else if (inserted) send(inserted)
  }
  const noticeReset = () => {
    if (textarea.value === last) return
    // Nothing the program has, so a key must not delete it there.
    textarea.value = sent = last = ''
  }
  // Sends text that is still in composition. What follows can move the cursor
  // or run the line, so the text before it can no longer be changed.
  const finish = () => {
    noticeReset()
    sync(last)
    discard()
  }
  const discard = () => {
    textarea.value = sent = last = ''
    if (composing) {
      composing = false
      textarea.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true }))
    }
  }

  const onCompositionStart = (event: Event) => {
    if (event.target === textarea) composing = true
  }
  const onCompositionEnd = (event: Event) => {
    if (event.target !== textarea || !composing) return
    composing = false
    last = textarea.value
    sync(last)
  }
  const showComposition = (show: boolean) => {
    terminal.element?.querySelector('.composition-view')?.classList.toggle('active', show)
  }
  // Runs after xterm, which shows the text at the cursor. A keyboard can also
  // take up a word that was sent, for example after deleting the space behind
  // it. The terminal has that already, until an input event changes it.
  const afterCompositionUpdate = (event: Event) => {
    if (event.target === textarea && composing) showComposition(textarea.value !== sent)
  }
  // Runs after xterm, which is about to send the text itself.
  const afterCompositionEnd = (event: Event) => {
    if (event.target !== textarea) return
    const helper = (terminal as unknown as { _core: any })._core._compositionHelper
    helper._isSendingComposition = false
  }
  const onKeyDown = (event: Event) => {
    if (event.target === textarea) noticeReset()
  }
  const onBeforeInput = (event: Event) => {
    if (event.target !== textarea) return
    noticeReset()
    // The text before the cursor is then only in the program.
    if (textarea.value === '' && (event as InputEvent).inputType === 'deleteContentBackward') {
      event.preventDefault()
      send('\x7f')
    }
  }
  // With a hardware keyboard, xterm sends some characters on keypress and still
  // lets the textarea have them, so they would be sent twice.
  const onKeyPress = (event: Event) => {
    if (event.target === textarea) event.stopPropagation()
  }
  const onInput = (event: Event) => {
    if (event.target !== textarea) return
    event.stopPropagation()
    const value = textarea.value
    const { deleted, inserted } = textChange(last, value)
    const mapped = deleted === 0 ? mapCharacter(inserted) : undefined
    if (mapped !== undefined) {
      // Emptying the textarea also ends the composition, so the keyboard does
      // not hold the letter back until the next key.
      textarea.value = last
      finish()
      send(mapped)
      return
    }
    last = value
    if (composing && (event as InputEvent).isComposing) {
      showComposition(true)
      // The keyboard may take back a word that was sent. Remove it from the
      // terminal while it is shown as text in composition.
      const text = (event as InputEvent).data ?? ''
      const start = textarea.selectionEnd - text.length
      if (value.slice(start, textarea.selectionEnd) === text) sync(value.slice(0, start))
      return
    }
    sync(value)
    if (value.includes('\n')) finish()
  }

  const listeners: Array<[string, (event: Event) => void, boolean]> = [
    ['compositionstart', onCompositionStart, true],
    ['compositionupdate', afterCompositionUpdate, false],
    ['compositionend', onCompositionEnd, true],
    ['compositionend', afterCompositionEnd, false],
    ['keydown', onKeyDown, true],
    ['keypress', onKeyPress, true],
    ['beforeinput', onBeforeInput, true],
    ['input', onInput, true],
  ]
  for (const [name, listener, capture] of listeners) host.addEventListener(name, listener, capture)

  return {
    finish,
    // Drops text that is still in composition, and forgets the rest.
    discard,
    dispose: () => {
      for (const [name, listener, capture] of listeners) host.removeEventListener(name, listener, capture)
    },
  }
}
