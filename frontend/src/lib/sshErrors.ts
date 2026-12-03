export function sshHostMismatchMessage(message: string): string | undefined {
  const prefix = 'SSH host key mismatch: '
  const index = message.indexOf(prefix)
  return index < 0 ? undefined : message.slice(index + prefix.length)
}
