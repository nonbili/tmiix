import { OpenURL } from '../../bindings/tmiix/app'
import { showToast } from '../state/toasts'
import { requestConfirm } from '../state/ui'
import { errorMessage } from './errors'

/** Opens a web page in the system browser. */
export async function openURL(url: string) {
  try {
    await OpenURL(url)
  } catch (error) {
    showToast('error', `Could not open link: ${errorMessage(error)}`)
  }
}

/** Opens a hyperlink from terminal output. Its text can be anything, so the
 * real address is shown first. */
export async function openTerminalLink(link: string) {
  let url: string
  try {
    // Shows lookalike domain names as punycode.
    url = new URL(link).href
  } catch {
    return
  }
  const ok = await requestConfirm({
    title: 'Open link?',
    message: url,
    confirmLabel: 'Open',
  })
  if (ok) await openURL(url)
}
