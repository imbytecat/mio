import type { DraggableAttributes, DraggableSyntheticListeners } from '@dnd-kit/core'
import {
  AlertCircleIcon,
  AlertTriangleIcon,
  ArrowDownToLineIcon,
  ArrowUpToLineIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CopyPlusIcon,
  EyeIcon,
  EyeOffIcon,
  GripVerticalIcon,
  HeadingIcon,
  BookMarkedIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PinIcon,
  Trash2Icon,
} from 'lucide-react'
import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'

import { OutboundPicker } from '@/components/outbound-picker'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  MenuShortcut,
  Tooltip,
} from '@/components/ui/menu'
import { CATEGORY_TONE, headerTitle, ruleType, splitRule, type RuleCategory } from '@/lib/rules'
import type { Diagnostic, RuleSet, SourceState } from '@/lib/types'
import { cn, modKey } from '@/lib/utils'

import { geoHint } from './condition'

/** A small dot in the colour of a kind of rule. */
function CATEGORY_DOT(category: RuleCategory | undefined): string {
  return category ? `tone-dot ${CATEGORY_TONE[category]}` : 'tone-dot tone-gray'
}

/** The rule type as a coloured dot and its name: calm enough to repeat on every row. */
export function RuleKind({
  type,
  disabled,
  className,
}: {
  type: string
  disabled?: boolean
  className?: string
}) {
  const t = ruleType(type)
  return (
    <span
      className={cn('flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground', className)}
      title={type}
    >
      <span
        className={cn(
          'size-1.5 shrink-0 rounded-full',
          disabled ? 'bg-muted-foreground/35' : CATEGORY_DOT(t?.category),
        )}
      />
      <span className="truncate">{t?.label ?? type}</span>
    </span>
  )
}

export interface DragProps {
  attributes: DraggableAttributes
  listeners: DraggableSyntheticListeners
  setActivatorNodeRef: (el: HTMLElement | null) => void
  setNodeRef: (el: HTMLElement | null) => void
  style: CSSProperties
  /** This row is the one being dragged (an overlay follows the pointer). */
  dragging: boolean
}

export interface RuleActions {
  select: (id: string) => void
  /** Opens the editor: a dialog for rules, the title in place for headers. */
  startEdit: (id: string) => void
  cancelEdit: () => void
  /** Edits the set of the rule library a rule uses, where it is. */
  editSet: (set: RuleSet) => void
  remove: (id: string) => void
  duplicate: (id: string) => void
  toggle: (id: string) => void
  retarget: (id: string, target: string) => void
  moveTop: (id: string) => void
  /** To the end, before the MATCH rule when there is one. */
  moveEnd: (id: string) => void
  insertHeader: (id: string) => void
}

export type TargetKind = 'group' | 'proxy' | 'direct' | 'reject' | 'pass' | 'missing'

const TARGET_STYLE: Record<TargetKind, string> = {
  group: 'bg-secondary text-secondary-foreground ring-1 ring-border/70 ring-inset',
  proxy: 'text-foreground ring-1 ring-border ring-inset',
  direct: 'tone tone-green',
  reject: 'tone tone-red',
  pass: 'bg-muted text-muted-foreground',
  missing: 'text-destructive ring-1 ring-destructive/50 ring-inset',
}

function ruleSetLabel(
  state: SourceState | undefined,
): { text: string; tone: 'muted' | 'warn' | 'error' } | null {
  if (!state) return null
  const count = `${state.count.toLocaleString('zh-CN')} 条`
  switch (state.status) {
    case 'ok':
    case 'local':
      return { text: count, tone: 'muted' }
    case 'stale':
      return { text: `${count} · 更新失败`, tone: 'warn' }
    case 'pending':
      return { text: '下载中…', tone: 'muted' }
    case 'error':
      return { text: '无法读取', tone: 'error' }
  }
}

function Problems({ items }: { items: Diagnostic[] }) {
  if (items.length === 0) return null
  const error = items.some((d) => d.level === 'error')
  return (
    <Tooltip content={items.map((d) => d.message).join('；')}>
      {error ? (
        <AlertCircleIcon className="size-4 shrink-0 text-destructive" />
      ) : (
        <AlertTriangleIcon className="size-4 shrink-0 text-warning" />
      )}
    </Tooltip>
  )
}

