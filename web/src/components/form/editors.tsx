import { arrayMove } from '@dnd-kit/sortable'
import { ArrowRightIcon, PlusIcon, XIcon } from 'lucide-react'
import { useMemo, useRef, useState, type ComponentProps, type ReactNode } from 'react'
import { toast } from 'sonner'

import { ProblemMark } from '@/components/problems'
import { useRest } from '@/components/ui/rest'
import { Grip, SortableList, uniqueIds, useRow } from '@/components/ui/sortable'
import { composing } from '@/lib/keys'
import { takeLines } from '@/lib/pasted'
import type { Diagnostic } from '@/lib/types'
import { useDraft } from '@/lib/use-draft'
import { cn } from '@/lib/utils'

import { splitItems } from './model'

const plain =
  'h-7 min-w-0 flex-1 rounded-md bg-transparent px-1.5 font-mono text-[12.5px] outline-none placeholder:text-muted-foreground focus-visible:bg-muted/60'

/** A field that saves on Enter or when it loses focus; Escape restores it. */
function LineInput({
  value,
  onCommit,
  onPasteLines,
  className,
  ...props
}: {
  /** What the entry says, or '' for a field to add one, which is empty again after saving. */
  value: string
  onCommit: (text: string) => void
  /** Text fields drop line breaks: take a multi-line paste whole instead. */
  onPasteLines?: (text: string) => void
} & Pick<ComponentProps<'input'>, 'placeholder' | 'disabled' | 'className' | 'aria-label'>) {
  const { field } = useDraft(value, (text) => {
    if (text.trim() !== value.trim()) onCommit(text.trim())
  })
  return (
    <input
      {...props}
      {...field}
      spellCheck={false}
      onPaste={onPasteLines && ((e) => takeLines(e, onPasteLines))}
      className={cn(plain, className)}
    />
  )
}

/** Shows a control with the row it is in, or always where nothing can point at the row. */
const WITH_ROW =
  'opacity-0 group-hover:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100'

/** An entry: its fields, between the handle to drag it by and the button that removes it. */
function EntryRow({
  id,
  name,
  movable,
  disabled,
  problems,
  onRemove,
  children,
}: {
  id: string
  /** What tells it from the others. */
  name: string
  movable: boolean
  disabled: boolean
  problems: Diagnostic[]
  onRemove: () => void
  children: ReactNode
}) {
  const { row, grip, dragging } = useRow(id, disabled || !movable)
  return (
    <div
      {...row}
      className={cn(
        'group flex min-h-9 items-center gap-1 border-b bg-card px-1.5 last:border-b-0',
        dragging && 'relative z-10 rounded-md shadow-md',
      )}
    >
      <Grip grip={grip} label={`调整「${name}」的顺序`} className={cn(WITH_ROW, 'w-4')} />
      {children}
      <ProblemMark problems={problems} />
      {!disabled && (
        <button
          type="button"
          onClick={onRemove}
          aria-label={`删除「${name}」`}
          className={cn(
            WITH_ROW,
            'flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground',
          )}
        >
          <XIcon className="size-3.5" />
        </button>
      )}
    </div>
  )
}

const Unset = () => <p className="px-3 py-2 text-xs text-muted-foreground">未设置</p>

/** How many entries of a long list show at first. */
const FIRST = 8

/** The line below a list with more entries than it shows. */
const More = ({ children }: { children: ReactNode }) =>
  children && <div className="border-b px-1.5 py-1 last:border-b-0">{children}</div>

// ---------------------------------------------------------------------------

