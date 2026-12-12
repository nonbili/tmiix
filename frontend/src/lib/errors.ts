// errorMessage drops what the Wails runtime puts in front of a backend error.
export function errorMessage(error: unknown): string {
  const message = error instanceof Error ? error.message : String(error)
  return message.replace(/^(?:\w*Error: )?Binding call failed: (?:Bound method returned an error: )?/, '')
}
