const defaultNames = ['id_ed25519', 'id_ecdsa', 'id_rsa', 'id_mldsa44_ed25519']

// The key the backend starts with when a server has none selected.
export function defaultSSHKeyName(keys: Array<{ name: string }>): string | undefined {
  const name = defaultNames.find((candidate) => keys.some((key) => key.name === candidate))
  return name ?? (keys.length === 1 ? keys[0].name : undefined)
}

export function selectedSSHIdentity(
  identity: string,
  keys: Array<{ name: string; identityFile: string }>,
  relativeToSSHDir: boolean,
): string {
  if (!relativeToSSHDir) return identity
  return keys.find((key) => key.name === identity)?.identityFile ?? identity
}
