import { System } from '@wailsio/runtime'

// The WebView user agent is available before Wails finishes loading its environment.
export function isAndroid() {
  return System.IsAndroid() || /\bAndroid\b/.test(globalThis.navigator?.userAgent ?? '')
}

// iPadOS WebViews report a Mac user agent, so touch support tells them apart.
export function isIOS() {
  if (System.IsIOS()) return true
  const nav = globalThis.navigator
  if (!nav) return false
  return /\b(iPhone|iPad|iPod)\b/.test(nav.userAgent) || (/\bMacintosh\b/.test(nav.userAgent) && nav.maxTouchPoints > 1)
}

// Mobile apps have no local shells and use the touch UI.
export function isMobile() {
  return isAndroid() || isIOS()
}
