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
import { CommitInput } from '@/components/ui/commit-input'
import { Switch } from '@/components/ui/menu'
import { Spinner } from '@/components/ui/misc'
import { SortableList, uniqueIds, useRow } from '@/components/ui/sortable'
import type { GroupMembers, SourceState } from '@/lib/types'
import { cn } from '@/lib/utils'
import { keyedItems, move, namedItems, setValue, str } from '@/lib/yaml'
import { useDoc, useEditor, useOutboundNames } from '@/store/editor'

import { Section, SwitchRow } from './fields'
import { adapterName } from './members'
import {
  addToList,
  editGroup,
  listAt,
  memberCount,
  memberKinds,
  onlyFallback,
  removeFromList,
  setIncludeAll,
  waitingFor,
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
  provider: '节点来源需通过来源列表添加',
  self: '不能引用自身',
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
  const { row, grip, dragging } = useRow(id)
  const bad = kind === 'provider' || kind === 'self' || kind === 'missing'
  return (
    <li
      {...row}
      className={cn(
        'group/member flex min-h-9 items-center gap-2 border-b bg-card pr-1.5 pl-1 text-sm last:border-b-0',
        dragging && 'relative z-10 shadow-md',
      )}
    >
      <button
        type="button"
        {...grip}
        aria-label={`调整「${name}」的顺序`}
        className="flex h-7 w-5 shrink-0 cursor-grab touch-none items-center justify-center rounded text-muted-foreground/50 outline-none hover:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring/40 active:cursor-grabbing"
      >
        <GripVerticalIcon className="size-3.5" />
      </button>
      <KindIcon kind={kind} />
      <span className={cn('min-w-0 flex-1 truncate', bad && 'text-destructive')}>{name}</span>
      {kind === 'provider' ? (
        <Button variant="ghost" size="xs" className="text-destructive" onClick={onMoveToUse}>
          关联来源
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
  const ids = useMemo(() => uniqueIds(group.proxies), [group.proxies])

  const onMove = (from: number, to: number) =>
    editGroup(group, `调整「${group.name}」的成员顺序`, (_doc, node) => {
      const seq = listAt(node, 'proxies')
      if (seq) move(seq.items, from, to)
    })

  const moveToUse = (name: string, i: number) =>
    editGroup(group, `「${group.name}」关联来源 ${name}`, (doc, node) => {
      removeFromList(node, 'proxies', i)
      if (!group.use.includes(name)) addToList(doc, node, 'use', name)
    })

  return (
    <div className="grid gap-2.5">
      <div className="flex items-start justify-between gap-3">
        <div className="self-center text-sm font-semibold">手动成员</div>
        <OutboundPicker
          onSelectMany={(names) =>
            editGroup(group, `向「${group.name}」添加 ${names.length} 个成员`, (doc, node) => {
              for (const name of names) addToList(doc, node, 'proxies', name)
            })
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
        <SortableList ids={ids} onMove={onMove}>
          <ul className="overflow-hidden rounded-lg border">
            {group.proxies.map((name, i) => (
              <MemberRow
                key={ids[i]}
                id={ids[i]!}
                name={name}
                kind={kindOf(name, group.name)}
                onMoveToUse={() => moveToUse(name, i)}
                onRemove={() =>
                  editGroup(group, `「${group.name}」移除成员 ${name}`, (_doc, node) =>
                    removeFromList(node, 'proxies', i),
                  )
                }
              />
            ))}
          </ul>
        </SortableList>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// include-all

function toggleIncludeAll(group: GroupView, which: 'proxies' | 'providers', on: boolean) {
  const what = which === 'proxies' ? '包含全部节点' : '包含全部订阅和节点'
  editGroup(group, `${on ? '打开' : '关闭'}「${group.name}」的${what}`, (doc, node) =>
    setIncludeAll(doc, node, which, on),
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
  const all = group.allProviders
  const missing = group.use.filter((u) => !providers.includes(u))

  const toggle = (name: string, on: boolean) =>
    editGroup(group, `「${group.name}」${on ? '使用' : '不再使用'} ${name}`, (doc, node) => {
      const i = group.use.indexOf(name)
      if (on && i < 0) addToList(doc, node, 'use', name)
      if (!on && i >= 0) removeFromList(node, 'use', i)
    })

  return (
    <div className="grid gap-2.5">
      <SwitchRow
        label="自动包含全部来源"
        control={
          <Switch
            checked={all}
            aria-label="包含全部订阅和节点"
            onCheckedChange={(on) => toggleIncludeAll(group, 'providers', on)}
          />
        }
      />
      {providers.length === 0 && missing.length === 0 ? (
        <p className="text-xs text-muted-foreground">请先在「节点」页添加来源。</p>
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
  const set = (key: string, label: string) => (text: string) =>
    editGroup(group, `修改「${group.name}」的${label}`, (doc, node) =>
      setValue(doc, node, key, text),
    )
  const setFilter = set('filter', '节点筛选')
  const setExcluded = set('exclude-filter', '排除筛选')
  const setTypes = set('exclude-type', '排除协议')
  const excluded = useMemo(() => group.excludeType.split('|').filter(Boolean), [group.excludeType])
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
    const rest = excluded.filter((x) => x.toLowerCase() !== t.toLowerCase())
    setTypes((rest.length < excluded.length ? rest : [...excluded, t]).join('|'))
  }

  return (
    <div className="grid gap-5">
      <div className="grid gap-1.5">
        <label htmlFor="group-filter" className="text-[13px] font-medium">
          包含名称（正则表达式）
        </label>
        <CommitInput
          id="group-filter"
          mono
          value={group.filter}
          placeholder="例如 (?i)港|hk|hong kong"
          onDraft={(filter) => onDraft({ filter })}
          onCommit={setFilter}
        />
        <RegionChips value={group.filter} onChange={setFilter} />
        <p className="text-xs leading-relaxed text-muted-foreground">
          仅适用于自动添加的节点。多个表达式用 ` 分隔。
        </p>
      </div>
      <div className="grid gap-1.5">
        <label htmlFor="group-exclude" className="text-[13px] font-medium">
          排除名称（正则表达式）
        </label>
        <CommitInput
          id="group-exclude"
          mono
          value={group.excludeFilter}
          placeholder="例如 (?i)剩余|到期|官网"
          onDraft={(excludeFilter) => onDraft({ excludeFilter })}
          onCommit={setExcluded}
        />
        <RegionChips exclude value={group.excludeFilter} onChange={setExcluded} />
        <p className="text-xs leading-relaxed text-muted-foreground">
          适用于所有成员，包括手动添加的节点。
        </p>
      </div>
      <div className="grid gap-2">
        <span className="text-[13px] font-medium">排除协议</span>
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
          <p className="text-xs text-muted-foreground">节点加载后可按协议筛选。</p>
        )}
        <p className="text-xs leading-relaxed text-muted-foreground">
          选中的协议将从所有成员中排除。
        </p>
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// What the group ends up with

const PREVIEW = 12

function hasSources(group: GroupView): boolean {
  return group.proxies.length > 0 || group.use.length > 0 || group.allProxies || group.allProviders
}

function Effective({
  group,
  list,
  error,
  stale,
}: {
  group: GroupView
  list: GroupMembers | null
  /** Why the browser cannot work the list out itself. */
  error: string | null
  /** The draft has changed since the server looked at it. */
  stale: boolean
}) {
  const [expanded, setExpanded] = useState(false)
  const doc = useDoc()
  const { proxies: known } = useOutboundNames()
  const kindOf = useMemo(() => memberKinds(doc, known), [doc, known])
  const states = useEditor((s) => s.inspection?.providers)
  const { downloading = [], unseen = [] } = useMemo(
    () => waitingFor(doc, list?.pending, states),
    [doc, list, states],
  )

  if (!hasSources(group)) {
    return (
      <p className="text-[13px] leading-relaxed text-muted-foreground">
        暂无成员。请添加成员或选择节点来源。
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
      {downloading.length > 0 && (
        <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
          <Spinner className="size-3" />
          {downloading.join('、')} 正在下载，成员列表尚未完整
        </span>
      )}
      {unseen.length > 0 && (
        <p className="text-xs leading-relaxed text-muted-foreground">
          {unseen.join('、')} 的节点尚未加载，实际成员以客户端为准。
        </p>
      )}
      {list.through && list.through.length > 0 && (
        <p className="text-xs leading-relaxed text-muted-foreground">
          {list.through.slice(0, 3).join('、')}
          {list.through.length > 3 ? ` 等 ${list.through.length} 个节点` : ''}
          通过当前策略组连接，为避免循环引用已自动排除。
        </p>
      )}
      {fallback ? (
        <p className="text-[13px] leading-relaxed text-muted-foreground">
          {group.emptyFallback
            ? `无可用成员，使用备用出口「${group.emptyFallback}」。`
            : '无可用成员，默认直连，可在「备用出口」中更改。'}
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
              {expanded ? '收起' : `展开其余 ${members.length - PREVIEW} 个`}
            </button>
          )}
        </div>
      )}
      {error && stale && (
        <p className="text-xs text-muted-foreground">{error}，当前显示上次保存的结果。</p>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------

export function MembersSection({
  group,
  list,
  error,
  stale,
  typing,
  onDraft,
}: Parameters<typeof Effective>[0] & {
  /** A filter is being typed. */
  typing: boolean
  onDraft: (d: FilterDrafts) => void
}) {
  const doc = useDoc()
  // Only configs pasted with nodes in `proxies` itself have any.
  const loose = namedItems(doc, 'proxies').length > 0
  const count = list && hasSources(group) ? memberCount(group, list.members) : null

  const filters = (
    <Section
      title="成员筛选"
      aside={
        typing &&
        count !== null && (
          <span className="text-xs text-muted-foreground tabular-nums">匹配 {count} 个</span>
        )
      }
    >
      <Filters group={group} onDraft={onDraft} />
    </Section>
  )
  const automatic = group.allProxies || group.allProviders || group.use.length > 0
  return (
    <>
      <Section
        title={typing ? '成员预览' : '生效成员'}
        className="border-t-0 pt-0"
        aside={
          count !== null && (
            <span className="text-xs text-muted-foreground tabular-nums">{count} 个成员</span>
          )
        }
      >
        <Effective group={group} list={list} error={error} stale={stale} />
      </Section>
      {automatic && filters}
      <section className="grid gap-5 border-t py-5">
        <ExplicitMembers group={group} />
        {(loose || (group.allProxies && !group.allProviders)) && (
          <SwitchRow
            label="包含全部节点"
            hint="按名称排序的内联节点，同样适用筛选条件。"
            control={
              <Switch
                checked={group.allProxies}
                aria-label="包含全部节点"
                onCheckedChange={(on) => toggleIncludeAll(group, 'proxies', on)}
              />
            }
          />
        )}
        <Providers group={group} />
      </section>
      {!automatic && filters}
    </>
  )
}
