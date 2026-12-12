import { useEffect, useRef, useState, type CSSProperties } from 'react'
import { useValue } from '@legendapp/state/react'
import { closestCenter, DndContext, KeyboardSensor, PointerSensor, useSensor, useSensors, type DragEndEvent } from '@dnd-kit/core'
import { arrayMove, rectSortingStrategy, SortableContext, sortableKeyboardCoordinates, useSortable } from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { Plus, X } from 'lucide-react'
import {
  customizedKeyRow, DEFAULT_KEY_ROW, KEY_GAP, KEY_HEIGHT, parseRowKey, SUGGESTED_KEYS, type KeyRow,
} from '../../lib/keyRow'
import { terminalKeyLabel } from '../../lib/terminalKeys'
import { closeKeyRowEditor, keyRow$, setKeyRow } from '../../state/keyRow'
import { Button } from '../button/Button'
import { IconButton } from '../button/IconButton'
import { PaletteDialog } from '../palette/PaletteDialog'
import { keyClass, keyRowClass, keyRowStyle } from '../terminal/keyRowLayout'
import { TerminalKeyLabel } from '../terminal/TerminalKeyLabel'

const MODIFIERS = ['Ctrl', 'Alt', 'Shift'] as const
const headingClass = 'mb-2 text-xs text-foreground-muted'
const gridClass = 'grid grid-cols-[repeat(auto-fill,minmax(76px,1fr))] gap-1.5'

function SortableKey({ id, removable, onRemove }: { id: string; removable: boolean; onRemove: () => void }) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({ id })
  const style: CSSProperties = {
    transform: CSS.Translate.toString(transform),
    // While dragging, the key must stay under the finger.
    transition: isDragging ? 'none' : transition,
  }
  return (
    <li
      ref={setNodeRef}
      style={style}
      className={`relative flex h-10 items-center rounded-md border bg-elevated font-mono text-xs text-foreground-strong ${
        isDragging ? 'z-10 border-accent-muted shadow-lg' : 'border-border'
      }`}
    >
      {/* Without touch-none, the dialog would scroll instead. */}
      <span
        {...attributes}
        {...listeners}
        aria-label={`${id}, drag to move`}
        className="flex h-full min-w-0 flex-1 cursor-grab touch-none items-center pl-2.5 select-none"
      >
        <span className={terminalKeyLabel(id).length > 4 ? 'text-[10px] leading-3 break-all' : ''}><TerminalKeyLabel name={id} /></span>
      </span>
      <button
        type="button"
        aria-label={`Remove ${id}`}
        disabled={!removable}
        className="grid h-full w-8 shrink-0 place-items-center text-foreground-subtle active:text-foreground-strong disabled:opacity-30"
        onClick={onRemove}
      >
        <X size={13} strokeWidth={1.8} />
      </button>
    </li>
  )
}

function CustomKeyForm({ keys, onAdd }: { keys: string[]; onAdd: (key: string) => void }) {
  const [modifiers, setModifiers] = useState<string[]>([])
  const [text, setText] = useState('')
  const key = parseRowKey(MODIFIERS.filter((item) => modifiers.includes(item)).map((item) => `${item}+`).join('') + (text.trim() || text))
  const added = key !== undefined && keys.includes(key)
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        if (key === undefined || added) return
        onAdd(key)
        setText('')
        setModifiers([])
      }}
    >
      <div className="flex gap-1.5">
        {MODIFIERS.map((item) => {
          const pressed = modifiers.includes(item)
          return (
            <button
              key={item}
              type="button"
              aria-pressed={pressed}
              className={`h-10 shrink-0 rounded-md border px-2 font-mono text-xs ${
                pressed ? 'border-accent-muted bg-accent-soft text-accent' : 'border-border bg-elevated text-foreground'
              }`}
              onClick={() => setModifiers(pressed ? modifiers.filter((other) => other !== item) : [...modifiers, item])}
            >
              {item}
            </button>
          )
        })}
        <input
          aria-label="Key"
          className="h-10 min-w-0 flex-1 rounded-md border border-border bg-elevated px-2.5 font-mono text-[13px] text-foreground-strong outline-0 focus:border-accent-muted"
          placeholder="Key"
          value={text}
          onChange={(event) => setText(event.target.value)}
          autoCapitalize="none"
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
        />
        <Button
          type="submit"
          variant="primary"
          className="h-10! shrink-0 px-3! text-[13px]! disabled:opacity-50"
          disabled={key === undefined || added}
        >
          Add
        </Button>
      </div>
      <p role="status" className="mt-2 text-xs leading-relaxed text-foreground-subtle">
        {text && added
          ? `${key} is already in the row.`
          : text && key === undefined
            ? 'Terminals cannot send this key.'
            : 'One character, or a name such as Left, Enter or F5.'}
      </p>
    </form>
  )
}

function Slider({ label, value, range, onInput, onCommit }: {
  label: string
  value: number
  range: { min: number; max: number }
  onInput: (value: number) => void
  onCommit: (value: number) => void
}) {
  const input = useRef<HTMLInputElement | null>(null)
  const commit = useRef(onCommit)
  commit.current = onCommit
  // React's onChange runs during the drag. Only the native event waits for its end.
  useEffect(() => {
    const element = input.current!
    const onChange = () => commit.current(element.valueAsNumber)
    element.addEventListener('change', onChange)
    return () => element.removeEventListener('change', onChange)
  }, [])
  return (
    <label className="flex h-10 items-center gap-3 text-xs text-foreground">
      <span className="w-12 shrink-0">{label}</span>
      <input
        ref={input}
        type="range"
        className="h-10 min-w-0 flex-1 accent-accent"
        {...range}
        value={value}
        onChange={(event) => onInput(event.target.valueAsNumber)}
      />
      <span className="w-10 shrink-0 text-right text-foreground-muted">{value} px</span>
    </label>
  )
}

