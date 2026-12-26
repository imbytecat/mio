import {
  ArrowDownToLineIcon,
  ArrowUpToLineIcon,
  BookMarkedIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CopyPlusIcon,
  EyeIcon,
  EyeOffIcon,
  FolderInputIcon,
  FolderPlusIcon,
  FolderXIcon,
  GripVerticalIcon,
  MessageSquareTextIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PinIcon,
  SquareCodeIcon,
  Trash2Icon,
  WorkflowIcon,
} from 'lucide-react'
import type { ReactNode, SyntheticEvent } from 'react'

import { OutboundPicker } from '@/components/outbound-picker'
import { ProblemMark } from '@/components/problems'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
  MenuShortcut,
  Tooltip,
} from '@/components/ui/menu'
import { Grip, type SortableRow } from '@/components/ui/sortable'
import {
  CATEGORY_TONE,
  NOT_FOR_MATCH,
  ruleType,
  splitRule,
  type RuleCategory,
  type RuleEntry,
  type RuleGroup,
  type RuleItem,
} from '@/lib/rules'
import type { Diagnostic, RuleSet, SourceState } from '@/lib/types'
import { cn, formatCount, modKey } from '@/lib/utils'

import { geoHint } from './condition'
import type { OutboundKind } from './model'

/** A small dot in the colour of a kind of rule. */
function dot(category: RuleCategory | undefined): string {
  return category ? `tone-dot ${CATEGORY_TONE[category]}` : 'tone-dot tone-gray'
}

/** The rule type as a coloured dot and its name: calm enough to repeat on every row. */
function RuleKind({ type, off, className }: { type: string; off?: boolean; className?: string }) {
  const t = ruleType(type)
  return (
    <span
      className={cn('flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground', className)}
      title={type}
    >
      <span
        className={cn(
          'size-1.5 shrink-0 rounded-full',
          off ? 'bg-muted-foreground/35' : dot(t?.category),
        )}
      />
      <span className="truncate">{t?.label ?? (type || '无法识别')}</span>
    </span>
  )
}

/** What can be done with the entries of the list, by their id. */
export interface RuleActions {
  select: (id: string) => void
  edit: (id: string) => void
  /** Edits the set of the rule library a rule uses, where it is. */
  editSet: (set: RuleSet) => void
  /** Shows the list of `sub-rules` a rule hands over to. */
  openList: (name: string) => void
  toggle: (id: string) => void
  duplicate: (id: string) => void
  reroute: (id: string, outbound: string) => void
  moveTop: (id: string) => void
  /** To the end, before the MATCH rule when there is one. */
  moveEnd: (id: string) => void
  /** Into a group, or out of the one it is in. */
  moveInto: (id: string, group: string | null) => void
  /** Puts a rule and those after it into a new group. */
  groupFrom: (id: string) => void
  /** Removes a rule, or a group: its rules stay unless they go with it. */
  remove: (id: string, rules?: boolean) => void
  fold: (id: string) => void
  /** Keeps the focus with the selected row, which what was picked in the menu may have changed. */
  menuClosed: (id: string, e: Event) => void
}

const OUTBOUND_STYLE: Record<OutboundKind, string> = {
  group: 'bg-secondary text-secondary-foreground ring-1 ring-border/70 ring-inset',
  proxy: 'text-foreground ring-1 ring-border ring-inset',
  direct: 'tone tone-green',
  reject: 'tone tone-red',
  pass: 'bg-muted text-muted-foreground',
  list: 'text-foreground ring-1 ring-border ring-inset',
  missing: 'text-destructive ring-1 ring-destructive/50 ring-inset',
}

/** Where a rule leads, in the look of what that is. */
export const outboundLook = (kind: OutboundKind, off: boolean) =>
  cn(
    'block max-w-24 truncate rounded-md px-2 py-0.5 text-xs font-medium sm:max-w-44',
    off ? 'text-muted-foreground ring-1 ring-border ring-inset' : OUTBOUND_STYLE[kind],
  )

function ruleSetLabel(
  state: SourceState | undefined,
): { text: string; tone: 'muted' | 'warn' | 'error' } | null {
  if (!state) return null
  const count = `${formatCount(state.count)} 条`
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
    case 'missing':
      return { text: '不存在', tone: 'error' }
  }
}

