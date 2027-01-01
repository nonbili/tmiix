/** Removes control characters, except tabs and line breaks, from text to paste.
 * Shells wait for Enter after a paste because the terminal marks where it ends,
 * and text with an end mark of its own would escape that. */
export function pasteText(text: string): string {
  return text.replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f-\x9f]/g, '')
}
