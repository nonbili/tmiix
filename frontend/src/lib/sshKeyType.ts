const labels: Record<string, string> = {
  'ssh-ed25519': 'Ed25519',
  'ssh-rsa': 'RSA',
  'ecdsa-sha2-nistp256': 'ECDSA P-256',
  'ecdsa-sha2-nistp384': 'ECDSA P-384',
  'ecdsa-sha2-nistp521': 'ECDSA P-521',
  'ssh-mldsa44-ed25519': 'ML-DSA-44 + Ed25519',
}

export function sshKeyTypeLabel(keyType: string) {
  return labels[keyType] ?? (keyType || 'Unknown type')
}
