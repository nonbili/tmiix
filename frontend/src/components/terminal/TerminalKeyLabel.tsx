import { CornerDownLeft, Delete } from 'lucide-react'
import { terminalKeyLabel } from '../../lib/terminalKeys'

const icons = { Enter: CornerDownLeft, Backspace: Delete }

// The buttons around it carry the full name of the key for screen readers.
export function TerminalKeyLabel({ name }: { name: string }) {
  const label = terminalKeyLabel(name)
  for (const [key, Icon] of Object.entries(icons)) {
    if (!label.endsWith(key)) continue
    return (
      <span className="inline-flex flex-wrap items-center gap-0.5 align-middle">
        {label.slice(0, -key.length)}
        <Icon aria-hidden className="h-4 w-4 shrink-0" />
      </span>
    )
  }
  return label
}