export function Note({ children }: { children: string }) {
  if (!children) return null
  return (
    <span className="text-xs text-muted-foreground">
      <MessageSquareTextIcon className="mr-1 inline size-3 align-[-2px] opacity-60" />
      {children}
    </span>
  )
}

export const Off = () => (
  <span className="shrink-0 rounded-full px-1.5 py-px text-[11px] text-muted-foreground ring-1 ring-border ring-inset">
    已停用
  </span>
)

/** What a row only shows on hover, or always where there is none. */
const ON_HOVER =
  'opacity-0 max-md:opacity-100 pointer-coarse:opacity-100 group-hover:opacity-100 focus-visible:opacity-100 data-[state=open]:opacity-100'

const stop = (e: SyntheticEvent) => e.stopPropagation()

/** From the list, Tab gets to what is in the selected row, and then out of the list. */
export const reach = (selected: boolean) => ({ tabIndex: selected ? 0 : -1 })

/** Rows are reached with the arrow keys, and moved with others. */
const LineGrip = ({ drag, label }: { drag: SortableRow; label?: string }) => (
  <Grip
    grip={drag.grip}
    {...(label && { label })}
    tabIndex={-1}
    onClick={stop}
    className={ON_HOVER}
  />
)

/** Where the drag handle would be, for the final MATCH, which stays last, and the group it is in. */
function Pin({ children = '默认规则总在最后' }: { children?: string }) {
  return (
    <Tooltip content={children}>
      <span
        className={cn(
          ON_HOVER,
          'flex h-7 w-5 shrink-0 items-center justify-center text-muted-foreground/50',
        )}
      >
        <PinIcon className="size-3.5" />
      </span>
    </Tooltip>
  )
}

/** The line down the rules of a group, from the arrow that folds it. */
function Indent() {
  return (
    <span aria-hidden className="-ml-1 flex w-6 shrink-0 justify-center self-stretch">
      <span className="w-px bg-border" />
    </span>
  )
}

interface LineProps {
  selected: boolean
  problems: Diagnostic[]
  drag: SortableRow
  actions: RuleActions
}

/** A click selects a row and two open it. Where there is only touch, one tap does something. */
const press = (actions: RuleActions, id: string, tap: (id: string) => void) => ({
  onClick: () => (window.matchMedia('(pointer: coarse)').matches ? tap(id) : actions.select(id)),
  onDoubleClick: () => actions.edit(id),
})

/**
 * What a rule says besides where it leads. On a phone, what it matches is on a line of its own,
 * with the rest below it.
 */
export function RuleBody({
  rule,
  off,
  unreachable,
  set,
  state,
}: {
  rule: RuleItem
  /** Turned off, or with its group. */
  off: boolean
  /** Below the MATCH, where no connection gets to. */
  unreachable: boolean
  /** The set of the rule library a RULE-SET rule uses. */
  set: RuleSet | undefined
  /** What the profile reads from that set. */
  state: SourceState | undefined
}) {
  const { raw, note, disabled } = rule
  const parts = splitRule(raw)
  const status = parts.type === 'RULE-SET' && !off ? ruleSetLabel(state ?? set?.state) : null
  const hint = geoHint(parts.type, parts.payload)
  return (
    <div className="flex min-w-0 flex-1 items-center gap-x-2 max-sm:flex-wrap max-sm:gap-x-1.5 max-sm:py-1.5">
      <span
        className={cn(
          'shrink-0 text-xs text-muted-foreground tabular-nums sm:w-8 sm:text-right',
          (off || unreachable) && 'line-through',
        )}
      >
        {rule.index + 1}
      </span>
      <RuleKind type={parts.type} off={off} className="sm:w-[5.5rem]" />
      <div
        className="flex min-w-0 flex-1 items-baseline max-sm:contents"
        title={set ? `${set.name}${set.note ? ` · ${set.note}` : ''}\n${raw}` : raw}
      >
        <span
          className={cn(
            'max-w-full shrink-0 truncate max-sm:order-first max-sm:line-clamp-2 max-sm:basis-full max-sm:whitespace-normal max-sm:wrap-anywhere',
            parts.type !== 'MATCH' && !set && 'font-mono text-[12.5px]',
            (off || unreachable) && 'text-muted-foreground',
            off && 'line-through decoration-muted-foreground/50',
          )}
        >
          {parts.type === 'MATCH' ? '其余所有连接' : set ? set.name : parts.payload}
        </span>
        <span className="min-w-0 space-x-2 truncate text-xs text-muted-foreground max-sm:flex-1 sm:ml-2">
          {hint && <span>{hint}</span>}
          {parts.params.length > 0 && <span className="font-mono">{parts.params.join(', ')}</span>}
          {status && (
            <span
              className={cn(
                status.tone === 'error' && 'text-destructive',
                status.tone === 'warn' && 'text-warning',
              )}
            >
              {status.text}
            </span>
          )}
          <Note>{note}</Note>
        </span>
      </div>
      {disabled && <Off />}
      {unreachable && !off && (
        <Tooltip content="位于 MATCH 之后，不参与匹配">
          <span className="tone tone-amber shrink-0 rounded-full px-1.5 py-px text-[11px]">
            未生效
          </span>
        </Tooltip>
      )}
    </div>
  )
}