function Preview({ row }: { row: KeyRow }) {
  return (
    <div aria-hidden className="max-h-[30dvh] shrink-0 overflow-y-auto border-y border-border bg-background px-1 py-0.5" style={keyRowStyle(row)}>
      <div className={keyRowClass(row)}>
        {row.keys.map((key) => (
          <span key={key} className={keyClass(row, key) + 'border-border bg-elevated text-foreground'}>
            <TerminalKeyLabel name={key} />
          </span>
        ))}
      </div>
    </div>
  )
}

export function KeyRowDialog() {
  const open = useValue(keyRow$.editorOpen)
  const row = useValue(keyRow$.row)
  const { keys } = row
  // While a slider moves, only the preview follows. The real row would resize the
  // terminal, and the program in it, at every step.
  const [draft, setDraft] = useState<Partial<KeyRow>>({})
  const shown = { ...row, ...draft }
  const change = (next: Partial<KeyRow>) => {
    setDraft({})
    setKeyRow({ ...row, ...next })
  }
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 5 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )

  useEffect(() => {
    if (!open) return
    const onKeyDown = (event: KeyboardEvent) => {
      // Escape also cancels a drag, which prevents the default.
      if (event.key === 'Escape' && !event.defaultPrevented) closeKeyRowEditor()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open])

  const setKeys = (next: string[]) => change({ keys: next })
  const onDragEnd = ({ active, over }: DragEndEvent) => {
    if (!over || active.id === over.id) return
    setKeys(arrayMove(keys, keys.indexOf(String(active.id)), keys.indexOf(String(over.id))))
  }
  const suggestions = SUGGESTED_KEYS.filter((key) => !keys.includes(key))

  return (
    <PaletteDialog
      open={open}
      onClose={closeKeyRowEditor}
      ariaLabel="Key row"
      overlayClassName="fixed inset-0 z-20 grid place-items-center bg-overlay backdrop-blur-sm px-4"
      panelClassName="w-full max-w-[480px] max-h-[calc(100dvh-32px)] flex flex-col overflow-hidden rounded-[8px] border border-border/90 bg-surface shadow-[0_20px_50px_rgba(0,0,0,0.42)]"
      header={
        <div className="flex shrink-0 items-center gap-1 px-4 pt-3 pb-2">
          <h2 className="flex-1 text-base font-semibold text-foreground-strong">Key row</h2>
          <Button
            className="h-10! px-3.5! text-[13px]! disabled:opacity-50"
            disabled={customizedKeyRow(row) === null}
            onClick={() => change(DEFAULT_KEY_ROW)}
          >
            Reset
          </Button>
          <IconButton
            icon={<X size={16} strokeWidth={1.8} />}
            size={40}
            className="-mr-2 rounded-[6px] text-foreground-subtle hover:bg-muted hover:text-foreground-strong"
            aria-label="Close"
            onClick={closeKeyRowEditor}
          />
        </div>
      }
      body={
        <>
          <Preview row={shown} />
          <div className="min-h-0 space-y-5 overflow-y-auto px-4 pt-3 pb-4">
            <section>
              <div className="mb-1 grid grid-cols-2 gap-1 rounded-[6px] border border-border bg-background p-1" role="radiogroup" aria-label="Layout">
                {[false, true].map((wrap) => (
                  <button
                    key={String(wrap)}
                    type="button"
                    role="radio"
                    aria-checked={row.wrap === wrap}
                    className={`h-9 rounded-[4px] text-xs transition-colors ${
                      row.wrap === wrap ? 'bg-elevated font-medium text-foreground-strong' : 'text-foreground-muted'
                    }`}
                    onClick={() => change({ wrap })}
                  >
                    {wrap ? 'Wrap' : 'Scroll'}
                  </button>
                ))}
              </div>
              <Slider
                label="Height"
                range={KEY_HEIGHT}
                value={shown.height}
                onInput={(height) => setDraft({ height })}
                onCommit={(height) => change({ height })}
              />
              <Slider
                label="Gap"
                range={KEY_GAP}
                value={shown.gap}
                onInput={(gap) => setDraft({ gap })}
                onCommit={(gap) => change({ gap })}
              />
            </section>
            <section>
              <h3 className={headingClass}>Keys, drag to reorder</h3>
              <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onDragEnd}>
                <SortableContext items={keys} strategy={rectSortingStrategy}>
                  <ul className={gridClass}>
                    {keys.map((key) => (
                      <SortableKey
                        key={key}
                        id={key}
                        removable={keys.length > 1}
                        onRemove={() => setKeys(keys.filter((other) => other !== key))}
                      />
                    ))}
                  </ul>
                </SortableContext>
              </DndContext>
            </section>
            {suggestions.length > 0 && (
              <section>
                <h3 className={headingClass}>Add a key</h3>
                <div className={gridClass}>
                  {suggestions.map((key) => (
                    <button
                      key={key}
                      type="button"
                      aria-label={`Add ${key}`}
                      className="flex h-10 items-center gap-1.5 rounded-md border border-dashed border-border px-2.5 font-mono text-xs text-foreground-muted active:bg-muted"
                      onClick={() => setKeys([...keys, key])}
                    >
                      <Plus size={12} className="shrink-0" />
                      <span className="truncate"><TerminalKeyLabel name={key} /></span>
                    </button>
                  ))}
                </div>
              </section>
            )}
            <section>
              <h3 className={headingClass}>Add another key</h3>
              <CustomKeyForm keys={keys} onAdd={(key) => setKeys([...keys, key])} />
            </section>
          </div>
        </>
      }
    />
  )
}
