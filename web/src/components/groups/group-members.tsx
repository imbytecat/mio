import {
  closestCenter,
  DndContext,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import { restrictToParentElement, restrictToVerticalAxis } from '@dnd-kit/modifiers'
import { SortableContext, useSortable, verticalListSortingStrategy } from '@dnd-kit/sortable'
import { CSS as DndCSS } from '@dnd-kit/utilities'
import {
  GripVerticalIcon,
  PlusIcon,
  ServerIcon,
  ShieldIcon,
  WaypointsIcon,
  XIcon,
} from 'lucide-react'
import { useMemo, useState } from 'react'

import { OutboundPicker } from '@/components/outbound-picker'
import { RegionChips } from '@/components/region-chips'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/menu'
import { Spinner } from '@/components/ui/misc'
import type { GroupMembers, SourceState } from '@/lib/types'
import { cn } from '@/lib/utils'
import { keyedItems, move, namedItems, setValue, str } from '@/lib/yaml'
import { useDoc, useEditor, useOutboundNames } from '@/store/editor'

import { CommitInput, Section, SwitchRow } from './fields'
import { adapterName, type Members } from './members'
import {
  addToList,
  editGroup,
  listAt,
  memberKinds,
  onlyFallback,
  realPending,
  removeFromList,
  setIncludeAll,
  type GroupView,
  type MemberKind,
} from './model'

function KindIcon({ kind }: { kind: MemberKind }) {
  const cls = 'size-3.5 shrink-0 text-muted-foreground'
  if (kind === 'group') return <WaypointsIcon className={cls} />
  if (kind === 'builtin') return <ShieldIcon className={cls} />
  return <ServerIcon className={cls} />
}

const KIND_NOTE: Record<MemberKind, string> = {
  group: '策略组',
  proxy: '节点',
  builtin: '内置',
  provider: '是订阅或节点组，应在「订阅和节点」里勾选',
  self: '不能包含自己',
  missing: '不存在',
}

// ---------------------------------------------------------------------------
// Members listed by hand

function MemberRow({
  id,
  name,
  kind,
  onRemove,
  onMoveToUse,
}: {
  id: string
  name: string
  kind: MemberKind
  onRemove: () => void
  onMoveToUse: () => void
}) {
  const s = useSortable({ id, animateLayoutChanges: () => false })
  const bad = kind === 'provider' || kind === 'self' || kind === 'missing'
  return (
    <li
      ref={s.setNodeRef}
      style={{ transform: DndCSS.Translate.toString(s.transform), transition: s.transition }}
      className={cn(
        'group/member flex min-h-9 items-center gap-2 border-b bg-card pr-1.5 pl-1 text-sm last:border-b-0',
        s.isDragging && 'relative z-10 shadow-md',
      )}
    >
      <button
        type="button"
        ref={s.setActivatorNodeRef}
        {...s.attributes}
        {...s.listeners}
        tabIndex={-1}
        aria-label="拖动排序"
        className="flex h-7 w-5 shrink-0 cursor-grab touch-none items-center justify-center text-muted-foreground/50 hover:text-muted-foreground active:cursor-grabbing"
      >
        <GripVerticalIcon className="size-3.5" />
      </button>
      <KindIcon kind={kind} />
      <span className={cn('min-w-0 flex-1 truncate', bad && 'text-destructive')}>{name}</span>
      {kind === 'provider' ? (
        <Button variant="ghost" size="xs" className="text-destructive" onClick={onMoveToUse}>
          改为勾选
        </Button>
      ) : (
        <span
          className={cn('shrink-0 text-xs', bad ? 'text-destructive' : 'text-muted-foreground')}
        >
          {KIND_NOTE[kind]}
        </span>
      )}
      <button
        type="button"
        onClick={onRemove}
        aria-label={`移除 ${name}`}
        className="flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
      >
        <XIcon className="size-3.5" />
      </button>
    </li>
  )
}

function ExplicitMembers({ group }: { group: GroupView }) {
  const doc = useDoc()
  const { proxies: known } = useOutboundNames()
  const kindOf = useMemo(() => memberKinds(doc, known), [doc, known])
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }))
  const ref = { index: group.index, name: group.name }
  // Stable across moves, so rows keep their identity when the list is reordered.
  const ids = useMemo(() => {
    const seen = new Map<string, number>()
    return group.proxies.map((p) => {
      const n = (seen.get(p) ?? 0) + 1
      seen.set(p, n)
      return `${p}\u0000${n}`
    })
  }, [group.proxies])

  const onDragEnd = (e: DragEndEvent) => {
    if (!e.over || e.active.id === e.over.id) return
    const from = ids.indexOf(String(e.active.id))
    const to = ids.indexOf(String(e.over.id))
    if (from < 0 || to < 0) return
    editGroup(ref, `调整「${group.name}」的成员顺序`, (_doc, node) => {
      const seq = listAt(node, 'proxies')
      if (seq) move(seq.items, from, to)
    })
  }

  const moveToUse = (name: string, i: number) =>
    editGroup(ref, `「${group.name}」改为勾选 ${name}`, (doc, node) => {
      removeFromList(node, 'proxies', i)
      if (!group.use.includes(name)) addToList(doc, node, 'use', name)
    })

  return (
    <div className="grid gap-2.5">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="text-[13px] font-medium">手动添加</div>
          <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">
            节点、其他策略组或内置出口，排在最前面，可以拖动调整顺序。
          </p>
        </div>
        <OutboundPicker
          value=""
          onChange={(name) =>
            editGroup(ref, `「${group.name}」添加成员 ${name}`, (doc, node) =>
              addToList(doc, node, 'proxies', name),
            )
          }
          exclude={[group.name, ...group.proxies]}
          align="end"
          trigger={
            <Button size="sm" variant="outline">
              <PlusIcon />
              添加
            </Button>
          }
        />
      </div>
      {group.proxies.length > 0 && (
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          modifiers={[restrictToVerticalAxis, restrictToParentElement]}
          onDragEnd={onDragEnd}
        >
          <SortableContext items={ids} strategy={verticalListSortingStrategy}>
            <ul className="overflow-hidden rounded-lg border">
              {group.proxies.map((name, i) => (
                <MemberRow
                  key={ids[i]}
                  id={ids[i]!}
                  name={name}
                  kind={kindOf(name, group.name)}
                  onMoveToUse={() => moveToUse(name, i)}
                  onRemove={() =>
                    editGroup(ref, `「${group.name}」移除成员 ${name}`, (_doc, node) =>
                      removeFromList(node, 'proxies', i),
                    )
                  }
                />
              ))}
            </ul>
          </SortableContext>
        </DndContext>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// include-all

function toggleIncludeAll(group: GroupView, which: 'proxies' | 'providers', on: boolean) {
  const what = which === 'proxies' ? '包含全部节点' : '包含全部订阅和节点'
  editGroup(
    { index: group.index, name: group.name },
    `${on ? '打开' : '关闭'}「${group.name}」的${what}`,
    (doc, node) => setIncludeAll(doc, node, which, on),
  )
}

// ---------------------------------------------------------------------------
// Subscriptions

function providerNote(state: SourceState | undefined): { text: string; tone?: string } {
  if (!state) return { text: '' }
  switch (state.status) {
    case 'ok':
    case 'local':
      return { text: `${state.count} 个节点` }
    case 'stale':
      return { text: `${state.count} 个节点 · 更新失败`, tone: 'text-warning' }
    case 'pending':
      return { text: '下载中…' }
    case 'error':
      return { text: '无法读取', tone: 'text-destructive' }
  }
}

function Providers({ group }: { group: GroupView }) {
  const doc = useDoc()
  const states = useEditor((s) => s.inspection?.providers)
  const providers = useMemo(() => keyedItems(doc, 'proxy-providers').map((p) => p.name), [doc])
  const all = group.includeAll || group.includeAllProviders
  const missing = group.use.filter((u) => !providers.includes(u))
  const ref = { index: group.index, name: group.name }

  const toggle = (name: string, on: boolean) =>
    editGroup(ref, `「${group.name}」${on ? '使用' : '不再使用'} ${name}`, (doc, node) => {
      const i = group.use.indexOf(name)
      if (on && i < 0) addToList(doc, node, 'use', name)
      if (!on && i >= 0) removeFromList(node, 'use', i)
    })

  return (
    <div className="grid gap-2.5">
      <SwitchRow
        label="订阅和节点"
        hint={
          all
            ? '包含这份配置选用的全部订阅和节点，以后新选用的也会自动包含。'
            : '这份配置选用的订阅和自己的节点。打开右边的开关就包含全部。'
        }
        control={
          <Switch
            checked={all}
            aria-label="包含全部订阅和节点"
            onCheckedChange={(on) => toggleIncludeAll(group, 'providers', on)}
          />
        }
      />
      {providers.length === 0 && missing.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          这份配置还没有选用节点库里的订阅或节点，可以在「节点」页勾选。
        </p>
      ) : (
        <ul className="grid overflow-hidden rounded-lg border">
          {providers.map((name) => {
            const on = all || group.use.includes(name)
            const note = providerNote(states?.[name])
            return (
              <li key={name} className="border-b last:border-b-0">
                <label
                  className={cn(
                    'flex min-h-9 items-center gap-3 px-3 py-1.5 text-sm',
                    all ? 'cursor-default' : 'cursor-pointer hover:bg-muted/50',
                  )}
                >
                  <Switch checked={on} disabled={all} onCheckedChange={(v) => toggle(name, v)} />
                  <span className={cn('min-w-0 flex-1 truncate', all && 'text-muted-foreground')}>
                    {name}
                  </span>
                  <span
                    className={cn(
                      'flex shrink-0 items-center gap-1 text-xs text-muted-foreground',
                      note.tone,
                    )}
                  >
                    {states?.[name]?.status === 'pending' && <Spinner className="size-3" />}
                    {note.text}
                  </span>
                </label>
              </li>
            )
          })}
          {missing.map((name) => (
            <li
              key={`missing:${name}`}
              className="flex min-h-9 items-center gap-3 border-b px-3 py-1.5 text-sm last:border-b-0"
            >
              <span className="min-w-0 flex-1 truncate text-destructive">{name}</span>
              <span className="text-xs text-destructive">不存在</span>
              <Button variant="ghost" size="xs" onClick={() => toggle(name, false)}>
                移除
              </Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Filters

export interface FilterDrafts {
  filter?: string | null
  excludeFilter?: string | null
}

function Filters({ group, onDraft }: { group: GroupView; onDraft: (d: FilterDrafts) => void }) {
  const doc = useDoc()
  const nodes = useEditor((s) => s.inspection?.nodes)
  const ref = { index: group.index, name: group.name }
  const set = (key: string, label: string) => (v: string) =>
    editGroup(ref, `修改「${group.name}」的${label}`, (doc, node) =>
      setValue(doc, node, key, v.trim() || undefined),
    )
  const excluded = useMemo(
    () => (group.excludeType ? group.excludeType.split('|').filter(Boolean) : []),
    [group.excludeType],
  )
  // Protocols of the nodes in proxies and subscriptions, plus whatever is excluded already.
  const protocols = useMemo(() => {
    const names = new Map<string, string>()
    const add = (t: string) => {
      if (t && !names.has(t.toLowerCase())) names.set(t.toLowerCase(), t)
    }
    for (const p of namedItems(doc, 'proxies')) add(adapterName(str(p.node.get('type'))))
    for (const n of nodes ?? []) if (n.source) add(adapterName(n.type))
    for (const t of excluded) add(t)
    return [...names.values()].sort((a, b) => a.localeCompare(b))
  }, [doc, nodes, excluded])
  const isExcluded = (t: string) => excluded.some((x) => x.toLowerCase() === t.toLowerCase())

  const toggleType = (t: string) => {
    const next = isExcluded(t)
      ? excluded.filter((x) => x.toLowerCase() !== t.toLowerCase())
      : [...excluded, t]
    editGroup(ref, `修改「${group.name}」排除的协议`, (doc, node) =>
      setValue(doc, node, 'exclude-type', next.join('|') || undefined),
    )
  }

  return (
    <div className="grid gap-5">
      <div className="grid gap-1.5">
        <label htmlFor="group-filter" className="text-[13px] font-medium">
          只保留名称匹配的节点
        </label>
        <CommitInput
          id="group-filter"
          mono
          value={group.filter}
          placeholder="例如 (?i)港|hk|hong kong"
          onDraft={(v) => onDraft({ filter: v })}
          onCommit={set('filter', '节点筛选')}
        />
        <RegionChips value={group.filter} onChange={set('filter', '节点筛选')} />
        <p className="text-xs leading-relaxed text-muted-foreground">
          正则表达式，作用于勾选的订阅和节点、「包含全部节点」，手动添加的不受影响。点地区自动填写；多个表达式用
          ` 分隔，满足任意一个即可，成员按表达式的顺序排列。
        </p>
      </div>
      <div className="grid gap-1.5">
        <label htmlFor="group-exclude" className="text-[13px] font-medium">
          去掉名称匹配的成员
        </label>
        <CommitInput
          id="group-exclude"
          mono
          value={group.excludeFilter}
          placeholder="例如 (?i)剩余|到期|官网"
          onDraft={(v) => onDraft({ excludeFilter: v })}
          onCommit={set('exclude-filter', '排除筛选')}
        />
        <RegionChips
          exclude
          value={group.excludeFilter}
          onChange={set('exclude-filter', '排除筛选')}
        />
        <p className="text-xs leading-relaxed text-muted-foreground">
          对所有成员生效，包括手动添加的。
        </p>
      </div>
      <div className="grid gap-2">
        <span className="text-[13px] font-medium">去掉这些协议</span>
        {protocols.length > 0 ? (
          <div className="flex flex-wrap gap-1.5">
            {protocols.map((t) => {
              const on = isExcluded(t)
              return (
                <button
                  key={t}
                  type="button"
                  aria-pressed={on}
                  onClick={() => toggleType(t)}
                  className={cn(
                    'h-6 rounded-md px-2 text-xs transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/40',
                    on
                      ? 'tone tone-red line-through'
                      : 'text-muted-foreground ring-1 ring-border ring-inset hover:bg-muted hover:text-foreground',
                  )}
                >
                  {t}
                </button>
              )
            })}
          </div>
        ) : (
          <p className="text-xs text-muted-foreground">节点加载后可以在这里按协议排除。</p>
        )}
        <p className="text-xs leading-relaxed text-muted-foreground">
          对所有成员生效。点一下排除，再点一下恢复。
        </p>
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// What the group ends up with

const PREVIEW = 48

function hasSources(group: GroupView): boolean {
  return (
    group.proxies.length > 0 ||
    group.use.length > 0 ||
    group.includeAll ||
    group.includeAllProxies ||
    group.includeAllProviders
  )
}

/** How many members the client shows, not counting the empty-fallback stand-in. */
export function memberCount(group: GroupView, members: string[]): number {
  return hasSources(group) && !onlyFallback(group, members) ? members.length : 0
}

/** The list to show: Mihomo's own result when it is current, the browser preview otherwise. */
export function shownMembers(
  result: Members | { error: string },
  server: GroupMembers | undefined,
  preferLocal: boolean,
): GroupMembers | null {
  if ('error' in result) return server ?? null
  if (!preferLocal && server) return server
  return result
}

function Effective({
  group,
  list,
  error,
  stale,
  typing,
}: {
  group: GroupView
  list: GroupMembers | null
  /** Why the browser cannot work the list out itself. */
  error: string | null
  /** The list is the last saved result while the draft has changed. */
  stale: boolean
  typing: boolean
}) {
  const [expanded, setExpanded] = useState(false)
  const doc = useDoc()
  const { proxies: known } = useOutboundNames()
  const kindOf = useMemo(() => memberKinds(doc, known), [doc, known])
  const states = useEditor((s) => s.inspection?.providers)
  const pending = useMemo(() => realPending(doc, list?.pending), [doc, list])
  // Downloads finish; files on the device and broken subscriptions stay unknown here.
  const downloading = pending.filter((p) => (states?.[p]?.status ?? 'pending') === 'pending')
  const unseen = pending.filter((p) => !downloading.includes(p))

  if (!hasSources(group)) {
    return (
      <p className="text-[13px] leading-relaxed text-muted-foreground">
        还没有成员。手动添加，或者勾选订阅和节点。
      </p>
    )
  }
  if (!list) {
    return <p className="text-[13px] text-muted-foreground">{error ?? '正在计算…'}</p>
  }

  const members = list.members
  const fallback = onlyFallback(group, members)
  const shown = expanded ? members : members.slice(0, PREVIEW)

  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
        <span className="text-[13px] font-medium tabular">
          {fallback ? '没有成员' : `${members.length} 个成员`}
          {typing && <span className="ml-2 text-xs font-normal text-muted-foreground">预览</span>}
        </span>
        {downloading.length > 0 && (
          <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <Spinner className="size-3" />
            {downloading.join('、')} 还在下载，成员会更多
          </span>
        )}
      </div>
      {unseen.length > 0 && (
        <p className="text-xs leading-relaxed text-muted-foreground">
          {unseen.join('、')} 的节点在这里看不到，客户端里的成员会更多。
        </p>
      )}
      {list.through && list.through.length > 0 && (
        <p className="text-xs leading-relaxed text-muted-foreground">
          {list.through.slice(0, 3).join('、')}
          {list.through.length > 3 ? ` 等 ${list.through.length} 个节点` : ''}
          经这个组连接，没有放进来，免得选中后绕回自己。
        </p>
      )}
      {fallback ? (
        <p className="text-[13px] leading-relaxed text-muted-foreground">
          {group.emptyFallback
            ? `没有成员时，连接交给 ${group.emptyFallback}。`
            : '没有成员时，连接交给 COMPATIBLE，相当于直连。可以在「高级」里换成别的出口。'}
        </p>
      ) : (
        <div className="flex flex-wrap gap-1.5">
          {shown.map((m, i) => (
            <span
              key={`${i}:${m}`}
              title={m}
              className="inline-flex h-6 max-w-60 items-center gap-1 rounded-md bg-muted/70 px-2 text-xs"
            >
              {kindOf(m, '') === 'group' && (
                <WaypointsIcon className="size-3 shrink-0 text-muted-foreground" />
              )}
              <span className="truncate">{m}</span>
            </span>
          ))}
          {members.length > PREVIEW && (
            <button
              type="button"
              className="h-6 px-1.5 text-xs text-muted-foreground hover:text-foreground"
              onClick={() => setExpanded((e) => !e)}
            >
              {expanded ? '收起' : `还有 ${members.length - PREVIEW} 个`}
            </button>
          )}
        </div>
      )}
      {error && stale && (
        <p className="text-xs text-muted-foreground">{error}，这里显示的是上次保存的结果。</p>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------

export function MembersSection({
  group,
  result,
  server,
  preferLocal,
  typing,
  onDraft,
}: {
  group: GroupView
  result: Members | { error: string }
  server: GroupMembers | undefined
  /** The draft differs from what the server inspected. */
  preferLocal: boolean
  /** A filter is being typed. */
  typing: boolean
  onDraft: (d: FilterDrafts) => void
}) {
  const doc = useDoc()
  // Only configs pasted with nodes in `proxies` itself have any.
  const loose = namedItems(doc, 'proxies').length > 0
  const list = shownMembers(result, server, preferLocal)
  const error = 'error' in result ? result.error : null
  const count = list && hasSources(group) ? memberCount(group, list.members) : null

  return (
    <>
      <Section
        title="成员"
        description="依次收集手动添加的成员，和勾选的订阅、自己的节点里的节点。"
      >
        <ExplicitMembers group={group} />
        {(loose || group.includeAllProxies) && (
          <SwitchRow
            label="包含全部节点"
            hint="proxies 里直接写的所有节点，按名称排序，会经过下面的筛选。"
            control={
              <Switch
                checked={group.includeAll || group.includeAllProxies}
                aria-label="包含全部节点"
                onCheckedChange={(on) => toggleIncludeAll(group, 'proxies', on)}
              />
            }
          />
        )}
        <Providers group={group} />
      </Section>
      <Section
        title="筛选"
        description="按名称或协议挑选成员，留空表示不筛选。"
        aside={
          count !== null && (
            <span className="text-xs text-muted-foreground tabular">
              {typing ? '预览：' : ''}
              {count} 个成员
            </span>
          )
        }
      >
        <Filters group={group} onDraft={onDraft} />
      </Section>
      <Section title="实际成员" description="客户端里看到的成员和顺序。">
        <Effective
          group={group}
          list={list}
          error={error}
          stale={error !== null && preferLocal}
          typing={typing}
        />
      </Section>
    </>
  )
}
