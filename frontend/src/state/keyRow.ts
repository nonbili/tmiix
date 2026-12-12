import { observable } from '@legendapp/state'
import type { KeyRow } from '../lib/keyRow'
import { readStoredKeyRow, writeStoredKeyRow } from '../lib/storage'

export const keyRow$ = observable({
  row: readStoredKeyRow(),
  editorOpen: false,
})

export function setKeyRow(row: KeyRow) {
  keyRow$.row.set(row)
  writeStoredKeyRow(row)
}

export function openKeyRowEditor() {
  keyRow$.editorOpen.set(true)
}

export function closeKeyRowEditor() {
  keyRow$.editorOpen.set(false)
}
