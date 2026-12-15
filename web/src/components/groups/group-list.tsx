import {
  closestCenter,
  DndContext,
  DragOverlay,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import { restrictToVerticalAxis } from '@dnd-kit/modifiers'
import { SortableContext, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { CSS as DndCSS } from '@dnd-kit/utilities'
import {
  AlertCircleIcon,
  AlertTriangleIcon,
  CircleHelpIcon,
  EyeOffIcon,
  GaugeIcon,
  GripVerticalIcon,
  LifeBuoyIcon,
  MousePointerClickIcon,
  ScaleIcon,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'

import type { Diagnostic, GroupMembers } from '@/lib/types'
import { cn } from '@/lib/utils'
import { useDoc, useEditor } from '@/store/editor'

import { isGroupType, onlyFallback, realPending, TYPE_INFO, type GroupView } from './model'

export function TypeIcon({ type, className }: { type: string; className?: string }) {
  const cls = cn('size-4 shrink-0', className)
  switch (type) {
    case 'select':
      return <MousePointerClickIcon className={cls} />
    case 'url-test':
      return <GaugeIcon className={cls} />
    case 'fallback':
      return <LifeBuoyIcon className={cls} />
    case 'load-balance':
      return <ScaleIcon className={cls} />
    default:
      return <CircleHelpIcon className={cls} />
  }
}

export function typeLabel(type: string): string {
  if (isGroupType(type)) return TYPE_INFO[type].label
  if (type === 'relay') return 'relay（已移除）'
  return type ? `未知类型 ${type}` : '未设置类型'
}

/** Ids for sortable rows: the name, made unique if a name repeats. */
function rowIds(groups: GroupView[]): string[] {
  const seen = new Map<string, number>()
  return groups.map((g) => {
    const n = (seen.get(g.name) ?? 0) + 1
    seen.set(g.name, n)
    return n === 1 ? g.name : `${g.name}#${n}`
  })
}

function memberSummary(group: GroupView, members: GroupMembers, pending: boolean): string {
  const count = onlyFallback(group, members.members) ? 0 : members.members.length
  if (pending) return `${count} 个成员，订阅加载中`
  return count === 0 ? '没有成员' : `${count} 个成员`
}

function Row({
  id,
  group,
  selected,
  members,
  pending,
  problems,
  draggable,
  onSelect,
}: {
  id: string
  group: GroupView
  selected: boolean
  members: GroupMembers | undefined
  /** Some of its subscriptions are still downloading. */
  pending: boolean
  problems: Diagnostic[]
  draggable: boolean
  onSelect: () => void
}) {
  const s = useSortable({ id, disabled: !draggable, animateLayoutChanges: () => false })
  const error = problems.some((d) => d.level === 'error')
  return (
    <div
      ref={s.setNodeRef}
      style={{ transform: DndCSS.Translate.toString(s.transform), transition: s.transition }}
      data-group={group.name}
      className={cn('group/row relative', s.isDragging && 'opacity-40')}
    >
      <button
        type="button"
        onClick={onSelect}
        aria-current={selected ? 'true' : undefined}
        className={cn(
          'relative flex w-full items-center gap-2.5 rounded-lg py-2 pr-2.5 pl-2.5 text-left transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/40',
          selected
            ? 'bg-accent before:absolute before:inset-y-2 before:left-0 before:w-0.5 before:rounded-full before:bg-brand'
            : 'hover:bg-muted/60',
        )}
      >
        <span className={cn('text-muted-foreground', selected && 'text-foreground')}>
          <TypeIcon type={group.type} />
        </span>
        <span className="grid min-w-0 flex-1">
          <span className="truncate text-sm font-medium">{group.name || '（未命名）'}</span>
          <span className="truncate text-xs text-muted-foreground">
            {typeLabel(group.type)}
            {members ? ` · ${memberSummary(group, members, pending)}` : ''}
          </span>
        </span>
        {group.hidden && (
          <EyeOffIcon className="size-3.5 shrink-0 text-muted-foreground" aria-label="已隐藏" />
        )}
        {problems.length > 0 &&
          (error ? (
            <AlertCircleIcon className="size-4 shrink-0 text-destructive" aria-label="有错误" />
          ) : (
            <AlertTriangleIcon className="size-4 shrink-0 text-warning" aria-label="有提醒" />
          ))}
      </button>
      {draggable && (
        <button
          type="button"
          ref={s.setActivatorNodeRef}
          {...s.attributes}
          {...s.listeners}
          tabIndex={-1}
          aria-label="拖动排序"
          className="absolute top-1/2 -left-4 flex h-7 w-4 -translate-y-1/2 cursor-grab touch-none items-center justify-center text-muted-foreground/50 opacity-0 group-hover/row:opacity-100 active:cursor-grabbing [@media(hover:none)]:opacity-100"
        >
          <GripVerticalIcon className="size-3.5" />
        </button>
      )}
    </div>
  )
}

export function GroupList({
  groups,
  selected,
  members,
  problems,
  readOnly,
  onSelect,
  onMove,
  header,
  footer,
}: {
  groups: GroupView[]
  selected: string | null
  members: Record<string, GroupMembers> | undefined
  problems: (index: number) => Diagnostic[]
  readOnly: boolean
  onSelect: (name: string) => void
  /** Moves the group at list position from to position to. */
  onMove: (from: number, to: number) => void
  header?: ReactNode
  footer?: ReactNode
}) {
  const doc = useDoc()
  const states = useEditor((s) => s.inspection?.providers)
  const ids = useMemo(() => rowIds(groups), [groups])
  const [active, setActive] = useState<string | null>(null)
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }))
  const scrollRef = useRef<HTMLDivElement>(null)

  // Keep the selected group in view, e.g. after a jump from a reference.
  useEffect(() => {
    if (!selected) return
    const el = scrollRef.current?.querySelector(`[data-group="${globalThis.CSS.escape(selected)}"]`)
    el?.scrollIntoView({ block: 'nearest' })
  }, [selected])

  const onDragEnd = (e: DragEndEvent) => {
    setActive(null)
    if (!e.over || e.active.id === e.over.id) return
    const from = ids.indexOf(String(e.active.id))
    const to = ids.indexOf(String(e.over.id))
    if (from >= 0 && to >= 0) onMove(from, to)
  }

  const dragged = active ? groups[ids.indexOf(active)] : undefined

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {header}
      <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto px-3 pb-3 pl-5">
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          modifiers={[restrictToVerticalAxis]}
          onDragStart={(e) => setActive(String(e.active.id))}
          onDragEnd={onDragEnd}
          onDragCancel={() => setActive(null)}
        >
          <SortableContext items={ids} strategy={verticalListSortingStrategy}>
            <div className="grid gap-0.5">
              {groups.map((g, i) => (
                <Row
                  key={ids[i]}
                  id={ids[i]!}
                  group={g}
                  selected={g.name === selected}
                  members={members?.[g.name]}
                  pending={realPending(doc, members?.[g.name]?.pending).some(
                    (p) => (states?.[p]?.status ?? 'pending') === 'pending',
                  )}
                  problems={problems(g.index)}
                  draggable={!readOnly && groups.length > 1}
                  onSelect={() => onSelect(g.name)}
                />
              ))}
            </div>
          </SortableContext>
          <DragOverlay dropAnimation={null}>
            {dragged ? (
              <div className="flex items-center gap-2.5 rounded-lg border bg-card px-2.5 py-2 shadow-lg">
                <TypeIcon type={dragged.type} className="text-muted-foreground" />
                <span className="truncate text-sm font-medium">{dragged.name}</span>
              </div>
            ) : null}
          </DragOverlay>
        </DndContext>
      </div>
      {footer}
    </div>
  )
}
