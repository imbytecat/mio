import {
  CircleHelpIcon,
  EyeOffIcon,
  GaugeIcon,
  LifeBuoyIcon,
  MousePointerClickIcon,
  ScaleIcon,
} from 'lucide-react'
import { useEffect, useRef, type ReactNode } from 'react'

import { ProblemMark } from '@/components/problems'
import { Off } from '@/components/ui/misc'
import { Grip, SortableList, useRow, useRowIds } from '@/components/ui/sortable'
import type { Diagnostic, GroupMembers } from '@/lib/types'
import { cn, formatCount } from '@/lib/utils'
import { useDoc, useEditor } from '@/store/editor'

import { isGroupType, memberCount, waitingFor, type GroupView } from './model'

function TypeIcon({ type, className }: { type: string; className?: string | undefined }) {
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

function typeLabel(type: string): string {
  if (isGroupType(type)) return type
  return type ? `未知类型 ${type}` : '未设置类型'
}

function memberSummary(count: number, downloading: boolean): string {
  if (count === 0 && !downloading) return '没有成员'
  return `${formatCount(count)} 个成员${downloading ? '，正在获取节点' : ''}`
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
    <div {...row} data-group className={cn('group/row relative', dragging && 'opacity-40')}>
      <button
        type="button"
        onClick={onSelect}
        aria-current={selected ? 'true' : undefined}
        className={cn(
          'relative flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/40',
          // Without room for both, the list is on a page of its own, where none is open.
          selected
            ? 'lg:bg-accent lg:before:absolute lg:before:inset-y-2 lg:before:left-0 lg:before:w-0.5 lg:before:rounded-full lg:before:bg-brand'
            : 'hover:bg-muted/60',
        )}
      >
        <TypeIcon
          type={group.type}
          className={cn(
            selected ? 'max-lg:text-muted-foreground' : 'text-muted-foreground',
            group.off && 'opacity-50',
          )}
        />
        <span className="grid min-w-0 flex-1">
          <span
            className={cn('truncate text-sm font-medium', group.off && 'text-muted-foreground')}
          >
            {group.name || '未命名'}
          </span>
          <span className="truncate text-xs text-muted-foreground">
            {[typeLabel(group.type), members].filter(Boolean).join(' · ')}
          </span>
        </span>
        {group.off && <Off />}
        {group.hidden && (
          <EyeOffIcon className="size-3.5 shrink-0 text-muted-foreground" aria-label="已隐藏" />
        )}
        <ProblemMark problems={problems} />
      </button>
      {draggable && (
        <Grip
          grip={grip}
          label={`调整“${group.name}”的顺序`}
          className="absolute top-1/2 -left-4 w-4 -translate-y-1/2 opacity-0 group-hover/row:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100"
        />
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
}: {
  groups: GroupView[]
  /** The position of the one that is open, -1 for none. */
  selected: number
  members: Record<string, GroupMembers> | undefined
  problems: (index: number) => Diagnostic[]
  readOnly: boolean
  onSelect: (position: number) => void
  /** Moves the group at list position from to position to. */
  onMove: (from: number, to: number) => void
  header: ReactNode
}) {
  const doc = useDoc()
  const states = useEditor((s) => s.inspection?.providers)
  const ids = useRowIds(groups.map((g) => g.name))
  const scrollRef = useRef<HTMLDivElement>(null)

  // Keep the selected group in view, e.g. after a jump from a reference.
  useEffect(() => {
    const rows = scrollRef.current?.querySelectorAll('[data-group]')
    rows?.[selected]?.scrollIntoView({ block: 'nearest' })
  }, [selected])

  const summary = (of: GroupMembers | undefined) =>
    of &&
    memberSummary(memberCount(of), waitingFor(doc, of.pending, states).downloading !== undefined)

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
                selected={i === selected}
                members={summary(members?.[g.name])}
                problems={problems(g.index)}
                draggable={!readOnly && groups.length > 1}
                onSelect={() => onSelect(i)}
              />
            ))}
          </div>
        </SortableList>
      </div>
    </div>
  )
}
