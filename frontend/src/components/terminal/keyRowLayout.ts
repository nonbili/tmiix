import type { CSSProperties } from 'react'
import { keyMetrics, type KeyRow } from '../../lib/keyRow'
import { terminalKeyLabel } from '../../lib/terminalKeys'

// Used by the row and by its preview in the editor.
export function keyRowStyle({ height, gap }: KeyRow): CSSProperties {
  const { minWidth, fontSize } = keyMetrics(height)
  return {
    '--key-height': `${height}px`, '--key-gap': `${gap}px`, '--key-min-width': `${minWidth}px`, '--key-font-size': `${fontSize}px`,
  } as CSSProperties
}

export function keyRowClass({ wrap }: KeyRow): string {
  return 'gap-(--key-gap) [scrollbar-width:none] ' + (wrap
    ? 'grid touch-pan-y grid-cols-[repeat(auto-fill,minmax(var(--key-min-width),1fr))] overflow-y-auto'
    : 'flex touch-pan-x overflow-x-auto')
}

export function keyClass({ wrap }: KeyRow, key: string): string {
  // A long name takes two columns of the grid.
  const width = !wrap ? 'min-w-(--key-min-width) flex-[1_0_auto]' : terminalKeyLabel(key).length > 5 ? 'col-span-2' : ''
  return `relative inline-flex h-(--key-height) items-center justify-center rounded-md border px-1 font-mono text-(length:--key-font-size) whitespace-nowrap ${width} `
}