export function RuleLine({
  rule,
  group,
  groups,
  indent,
  unreachable,
  pinned,
  selected,
  flash,
  problems,
  set,
  state,
  outboundKind,
  drag,
  actions,
}: LineProps & {
  rule: RuleItem
  /** The group it is in. */
  group: RuleGroup | null
  /** Those it can be moved to. */
  groups: RuleGroup[]
  /** Shown as part of a group, which it is about to become while dragged. */
  indent: boolean
  unreachable: boolean
  /** The final MATCH, which stays last. */
  pinned: boolean
  flash: boolean
  /** The set of the rule library a RULE-SET rule uses. */
  set: RuleSet | undefined
  /** What the profile reads from that set. */
  state: SourceState | undefined
  outboundKind: OutboundKind
}) {
  const { id } = rule
  const off = rule.disabled || Boolean(group?.disabled)
  const { type, outbound } = splitRule(rule.raw)
  // What hands over to a list is edited where the list is.
  const list = type === 'SUB-RULE' && outboundKind === 'list' ? outbound : null
  const button = {
    type: 'button' as const,
    ...reach(selected),
    className: cn(
      outboundLook(outboundKind, off),
      'transition-shadow hover:ring-2 hover:ring-ring/25 pointer-coarse:py-1.5',
    ),
  }
  return (
    <div
      {...drag.row}
      role="gridcell"
      data-row={id}
      {...press(actions, id, actions.edit)}
      className={cn(
        'group relative flex min-h-9 items-center gap-2 border-b border-border/50 pr-2 pl-1 text-sm',
        selected
          ? 'bg-accent before:absolute before:inset-y-1.5 before:left-0 before:w-0.5 before:rounded-full before:bg-brand'
          : 'bg-card hover:bg-accent/50',
        drag.dragging && 'opacity-40',
        flash && 'flash',
      )}
    >
      {pinned ? <Pin /> : <LineGrip drag={drag} />}
      {indent && <Indent />}
      <RuleBody rule={rule} off={off} unreachable={unreachable} set={set} state={state} />
      <ProblemMark problems={problems} />
      <span className="shrink-0" onClick={stop} onDoubleClick={stop}>
        {type === 'SUB-RULE' ? (
          <button
            {...button}
            title={list === null ? `子规则「${outbound}」不存在` : `查看子规则「${list}」`}
            onClick={() => (list === null ? actions.edit(id) : actions.openList(list))}
          >
            {outbound || '未设置'}
          </button>
        ) : (
          <OutboundPicker
            rule
            exclude={type === 'MATCH' ? NOT_FOR_MATCH : []}
            value={outbound}
            onChange={(to) => actions.reroute(id, to)}
            align="end"
            trigger={
              <button
                {...button}
                title={outboundKind === 'missing' ? `「${outbound}」不存在` : outbound}
              >
                {outbound || '未设置'}
              </button>
            }
          />
        )}
      </span>
      <RowMenu id={id} selected={selected} actions={actions}>
        <DropdownMenuItem onSelect={() => actions.edit(id)}>
          {type === 'SUB-RULE' ? <SquareCodeIcon /> : <PencilIcon />}
          {type === 'SUB-RULE' ? '在 YAML 中编辑' : '编辑'}
          <MenuShortcut>Enter</MenuShortcut>
        </DropdownMenuItem>
        {list !== null && (
          <DropdownMenuItem onSelect={() => actions.openList(list)}>
            <WorkflowIcon />
            <span className="truncate">查看子规则「{list}」</span>
          </DropdownMenuItem>
        )}
        {set && (
          <DropdownMenuItem onSelect={() => actions.editSet(set)}>
            <BookMarkedIcon />
            <span className="truncate">在规则库编辑「{set.name}」</span>
          </DropdownMenuItem>
        )}
        <Toggle entry={rule} name="规则" actions={actions} />
        {type !== 'MATCH' && (
          <>
            <DropdownMenuItem onSelect={() => actions.duplicate(id)}>
              <CopyPlusIcon />
              复制规则
              <MenuShortcut>{modKey} D</MenuShortcut>
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            {groups.length > 0 && (
              <DropdownMenuSub>
                <DropdownMenuSubTrigger>
                  <FolderInputIcon />
                  移到分组
                </DropdownMenuSubTrigger>
                <DropdownMenuSubContent onClick={stop}>
                  {groups.map((g) => (
                    <DropdownMenuItem
                      key={g.id}
                      disabled={g.id === group?.id}
                      onSelect={() => actions.moveInto(id, g.id)}
                    >
                      <span className="truncate">{g.name}</span>
                    </DropdownMenuItem>
                  ))}
                  {group && (
                    <>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem onSelect={() => actions.moveInto(id, null)}>
                        移出分组
                      </DropdownMenuItem>
                    </>
                  )}
                </DropdownMenuSubContent>
              </DropdownMenuSub>
            )}
            {rule !== group?.rules[0] && (
              <DropdownMenuItem onSelect={() => actions.groupFrom(id)}>
                <FolderPlusIcon />
                从此处新建分组
              </DropdownMenuItem>
            )}
          </>
        )}
        {type === 'MATCH' && group && (
          <DropdownMenuItem onSelect={() => actions.moveInto(id, null)}>
            <FolderInputIcon />
            移出分组
          </DropdownMenuItem>
        )}
        {!pinned && <Moves id={id} actions={actions} />}
        <DropdownMenuSeparator />
        <DropdownMenuItem destructive onSelect={() => actions.remove(id)}>
          <Trash2Icon />
          删除
          <MenuShortcut>Del</MenuShortcut>
        </DropdownMenuItem>
      </RowMenu>
    </div>
  )
}