/** Inline editor for a header title. Enter saves, Escape cancels, leaving the field saves. */
function EditInput({
  initial,
  onCommit,
  onCancel,
  placeholder,
}: {
  initial: string
  onCommit: (value: string) => void
  onCancel: () => void
  placeholder?: string
}) {
  const [value, setValue] = useState(initial)
  const ref = useRef<HTMLInputElement>(null)
  const done = useRef(false)
  useEffect(() => {
    ref.current?.focus()
    ref.current?.select()
  }, [])
  const finish = (commit: boolean) => {
    if (done.current) return
    done.current = true
    const v = value.trim()
    if (commit && v && v !== initial.trim()) onCommit(v)
    else onCancel()
  }
  return (
    <div className="grid min-w-0 flex-1 py-1">
      <input
        ref={ref}
        value={value}
        spellCheck={false}
        placeholder={placeholder}
        onChange={(e) => setValue(e.target.value)}
        onClick={(e) => e.stopPropagation()}
        onDoubleClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          e.stopPropagation()
          if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
            e.preventDefault()
            finish(true)
          }
          if (e.key === 'Escape') {
            e.preventDefault()
            finish(false)
          }
        }}
        onBlur={() => finish(true)}
        className="h-7 w-full min-w-0 rounded-md border border-ring bg-card px-2 text-[13px] ring-[3px] ring-ring/20 outline-none"
      />
    </div>
  )
}

function Grip({ drag, enabled, label }: { drag: DragProps; enabled: boolean; label: string }) {
  return (
    <button
      type="button"
      ref={drag.setActivatorNodeRef}
      {...drag.attributes}
      {...drag.listeners}
      disabled={!enabled}
      tabIndex={-1}
      onClick={(e) => e.stopPropagation()}
      className="flex h-7 w-5 shrink-0 cursor-grab touch-none items-center justify-center rounded text-muted-foreground/50 opacity-0 max-md:opacity-100 pointer-coarse:opacity-100 group-hover:opacity-100 hover:bg-accent active:cursor-grabbing disabled:invisible"
      aria-label={label}
    >
      <GripVerticalIcon className="size-3.5" />
    </button>
  )
}

/** Where the drag handle would be, for the final MATCH, which stays last. */
function Pin() {
  return (
    <Tooltip content="兜底规则总在最后">
      <span className="flex h-7 w-5 shrink-0 items-center justify-center text-muted-foreground/50 opacity-0 max-md:opacity-100 pointer-coarse:opacity-100 group-hover:opacity-100">
        <PinIcon className="size-3.5" />
      </span>
    </Tooltip>
  )
}

