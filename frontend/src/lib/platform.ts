import { System } from '@wailsio/runtime'

// The WebView user agent is available before Wails finishes loading its environment.
export function isAndroid() {
  return System.IsAndroid() || /\bAndroid\b/.test(globalThis.navigator?.userAgent ?? '')
}
