export function selectedSSHIdentity(
  identity: string,
  keys: Array<{ name: string; identityFile: string }>,
  relativeToSSHDir: boolean,
): string {
  if (!relativeToSSHDir) return identity
  return keys.find((key) => key.name === identity)?.identityFile ?? identity
}