export function RuleLine({
  id,
  raw,
  note,
  index,
  disabled,
  unreachable,
  pinned,
  selected,
  flash,
  problems,
  set,
  state,
  targetKind,
  section,
  drag,
  draggable,
  actions,
}: {
  id: string
  raw: string
  note: string
  index: number
  disabled: boolean
  unreachable: boolean
  /** The final MATCH, which stays last. */
  pinned: boolean
  selected: boolean
  flash: boolean
  problems: Diagnostic[]
  /** The set of the rule library a RULE-SET rule uses. */
  set: RuleSet | undefined
  /** What the profile reads from that set. */
  state: SourceState | undefined
  targetKind: TargetKind
  /** Shown while filtering, when section headers are hidden. */
  section?: string | undefined
  drag: DragProps
  draggable: boolean
  actions: RuleActions
}) {
  const parts = splitRule(raw)
  const status = parts.type === 'RULE-SET' && !disabled ? ruleSetLabel(state ?? set?.state) : null
  const hint = geoHint(parts.type, parts.payload)
  return (
    <div
      ref={drag.setNodeRef}
      style={drag.style}
      data-row={id}
      onClick={() =>
        window.matchMedia('(pointer: coarse)').matches ? actions.startEdit(id) : actions.select(id)
      }
      onDoubleClick={() => actions.startEdit(id)}
      className={cn(
        'group relative flex min-h-9 items-center gap-2 border-b border-border/50 pr-2 pl-1 text-sm',
        selected
          ? 'bg-accent before:absolute before:inset-y-1.5 before:left-0 before:w-0.5 before:rounded-full before:bg-brand'
          : 'bg-card hover:bg-accent/50',
        drag.dragging && 'opacity-40',
        flash && 'flash',
      )}
    >
      {pinned ? <Pin /> : <Grip drag={drag} enabled={draggable} label="拖动排序" />}
      <span
        className={cn(
          'w-8 shrink-0 text-right text-xs text-muted-foreground/70 tabular',
          unreachable && 'line-through',
        )}
      >
        {index >= 0 ? index + 1 : '–'}
      </span>
      <RuleKind
        type={parts.type}
        disabled={disabled}
        className="sm:w-[5.5rem] max-sm:[&>span:last-child]:hidden"
      />
      <span
        className={cn(
          'min-w-0 flex-1 truncate',
          (disabled || unreachable) && 'text-muted-foreground',
        )}
        title={set ? `${set.name}${set.note ? ` · ${set.note}` : ''}\n${raw}` : raw}
      >
        <span className={cn(disabled && 'line-through decoration-muted-foreground/50')}>
          {parts.type === 'MATCH' ? (
            '其余所有连接'
          ) : set ? (
            set.name
          ) : (
            <span className="font-mono text-[12.5px]">{parts.payload}</span>
          )}
        </span>
        {hint && <span className="ml-2 text-xs text-muted-foreground">{hint}</span>}
        {parts.params.length > 0 && (
          <span className="ml-2 font-mono text-xs text-muted-foreground">
            {parts.params.join(', ')}
          </span>
        )}
        {status && (
          <span
            className={cn(
              'ml-2 text-xs',
              status.tone === 'error'
                ? 'text-destructive'
                : status.tone === 'warn'
                  ? 'text-warning'
                  : 'text-muted-foreground',
            )}
          >
            {status.text}
          </span>
        )}
        {note && <span className="ml-2 text-xs text-muted-foreground"># {note}</span>}
        {section && <span className="ml-2 text-xs text-muted-foreground/70">· {section}</span>}
      </span>
      {disabled && (
        <span className="shrink-0 rounded-full px-1.5 py-px text-[11px] text-muted-foreground ring-1 ring-border ring-inset">
          已停用
        </span>
      )}
      {unreachable && !disabled && (
        <Tooltip content="在 MATCH 之后，永远不会被匹配到">
          <span className="tone tone-amber shrink-0 rounded-full px-1.5 py-px text-[11px]">
            不会生效
          </span>
        </Tooltip>
      )}
      <Problems items={problems} />
      <span
        className="shrink-0"
        onClick={(e) => e.stopPropagation()}
        onDoubleClick={(e) => e.stopPropagation()}
      >
        <OutboundPicker
          value={parts.target}
          onChange={(t) => actions.retarget(id, t)}
          align="end"
          trigger={
            <button
              type="button"
              className={cn(
                'block max-w-44 truncate rounded-md px-2 py-0.5 text-xs font-medium transition-shadow hover:ring-2 hover:ring-ring/25',
                disabled
                  ? 'text-muted-foreground ring-1 ring-border ring-inset'
                  : TARGET_STYLE[targetKind],
              )}
              title={targetKind === 'missing' ? `「${parts.target}」不存在` : parts.target}
            >
              {parts.target || '未设置'}
            </button>
          }
        />
      </span>
      <RowMenu
        id={id}
        match={parts.type === 'MATCH'}
        set={set}
        disabled={disabled}
        pinned={pinned}
        actions={actions}
      />
    </div>
  )
}

function RowMenu({
  id,
  match,
  set,
  disabled,
  pinned,
  actions,
}: {
  id: string
  match: boolean
  set: RuleSet | undefined
  disabled: boolean
  pinned: boolean
  actions: RuleActions
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          onClick={(e) => e.stopPropagation()}
          className="flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground opacity-0 max-md:opacity-100 pointer-coarse:opacity-100 group-hover:opacity-100 hover:bg-accent focus-visible:opacity-100 data-[state=open]:opacity-100"
          aria-label="更多操作"
        >
          <MoreHorizontalIcon className="size-4" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent onClick={(e) => e.stopPropagation()} className="w-56">
        <DropdownMenuItem onSelect={() => actions.startEdit(id)}>
          <PencilIcon />
          编辑
          <MenuShortcut>Enter</MenuShortcut>
        </DropdownMenuItem>
        {set && (
          <DropdownMenuItem onSelect={() => actions.editSet(set)}>
            <BookMarkedIcon />
            <span className="truncate">在规则库编辑「{set.name}」</span>
          </DropdownMenuItem>
        )}
        <DropdownMenuItem onSelect={() => actions.toggle(id)}>
          {disabled ? <EyeIcon /> : <EyeOffIcon />}
          {disabled ? '启用' : '停用（注释掉）'}
          <MenuShortcut>{modKey} /</MenuShortcut>
        </DropdownMenuItem>
        {!match && (
          <DropdownMenuItem onSelect={() => actions.duplicate(id)}>
            <CopyPlusIcon />
            复制一条
            <MenuShortcut>{modKey} D</MenuShortcut>
          </DropdownMenuItem>
        )}
        {!pinned && (
          <DropdownMenuItem onSelect={() => actions.moveTop(id)}>
            <ArrowUpToLineIcon />
            移到最前面
          </DropdownMenuItem>
        )}
        {!match && (
          <DropdownMenuItem onSelect={() => actions.moveEnd(id)}>
            <ArrowDownToLineIcon />
            移到最后（MATCH 之前）
          </DropdownMenuItem>
        )}
        <DropdownMenuItem onSelect={() => actions.insertHeader(id)}>
          <HeadingIcon />
          从这条开始新分组
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem destructive onSelect={() => actions.remove(id)}>
          <Trash2Icon />
          删除
          <MenuShortcut>Del</MenuShortcut>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export function HeaderLine({
  id,
  text,
  count,
  disabledCount,
  collapsed,
  editing,
  selected,
  sticky,
  drag,
  draggable,
  onToggle,
  onSelect,
  onStartEdit,
  onCommit,
  onCancel,
  onRemove,
  add,
}: {
  id: string
  text: string
  count: number
  disabledCount: number
  collapsed: boolean
  editing: boolean
  selected: boolean
  sticky: boolean
  drag: DragProps
  draggable: boolean
  onToggle: (id: string) => void
  onSelect: (id: string) => void
  onStartEdit: (id: string) => void
  onCommit: (id: string, title: string) => void
  onCancel: () => void
  onRemove: (id: string) => void
  /** Adds rules into this section. */
  add?: ReactNode
}) {
  const [first, ...rest] = text.split('\n')
  return (
    <div
      ref={drag.setNodeRef}
      style={drag.style}
      data-row={id}
      onClick={() => onSelect(id)}
      onDoubleClick={() => onStartEdit(id)}
      className={cn(
        'group flex min-h-9 items-center gap-1 border-b pr-2 pl-1',
        selected ? 'bg-accent' : 'bg-[color-mix(in_oklch,var(--muted)_65%,var(--card))]',
        sticky && 'shadow-sm',
        drag.dragging && 'opacity-40',
      )}
    >
      <Grip drag={drag} enabled={draggable} label="拖动整个分组" />
      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation()
          onToggle(id)
        }}
        className="flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-background/60"
        aria-label={collapsed ? '展开' : '收起'}
      >
        {collapsed ? (
          <ChevronRightIcon className="size-4" />
        ) : (
          <ChevronDownIcon className="size-4" />
        )}
      </button>
      {editing ? (
        <EditInput
          initial={first ?? ''}
          onCommit={(v) => onCommit(id, v)}
          onCancel={onCancel}
          placeholder="分组标题"
        />
      ) : (
        <div className="min-w-0 flex-1 py-1.5">
          <div className="flex items-baseline gap-2">
            <span className="truncate text-[13px] font-semibold">
              {headerTitle(text) || '（无标题）'}
            </span>
            <span className="shrink-0 text-xs text-muted-foreground tabular">
              {count} 条{disabledCount > 0 ? `，${disabledCount} 条停用` : ''}
            </span>
          </div>
          {rest.length > 0 && (
            <p className="truncate text-xs text-muted-foreground">{rest.join(' ')}</p>
          )}
        </div>
      )}
      {!editing && (
        <div className="flex shrink-0 items-center opacity-0 max-md:opacity-100 pointer-coarse:opacity-100 group-hover:opacity-100">
          <IconButton label="重命名" onClick={() => onStartEdit(id)}>
            <PencilIcon className="size-3.5" />
          </IconButton>
          <IconButton label="删除标题（规则保留）" onClick={() => onRemove(id)} danger>
            <Trash2Icon className="size-3.5" />
          </IconButton>
        </div>
      )}
      {!editing && add}
    </div>
  )
}

function IconButton({
  label,
  onClick,
  danger,
  children,
}: {
  label: string
  onClick: () => void
  danger?: boolean
  children: ReactNode
}) {
  return (
    <Tooltip content={label}>
      <button
        type="button"
        aria-label={label}
        onClick={(e) => {
          e.stopPropagation()
          onClick()
        }}
        className={cn(
          'flex size-6 items-center justify-center rounded text-muted-foreground hover:bg-background/60',
          danger && 'hover:text-destructive',
        )}
      >
        {children}
      </button>
    </Tooltip>
  )
}

/** What a dragged row looks like under the pointer. */
export function DragPreview({
  text,
  header,
  label,
}: {
  text: string
  header: boolean
  /** The name of the set of the rule library the rule uses. */
  label?: string | undefined
}) {
  if (header) {
    return (
      <div className="flex h-9 items-center gap-2 rounded-md bg-muted px-3 text-[13px] font-semibold shadow-popover">
        <GripVerticalIcon className="size-3.5 text-muted-foreground" />
        {headerTitle(text)}
      </div>
    )
  }
  const parts = splitRule(text)
  return (
    <div className="flex h-9 items-center gap-2 rounded-md bg-card px-3 text-sm shadow-popover">
      <GripVerticalIcon className="size-3.5 text-muted-foreground" />
      <RuleKind type={parts.type} />
      <span className={cn('min-w-0 flex-1 truncate', !label && 'font-mono text-[12.5px]')}>
        {parts.type === 'MATCH' ? '其余所有连接' : (label ?? parts.payload)}
      </span>
      <span className="text-xs text-muted-foreground">{parts.target}</span>
    </div>
  )
}
