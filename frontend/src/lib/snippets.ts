// A continuation backslash must immediately precede the newline.
export function normalizeSnippetBody(body: string): string {
  return body.replace(/\r\n/g, '\n').replace(/[ \t\r]+$/gm, '').replace(/\n+$/, '')
}

export function snippetCommand(body: string): string {
  // Preserve script data (including heredocs) when running without saving.
  const command = body.replace(/\r\n/g, '\n')
  return command.endsWith('\n') ? command : `${command}\n`
}

export const LOCAL_SHELL_UNAVAILABLE_ANDROID_MESSAGE =
  'Local shells are not available on Android. Pick an SSH server target for this snippet.'

export type SnippetRunTarget =
  | { kind: 'current-tab' }
  | { kind: 'remote'; target: string }
  | { kind: 'local' }
  | { kind: 'local-unavailable' }

export function resolveSnippetRunTarget(tab: string, target: string, android: boolean): SnippetRunTarget {
  if (tab !== 'new-tab') return { kind: 'current-tab' }
  const trimmed = target.trim()
  if (trimmed) return { kind: 'remote', target: trimmed }
  return android ? { kind: 'local-unavailable' } : { kind: 'local' }
}

export function defaultNewTabTarget(
  currentTarget: string,
  serverNames: readonly string[],
  android: boolean,
): string {
  if (!android) return currentTarget
  const trimmed = currentTarget.trim()
  if (trimmed) return trimmed
  return serverNames[0] ?? ''
}

export function canSaveNewTabTarget(tab: string, target: string, android: boolean): boolean {
  if (!android || tab !== 'new-tab') return true
  return target.trim().length > 0
}

export function formatInheritedTabLabel(
  defaults: { tab: 'current-tab' | 'new-tab'; target: string },
  android: boolean,
): string {
  if (defaults.tab !== 'new-tab') return 'Current tab'
  const target = defaults.target.trim()
  if (target) return `New tab: ${target}`
  return android ? 'New tab: Local (unavailable on Android)' : 'New tab: Local'
}
