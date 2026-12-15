import {
  closestCenter,
  DndContext,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import { restrictToParentElement, restrictToVerticalAxis } from '@dnd-kit/modifiers'
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { AlertTriangleIcon, ArrowRightIcon, GripVerticalIcon, PlusIcon, XIcon } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { toast } from 'sonner'

import { Tooltip } from '@/components/ui/menu'
import { cn } from '@/lib/utils'

/** Stable ids from content and occurrence, so drag state survives edits. */
function idsOf(items: string[]): string[] {
  const seen = new Map<string, number>()
  return items.map((item) => {
    const n = (seen.get(item) ?? 0) + 1
    seen.set(item, n)
    return `${item}\u0000${n}`
  })
}

export function splitItems(text: string, commas: boolean): string[] {
  return text
    .split(commas ? /[\n,，]+/ : /\n+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

function useSortSensors() {
  return useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )
}

const plain =
  'h-7 min-w-0 flex-1 rounded-md bg-transparent px-1.5 text-[12.5px] outline-none placeholder:text-muted-foreground/60 focus-visible:bg-muted/60'

/** A field that saves on Enter or when it loses focus; Escape restores it. */
function LineInput({
  value,
  onCommit,
  placeholder,
  mono,
  autoFocus,
  disabled,
  className,
  clearOnCommit,
  ariaLabel,
  onPasteLines,
}: {
  value: string
  onCommit: (v: string) => void
  placeholder?: string | undefined
  mono?: boolean | undefined
  autoFocus?: boolean | undefined
  disabled?: boolean | undefined
  className?: string | undefined
  /** For "add" fields: empty again after saving. */
  clearOnCommit?: boolean | undefined
  ariaLabel?: string | undefined
  /** Text fields drop line breaks: take a multi-line paste whole instead. */
  onPasteLines?: ((text: string) => void) | undefined
}) {
  const [draft, setDraft] = useState(value)
  const focused = useRef(false)
  const cancelled = useRef(false)
  useEffect(() => {
    if (!focused.current) setDraft(value)
  }, [value])
  const save = () => {
    if (draft.trim() !== value.trim()) onCommit(draft.trim())
    if (clearOnCommit) setDraft('')
  }
  return (
    <input
      value={draft}
      disabled={disabled}
      autoFocus={autoFocus}
      spellCheck={false}
      aria-label={ariaLabel}
      placeholder={placeholder}
      onChange={(e) => setDraft(e.target.value)}
      onPaste={(e) => {
        const text = e.clipboardData.getData('text')
        if (!onPasteLines || !/[\r\n]/.test(text)) return
        e.preventDefault()
        onPasteLines(text)
      }}
      onFocus={() => {
        focused.current = true
      }}
      onBlur={() => {
        focused.current = false
        if (cancelled.current) {
          cancelled.current = false
          setDraft(value)
          return
        }
        save()
      }}
      onKeyDown={(e) => {
        if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
          e.preventDefault()
          save()
        } else if (e.key === 'Escape') {
          e.preventDefault()
          cancelled.current = true
          e.currentTarget.blur()
        }
      }}
      className={cn(plain, mono && 'font-mono', className)}
    />
  )
}

function Grip({
  sortable,
  disabled,
}: {
  sortable: ReturnType<typeof useSortable>
  disabled: boolean
}) {
  return (
    <button
      type="button"
      ref={sortable.setActivatorNodeRef}
      {...sortable.attributes}
      {...sortable.listeners}
      disabled={disabled}
      aria-label="拖动排序"
      className="flex h-7 w-4 shrink-0 cursor-grab touch-none items-center justify-center text-muted-foreground/40 opacity-0 group-hover:opacity-100 focus-visible:opacity-100 active:cursor-grabbing disabled:invisible"
    >
      <GripVerticalIcon className="size-3.5" />
    </button>
  )
}

function RemoveButton({ onClick, disabled }: { onClick: () => void; disabled?: boolean }) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      aria-label="删除"
      className="flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground opacity-0 group-hover:opacity-100 hover:bg-accent hover:text-foreground focus-visible:opacity-100 disabled:hidden"
    >
      <XIcon className="size-3.5" />
    </button>
  )
}

