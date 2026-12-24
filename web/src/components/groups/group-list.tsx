import {
  CircleHelpIcon,
  EyeOffIcon,
  GaugeIcon,
  GripVerticalIcon,
  LifeBuoyIcon,
  MousePointerClickIcon,
  ScaleIcon,
} from 'lucide-react'
import { useEffect, useMemo, useRef, type ReactNode } from 'react'

import { ProblemMark } from '@/components/problems'
import { SortableList, uniqueIds, useRow } from '@/components/ui/sortable'
import type { Diagnostic, GroupMembers } from '@/lib/types'
import { cn } from '@/lib/utils'
import { useDoc, useEditor } from '@/store/editor'

import { isGroupType, memberCount, TYPE_INFO, waitingFor, type GroupView } from './model'

export function TypeIcon({ type, className }: { type: string; className?: string | undefined }) {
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
  return type ? `未知类型 ${type}` : '未设置类型'
}

function memberSummary(count: number, downloading: boolean): string {
  if (downloading) return `${count} 个成员，订阅加载中`
  return count === 0 ? '暂无成员' : `${count} 个成员`
}

function Row({
  id,
  group,
  selected,
  members,
  problems,
  draggable,
  onSelect,
}: {
  id: string
  group: GroupView
  selected: boolean
  /** How many members it has, once known. */
  members: string | undefined
  problems: Diagnostic[]
  draggable: boolean
  onSelect: () => void
}) {
  const { row, grip, dragging } = useRow(id, !draggable)
  return (
    <div
      {...row}
      data-group={group.name}
      className={cn('group/row relative', dragging && 'opacity-40')}
    >
      <button
        type="button"
        onClick={onSelect}
        aria-current={selected ? 'true' : undefined}
        className={cn(
          'relative flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/40',
          selected
            ? 'bg-accent before:absolute before:inset-y-2 before:left-0 before:w-0.5 before:rounded-full before:bg-brand'
            : 'hover:bg-muted/60',
        )}
      >
        <TypeIcon type={group.type} className={selected ? undefined : 'text-muted-foreground'} />
        <span className="grid min-w-0 flex-1">
          <span className="truncate text-sm font-medium">{group.name || '（未命名）'}</span>
          <span className="truncate text-xs text-muted-foreground">
            {[typeLabel(group.type), members].filter(Boolean).join(' · ')}
          </span>
        </span>
        {group.hidden && (
          <EyeOffIcon className="size-3.5 shrink-0 text-muted-foreground" aria-label="已隐藏" />
        )}
        <ProblemMark problems={problems} />
      </button>
      {draggable && (
        <button
          type="button"
          {...grip}
          aria-label={`调整「${group.name}」的顺序`}
          className="absolute top-1/2 -left-4 flex h-7 w-4 -translate-y-1/2 cursor-grab touch-none items-center justify-center rounded text-muted-foreground/50 opacity-0 outline-none group-hover/row:opacity-100 focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring/40 active:cursor-grabbing [@media(hover:none)]:opacity-100"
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
  const ids = useMemo(() => uniqueIds(groups.map((g) => g.name)), [groups])
  const scrollRef = useRef<HTMLDivElement>(null)

  // Keep the selected group in view, e.g. after a jump from a reference.
  useEffect(() => {
    if (!selected) return
    const el = scrollRef.current?.querySelector(`[data-group="${globalThis.CSS.escape(selected)}"]`)
    el?.scrollIntoView({ block: 'nearest' })
  }, [selected])

  const summary = (of: GroupMembers | undefined, group: GroupView) =>
    of &&
    memberSummary(
      memberCount(group, of.members),
      waitingFor(doc, of.pending, states).downloading !== undefined,
    )

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {header}
      <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto px-3 pb-3 pl-5">
        <SortableList
          ids={ids}
          onMove={onMove}
          overlay={(at) => (
            <div className="flex items-center gap-2.5 rounded-lg border bg-card px-2.5 py-2 shadow-lg">
              <TypeIcon type={groups[at]!.type} className="text-muted-foreground" />
              <span className="truncate text-sm font-medium">{groups[at]!.name}</span>
            </div>
          )}
        >
          <div className="grid gap-0.5">
            {groups.map((g, i) => (
              <Row
                key={ids[i]}
                id={ids[i]!}
                group={g}
                selected={g.name === selected}
                members={summary(members?.[g.name], g)}
                problems={problems(g.index)}
                draggable={!readOnly && groups.length > 1}
                onSelect={() => onSelect(g.name)}
              />
            ))}
          </div>
        </SortableList>
      </div>
      {footer}
    </div>
  )
}
