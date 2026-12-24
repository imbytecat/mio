import { arrayMove } from '@dnd-kit/sortable'
import { ArrowRightIcon, GripVerticalIcon, PlusIcon, XIcon } from 'lucide-react'
import { useMemo, useRef, useState, type ComponentProps, type ReactNode } from 'react'
import { toast } from 'sonner'

import { ProblemMark } from '@/components/problems'
import { SortableList, uniqueIds, useRow } from '@/components/ui/sortable'
import type { Diagnostic } from '@/lib/types'
import { useDraft } from '@/lib/use-draft'
import { cn } from '@/lib/utils'

function splitItems(text: string, commas: boolean): string[] {
  return text
    .split(commas ? /[\n,，]+/ : /\n+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

const plain =
  'h-7 min-w-0 flex-1 rounded-md bg-transparent px-1.5 font-mono text-[12.5px] outline-none placeholder:text-muted-foreground/60 focus-visible:bg-muted/60'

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
      onPaste={(e) => {
        const text = e.clipboardData.getData('text')
        if (!onPasteLines || !/[\r\n]/.test(text)) return
        e.preventDefault()
        onPasteLines(text)
      }}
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
  movable,
  disabled,
  problems,
  onRemove,
  children,
}: {
  id: string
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
      <button
        type="button"
        {...grip}
        aria-label="拖动排序"
        className={cn(
          WITH_ROW,
          'flex h-7 w-4 shrink-0 cursor-grab touch-none items-center justify-center text-muted-foreground/40 active:cursor-grabbing disabled:invisible',
        )}
      >
        <GripVerticalIcon className="size-3.5" />
      </button>
      {children}
      <ProblemMark problems={problems} />
      {!disabled && (
        <button
          type="button"
          onClick={onRemove}
          aria-label="删除"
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

  const add = (text: string) => {
    const given = splitItems(text, commas)
    const fresh = [...new Set(given)].filter((item) => !items.includes(item))
    if (fresh.length < given.length) toast(`${given.length - fresh.length} 项已存在`)
    if (fresh.length > 0) onChange([...items, ...fresh])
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
            {fallback.map((f) => (
              <li key={f} className="truncate">
                {f}
              </li>
            ))}
          </ul>
        </div>
      )}
      <SortableList ids={ids} onMove={(from, to) => onChange(arrayMove(items, from, to))}>
        {items.map((item, i) => (
          <EntryRow
            key={ids[i]}
            id={ids[i]!}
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
    onAdd(key, values)
    setNewKey('')
    setNewValues('')
  }

  return (
    <div className="overflow-hidden rounded-lg border bg-card">
      <SortableList ids={ids} onMove={onMove}>
        {entries.map(({ key, values }, i) => (
          <EntryRow
            key={ids[i]}
            id={ids[i]!}
            movable={entries.length > 1}
            disabled={disabled}
            problems={problemsAt(key)}
            onRemove={() => onRemove(key)}
          >
            <LineInput
              value={key}
              disabled={disabled}
              aria-label="匹配"
              className="max-w-[40%] flex-[2]"
              onCommit={(text) => {
                if (!text) onRemove(key)
                else if (!taken(text)) onRename(key, text)
              }}
            />
            <ArrowRightIcon className="size-3.5 shrink-0 text-muted-foreground/50" />
            <LineInput
              value={values.join(', ')}
              disabled={disabled}
              aria-label="值"
              className="flex-[3]"
              onCommit={(text) => {
                const next = splitItems(text, true)
                if (next.length === 0) onRemove(key)
                else onSet(key, next)
              }}
            />
          </EntryRow>
        ))}
      </SortableList>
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
          <input
            value={newKey}
            onChange={(e) => setNewKey(e.target.value)}
            onKeyDown={(e) => {
              // Enter on the left moves on to the value, like Tab.
              if (e.key === 'Enter' && !e.nativeEvent.isComposing && !newValues.trim()) {
                e.preventDefault()
                if (newKey.trim()) valueField.current?.focus()
              }
            }}
            placeholder={keyPlaceholder}
            spellCheck={false}
            aria-label="新的匹配"
            className={cn(plain, 'h-9 max-w-[40%] flex-[2]')}
          />
          <ArrowRightIcon className="size-3.5 shrink-0 text-muted-foreground/30" />
          <input
            ref={valueField}
            value={newValues}
            onChange={(e) => setNewValues(e.target.value)}
            onBlur={add}
            placeholder={valuePlaceholder}
            spellCheck={false}
            aria-label="新的值"
            className={cn(plain, 'h-9 flex-[3]')}
          />
          <button type="submit" hidden />
        </form>
      )}
    </div>
  )
}