function SortableRow({
  id,
  disabled,
  children,
}: {
  id: string
  disabled: boolean
  children: (sortable: ReturnType<typeof useSortable>) => ReactNode
}) {
  const sortable = useSortable({ id, disabled })
  return (
    <div
      ref={sortable.setNodeRef}
      style={{
        transform: CSS.Translate.toString(sortable.transform),
        transition: sortable.transition,
      }}
      className={cn(
        'group flex min-h-9 items-center gap-1 border-b bg-card px-1.5 last:border-b-0',
        sortable.isDragging && 'relative z-10 rounded-md shadow-md',
      )}
    >
      {children(sortable)}
    </div>
  )
}

// ---------------------------------------------------------------------------

/** An ordered list of strings: drag to reorder, click to edit, paste several at once. */
export function ListEditor({
  items,
  onChange,
  placeholder = '添加…',
  validate,
  commas = true,
  mono = true,
  disabled = false,
  fallback,
}: {
  items: string[]
  onChange: (next: string[]) => void
  placeholder?: string | undefined
  /** A warning for an item, shown next to it. */
  validate?: ((item: string) => string | null) | undefined
  /** Split pasted text on commas as well as lines. */
  commas?: boolean | undefined
  mono?: boolean | undefined
  disabled?: boolean | undefined
  /** What Mihomo uses while the list is not set. */
  fallback?: string[] | undefined
}) {
  const ids = useMemo(() => idsOf(items), [items])
  const showFallback = items.length === 0 && fallback !== undefined && fallback.length > 0
  const sensors = useSortSensors()

  const add = (text: string) => {
    const fresh = splitItems(text, commas)
    const next = [...items]
    let dupes = 0
    for (const f of fresh) {
      if (next.includes(f)) dupes++
      else next.push(f)
    }
    if (dupes > 0) toast(`${dupes} 项已经在列表里`)
    if (next.length !== items.length) onChange(next)
  }

  const onDragEnd = (e: DragEndEvent) => {
    if (!e.over || e.active.id === e.over.id) return
    const from = ids.indexOf(String(e.active.id))
    const to = ids.indexOf(String(e.over.id))
    if (from >= 0 && to >= 0) onChange(arrayMove(items, from, to))
  }

  return (
    <div className="overflow-hidden rounded-lg border bg-card">
      {showFallback && (
        <div className="border-b px-3 py-2 last:border-b-0">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs text-muted-foreground">
              未设置，Mihomo 默认使用下面这些，添加后替换：
            </span>
            {!disabled && (
              <button
                type="button"
                onClick={() => onChange(fallback)}
                className="rounded px-1.5 py-0.5 text-xs text-muted-foreground outline-none hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
              >
                在此基础上修改
              </button>
            )}
          </div>
          <ul
            className={cn(
              'mt-1 grid gap-0.5 text-[12.5px] text-muted-foreground',
              mono && 'font-mono',
            )}
          >
            {fallback.map((f) => (
              <li key={f} className="truncate">
                {f}
              </li>
            ))}
          </ul>
        </div>
      )}
      <DndContext
        sensors={sensors}
        collisionDetection={closestCenter}
        modifiers={[restrictToVerticalAxis, restrictToParentElement]}
        onDragEnd={onDragEnd}
      >
        <SortableContext items={ids} strategy={verticalListSortingStrategy}>
          {items.map((item, i) => {
            const problem = validate?.(item) ?? null
            return (
              <SortableRow key={ids[i]} id={ids[i]!} disabled={disabled || items.length < 2}>
                {(sortable) => (
                  <>
                    <Grip sortable={sortable} disabled={disabled || items.length < 2} />
                    <LineInput
                      value={item}
                      mono={mono}
                      disabled={disabled}
                      ariaLabel={`第 ${i + 1} 项`}
                      onCommit={(v) => {
                        const parts = splitItems(v, commas)
                        const next = [...items]
                        next.splice(i, 1, ...parts)
                        onChange(next)
                      }}
                    />
                    {problem && (
                      <Tooltip content={problem}>
                        <AlertTriangleIcon
                          className="size-3.5 shrink-0 text-warning"
                          aria-label={problem}
                        />
                      </Tooltip>
                    )}
                    <RemoveButton
                      disabled={disabled}
                      onClick={() => onChange(items.filter((_, j) => j !== i))}
                    />
                  </>
                )}
              </SortableRow>
            )
          })}
        </SortableContext>
      </DndContext>
      {disabled && items.length === 0 && !showFallback && (
        <p className="px-3 py-2 text-xs text-muted-foreground">未设置</p>
      )}
      {!disabled && (
        <div className="flex items-center gap-1 px-1.5">
          <PlusIcon className="ml-0.5 size-3.5 shrink-0 text-muted-foreground/60" />
          <LineInput
            value=""
            clearOnCommit
            mono={mono}
            placeholder={placeholder}
            ariaLabel="添加"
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
 * separated by commas or spaces.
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
  validateValue,
  disabled = false,
}: {
  entries: MapEntry[]
  onRename: (from: string, to: string) => void
  onSet: (key: string, values: string[]) => void
  onRemove: (key: string) => void
  onMove: (from: number, to: number) => void
  onAdd: (key: string, values: string[]) => void
  keyPlaceholder: string
  valuePlaceholder: string
  validateValue?: ((v: string) => string | null) | undefined
  disabled?: boolean | undefined
}) {
  const ids = useMemo(() => idsOf(entries.map((e) => e.key)), [entries])
  const sensors = useSortSensors()
  const [newKey, setNewKey] = useState('')
  const [newValues, setNewValues] = useState('')
  const valueField = useRef<HTMLInputElement>(null)

  const values = (text: string) =>
    text
      .split(/[\s,，]+/)
      .map((s) => s.trim())
      .filter(Boolean)

  const add = () => {
    const key = newKey.trim()
    const list = values(newValues)
    if (!key || list.length === 0) return
    if (entries.some((e) => e.key === key)) {
      toast.error(`「${key}」已经存在`)
      return
    }
    onAdd(key, list)
    setNewKey('')
    setNewValues('')
  }

  const onDragEnd = (e: DragEndEvent) => {
    if (!e.over || e.active.id === e.over.id) return
    const from = ids.indexOf(String(e.active.id))
    const to = ids.indexOf(String(e.over.id))
    if (from >= 0 && to >= 0) onMove(from, to)
  }

  return (
    <div className="overflow-hidden rounded-lg border bg-card">
      <DndContext
        sensors={sensors}
        collisionDetection={closestCenter}
        modifiers={[restrictToVerticalAxis, restrictToParentElement]}
        onDragEnd={onDragEnd}
      >
        <SortableContext items={ids} strategy={verticalListSortingStrategy}>
          {entries.map((entry, i) => {
            const problems = validateValue
              ? entry.values.map(validateValue).filter((p): p is string => p !== null)
              : []
            return (
              <SortableRow key={ids[i]} id={ids[i]!} disabled={disabled || entries.length < 2}>
                {(sortable) => (
                  <>
                    <Grip sortable={sortable} disabled={disabled || entries.length < 2} />
                    <LineInput
                      value={entry.key}
                      mono
                      disabled={disabled}
                      ariaLabel="匹配"
                      className="max-w-[40%] flex-[2]"
                      onCommit={(v) => {
                        if (!v) onRemove(entry.key)
                        else if (entries.some((e) => e.key === v)) toast.error(`「${v}」已经存在`)
                        else onRename(entry.key, v)
                      }}
                    />
                    <ArrowRightIcon className="size-3.5 shrink-0 text-muted-foreground/50" />
                    <LineInput
                      value={entry.values.join(', ')}
                      mono
                      disabled={disabled}
                      ariaLabel="值"
                      className="flex-[3]"
                      onCommit={(v) => {
                        const list = values(v)
                        if (list.length === 0) onRemove(entry.key)
                        else onSet(entry.key, list)
                      }}
                    />
                    {problems.length > 0 && (
                      <Tooltip content={problems.join('；')}>
                        <AlertTriangleIcon
                          className="size-3.5 shrink-0 text-warning"
                          aria-label={problems[0]}
                        />
                      </Tooltip>
                    )}
                    <RemoveButton disabled={disabled} onClick={() => onRemove(entry.key)} />
                  </>
                )}
              </SortableRow>
            )
          })}
        </SortableContext>
      </DndContext>
      {disabled && entries.length === 0 && (
        <p className="px-3 py-2 text-xs text-muted-foreground">未设置</p>
      )}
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
            className={cn(plain, 'h-9 max-w-[40%] flex-[2] font-mono')}
          />
          <ArrowRightIcon className="size-3.5 shrink-0 text-muted-foreground/30" />
          <input
            ref={valueField}
            value={newValues}
            onChange={(e) => setNewValues(e.target.value)}
            onBlur={() => {
              if (newKey.trim() && newValues.trim()) add()
            }}
            placeholder={valuePlaceholder}
            spellCheck={false}
            aria-label="新的值"
            className={cn(plain, 'h-9 flex-[3] font-mono')}
          />
          <button type="submit" hidden />
        </form>
      )}
    </div>
  )
}