function RowMenu({
  id,
  selected,
  actions,
  children,
}: {
  id: string
  selected: boolean
  actions: RuleActions
  children: ReactNode
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          {...reach(selected)}
          onClick={stop}
          onDoubleClick={stop}
          className={cn(
            ON_HOVER,
            'flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-accent',
          )}
          aria-label="更多操作"
        >
          <MoreHorizontalIcon className="size-4" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        onClick={stop}
        onDoubleClick={stop}
        onCloseAutoFocus={(e) => actions.menuClosed(id, e)}
        className="w-56"
      >
        {children}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function Toggle({
  entry,
  name,
  actions,
}: {
  entry: RuleEntry
  name: string
  actions: RuleActions
}) {
  return (
    <DropdownMenuItem onSelect={() => actions.toggle(entry.id)}>
      {entry.disabled ? <EyeIcon /> : <EyeOffIcon />}
      {entry.disabled ? '启用' : '停用'}
      {name}
      <MenuShortcut>{modKey} /</MenuShortcut>
    </DropdownMenuItem>
  )
}

function Moves({ id, actions }: { id: string; actions: RuleActions }) {
  return (
    <>
      <DropdownMenuItem onSelect={() => actions.moveTop(id)}>
        <ArrowUpToLineIcon />
        移至顶部
      </DropdownMenuItem>
      <DropdownMenuItem onSelect={() => actions.moveEnd(id)}>
        <ArrowDownToLineIcon />
        移至末尾（MATCH 之前）
      </DropdownMenuItem>
    </>
  )
}

export function GroupLine({
  group,
  folded,
  sticky,
  pinned,
  selected,
  problems,
  drag,
  actions,
  add,
}: LineProps & {
  group: RuleGroup
  folded: boolean
  sticky: boolean
  /** The one with the final MATCH, which stays last. */
  pinned: boolean
  /** Adds rules to it. */
  add?: ReactNode
}) {
  const { id, name, note, disabled, rules } = group
  const off = rules.filter((r) => r.disabled).length
  return (
    <div
      {...drag.row}
      role="gridcell"
      data-row={id}
      {...press(actions, id, actions.fold)}
      className={cn(
        'group flex min-h-9 items-center gap-1 border-b pr-2 pl-1',
        selected ? 'bg-accent' : 'bg-[color-mix(in_oklch,var(--muted)_65%,var(--card))]',
        sticky && 'shadow-sm',
        drag.dragging && 'opacity-40',
      )}
    >
      {pinned ? (
        <Pin>默认规则所在的分组总在最后</Pin>
      ) : (
        <LineGrip drag={drag} label="拖动整个分组" />
      )}
      <button
        type="button"
        {...reach(selected)}
        onClick={(e) => {
          stop(e)
          actions.fold(id)
        }}
        onDoubleClick={stop}
        className="flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-background/60"
        aria-label={folded ? '展开' : '收起'}
        aria-expanded={!folded}
      >
        {folded ? <ChevronRightIcon className="size-4" /> : <ChevronDownIcon className="size-4" />}
      </button>
      <div className="flex min-w-0 flex-1 items-baseline">
        <span
          className={cn(
            'max-w-full shrink-0 truncate text-[13px] font-semibold',
            disabled && 'text-muted-foreground line-through decoration-muted-foreground/50',
          )}
        >
          {name || '（无名称）'}
        </span>
        <span className="ml-2 shrink-0 text-xs text-muted-foreground tabular-nums">
          {formatCount(rules.length)} 条{off > 0 && !disabled ? `，${formatCount(off)} 条停用` : ''}
        </span>
        <span className="ml-2 min-w-0 truncate" title={note}>
          <Note>{note}</Note>
        </span>
      </div>
      {disabled && <Off />}
      <ProblemMark problems={problems} />
      <RowMenu id={id} selected={selected} actions={actions}>
        <DropdownMenuItem onSelect={() => actions.edit(id)}>
          <PencilIcon />
          编辑名称和备注
          <MenuShortcut>Enter</MenuShortcut>
        </DropdownMenuItem>
        <Toggle entry={group} name="整组" actions={actions} />
        <DropdownMenuSeparator />
        {!pinned && (
          <>
            <Moves id={id} actions={actions} />
            <DropdownMenuSeparator />
          </>
        )}
        <DropdownMenuItem onSelect={() => actions.remove(id)}>
          <FolderXIcon />
          {rules.length > 0 ? '取消分组，保留规则' : '删除分组'}
          <MenuShortcut>Del</MenuShortcut>
        </DropdownMenuItem>
        {rules.length > 0 && (
          <DropdownMenuItem destructive onSelect={() => actions.remove(id, true)}>
            <Trash2Icon />
            删除分组和 {formatCount(rules.length)} 条规则
          </DropdownMenuItem>
        )}
      </RowMenu>
      {add}
    </div>
  )
}

/** The room for rules in a group without any. */
export function EmptyLine({ drag }: { drag: SortableRow }) {
  return (
    <div
      {...drag.row}
      role="gridcell"
      className="flex min-h-9 items-center gap-2 border-b border-border/50 pr-2 pl-1 text-xs text-muted-foreground"
    >
      <span className="w-5 shrink-0" />
      <Indent />
      将规则拖到这里，或点击右上方的 + 添加
    </div>
  )
}

/** What a dragged row looks like under the pointer. */
export function DragPreview({
  entry,
  into,
  label,
}: {
  entry: RuleEntry
  /** The group it is in if it is dropped now. */
  into: RuleGroup | null
  /** The name of the set of the rule library the rule uses. */
  label?: string | undefined
}) {
  if (entry.kind === 'group') {
    return (
      <div className="flex h-9 items-center gap-2 rounded-md bg-muted px-3 text-[13px] font-semibold shadow-popover">
        <GripVerticalIcon className="size-3.5 text-muted-foreground" />
        <span className="truncate">{entry.name}</span>
        <span className="text-xs font-normal text-muted-foreground">
          {formatCount(entry.rules.length)} 条
        </span>
      </div>
    )
  }
  const parts = splitRule(entry.raw)
  return (
    <div
      className={cn(
        'flex h-9 items-center gap-2 rounded-md bg-card px-3 text-sm shadow-popover transition-[padding]',
        into && 'pl-10',
      )}
    >
      <GripVerticalIcon className="size-3.5 shrink-0 text-muted-foreground" />
      <RuleKind type={parts.type} />
      <span className={cn('min-w-0 flex-1 truncate', !label && 'font-mono text-[12.5px]')}>
        {label ?? parts.payload}
      </span>
      <span className="shrink-0 text-xs text-muted-foreground">
        {into ? `分组「${into.name}」` : '不分组'}
      </span>
    </div>
  )
}