/** An ordered list of strings: drag to reorder, click to edit, paste several at once. */
export function ListEditor({
  items,
  onChange,
  placeholder = '添加…',
  problemsAt,
  commas = true,
  disabled,
  fallback = [],
}: {
  items: string[]
  onChange: (next: string[]) => void
  placeholder?: string | undefined
  /** What is wrong with an item, by its position. */
  problemsAt: (i: number) => Diagnostic[]
  /** Split pasted text on commas as well as lines. */
  commas?: boolean | undefined
  disabled: boolean
  /** What applies while the list is not set. */
  fallback?: string[] | undefined
}) {
  const ids = useMemo(() => uniqueIds(items), [items])
  const empty = items.length === 0
  const { shown, showAll, more } = useRest(items.length, FIRST, {
    force: items.some((_, i) => i >= FIRST && problemsAt(i).length > 0),
  })
  const defaults = useRest(fallback.length, FIRST)

  const add = (text: string) => {
    const given = splitItems(text, commas)
    const fresh = [...new Set(given)].filter((item) => !items.includes(item))
    if (fresh.length < given.length) toast(`${given.length - fresh.length} 项已存在`)
    if (fresh.length === 0) return
    showAll()
    onChange([...items, ...fresh])
  }

  return (
    <div className="overflow-hidden rounded-lg border bg-card">
      {empty && fallback.length > 0 && (
        <div className="border-b px-3 py-2 last:border-b-0">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs text-muted-foreground">
              当前使用默认值。添加自定义项将替换以下列表。
            </span>
            {!disabled && (
              <button
                type="button"
                onClick={() => onChange(fallback)}
                className="rounded px-1.5 py-0.5 text-xs text-muted-foreground outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
              >
                编辑默认列表
              </button>
            )}
          </div>
          <ul className="mt-1 grid gap-0.5 font-mono text-[12.5px] text-muted-foreground">
            {fallback.slice(0, defaults.shown).map((f) => (
              <li key={f} className="truncate">
                {f}
              </li>
            ))}
          </ul>
          {defaults.more}
        </div>
      )}
      <SortableList
        ids={ids.slice(0, shown)}
        onMove={(from, to) => onChange(arrayMove(items, from, to))}
      >
        {items.slice(0, shown).map((item, i) => (
          <EntryRow
            key={ids[i]}
            id={ids[i]!}
            name={item}
            movable={items.length > 1}
            disabled={disabled}
            problems={problemsAt(i)}
            onRemove={() => onChange(items.toSpliced(i, 1))}
          >
            <LineInput
              value={item}
              disabled={disabled}
              aria-label={`第 ${i + 1} 项`}
              onCommit={(text) => onChange(items.toSpliced(i, 1, ...splitItems(text, commas)))}
            />
          </EntryRow>
        ))}
      </SortableList>
      <More>{more}</More>
      {disabled && empty && fallback.length === 0 && <Unset />}
      {!disabled && (
        <div className="flex items-center gap-1 px-1.5">
          <PlusIcon className="ml-0.5 size-3.5 shrink-0 text-muted-foreground/60" />
          <LineInput
            value=""
            placeholder={placeholder}
            aria-label="添加"
            onCommit={add}
            onPasteLines={add}
            className="h-9"
          />
        </div>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------

export interface MapEntry {
  key: string
  values: string[]
}

/**
 * Fields for a key and its values: side by side, or one below the other on a
 * phone. A key takes its share of the whole list, for the values to line up
 * whatever else is in a row.
 */
const Pair = ({ children: [key, values] }: { children: [ReactNode, ReactNode] }) => (
  <div className="flex min-w-0 flex-1 flex-col py-1 sm:flex-row sm:items-center sm:gap-1 sm:py-0">
    <div className="flex min-w-0 sm:w-[37cqw] sm:shrink-0">{key}</div>
    <div className="flex min-w-0 items-center gap-1 sm:flex-1">
      <ArrowRightIcon className="ml-1 size-3.5 shrink-0 text-muted-foreground/50 sm:ml-0" />
      {values}
    </div>
  </div>
)

/**
 * Key → value(s) pairs, such as nameserver-policy or hosts. Values are
 * separated by commas: a server may name a group with spaces in its name.
 */
export function MapEditor({
  entries,
  onRename,
  onSet,
  onRemove,
  onMove,
  onAdd,
  keyPlaceholder,
  valuePlaceholder,
  problemsAt,
  disabled,
}: {
  entries: MapEntry[]
  onRename: (from: string, to: string) => void
  onSet: (key: string, values: string[]) => void
  onRemove: (key: string) => void
  onMove: (from: number, to: number) => void
  onAdd: (key: string, values: string[]) => void
  keyPlaceholder: string
  valuePlaceholder: string
  problemsAt: (key: string) => Diagnostic[]
  disabled: boolean
}) {
  const ids = useMemo(() => uniqueIds(entries.map((e) => e.key)), [entries])
  const { shown, showAll, more } = useRest(entries.length, FIRST, {
    force: entries.some(({ key }, i) => i >= FIRST && problemsAt(key).length > 0),
  })
  const [newKey, setNewKey] = useState('')
  const [newValues, setNewValues] = useState('')
  const valueField = useRef<HTMLInputElement>(null)

  /** Whether there is an entry with this key, which it says. */
  const taken = (key: string) => {
    const found = entries.some((e) => e.key === key)
    if (found) toast.error(`「${key}」已存在`)
    return found
  }

  const add = () => {
    const key = newKey.trim()
    const values = splitItems(newValues, true)
    if (!key || values.length === 0 || taken(key)) return
    showAll()
    onAdd(key, values)
    setNewKey('')
    setNewValues('')
  }

  return (
    <div className="@container overflow-hidden rounded-lg border bg-card">
      <SortableList ids={ids.slice(0, shown)} onMove={onMove}>
        {entries.slice(0, shown).map(({ key, values }, i) => (
          <EntryRow
            key={ids[i]}
            id={ids[i]!}
            name={key}
            movable={entries.length > 1}
            disabled={disabled}
            problems={problemsAt(key)}
            onRemove={() => onRemove(key)}
          >
            <Pair>
              <LineInput
                value={key}
                disabled={disabled}
                aria-label={`第 ${i + 1} 项的匹配`}
                onCommit={(text) => {
                  if (!text) onRemove(key)
                  else if (!taken(text)) onRename(key, text)
                }}
              />
              <LineInput
                value={values.join(', ')}
                disabled={disabled}
                aria-label={`第 ${i + 1} 项的值`}
                onCommit={(text) => {
                  const next = splitItems(text, true)
                  if (next.length === 0) onRemove(key)
                  else onSet(key, next)
                }}
              />
            </Pair>
          </EntryRow>
        ))}
      </SortableList>
      <More>{more}</More>
      {disabled && entries.length === 0 && <Unset />}
      {!disabled && (
        <form
          className="flex items-center gap-1 px-1.5"
          onSubmit={(e) => {
            e.preventDefault()
            add()
          }}
        >
          <PlusIcon className="ml-0.5 size-3.5 shrink-0 text-muted-foreground/60" />
          <Pair>
            <input
              value={newKey}
              onChange={(e) => setNewKey(e.target.value)}
              onKeyDown={(e) => {
                // Enter on the key moves on to the value, like Tab.
                if (e.key === 'Enter' && !composing(e) && !newValues.trim()) {
                  e.preventDefault()
                  if (newKey.trim()) valueField.current?.focus()
                }
              }}
              placeholder={keyPlaceholder}
              spellCheck={false}
              aria-label="新的匹配"
              className={cn(plain, 'sm:h-9')}
            />
            <input
              ref={valueField}
              value={newValues}
              onChange={(e) => setNewValues(e.target.value)}
              onBlur={add}
              placeholder={valuePlaceholder}
              spellCheck={false}
              aria-label="新的值"
              className={cn(plain, 'sm:h-9')}
            />
          </Pair>
          <button type="submit" hidden />
        </form>
      )}
    </div>
  )
}
