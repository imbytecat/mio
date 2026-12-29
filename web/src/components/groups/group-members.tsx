import {
  PlusIcon,
  PowerOffIcon,
  ServerIcon,
  ShieldIcon,
  WaypointsIcon,
  XIcon,
  type LucideIcon,
} from 'lucide-react'
import { useMemo, useState } from 'react'

import { useProviderNames } from '@/components/library/use-providers'
import { NameFilter, TypeFilter } from '@/components/node-filter'
import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { Segmented, type Option } from '@/components/ui/menu'
import { Spinner } from '@/components/ui/misc'
import { useRest } from '@/components/ui/rest'
import { Grip, SortableList, useRow, useRowIds } from '@/components/ui/sortable'
import { keyedItems } from '@/lib/config'
import type { GroupMembers } from '@/lib/types'
import { cn, quotedFew } from '@/lib/utils'
import { move, setValue } from '@/lib/yaml/values'
import { useDoc, useEditor, useOutboundNames } from '@/store/editor'

import { DrawnSources } from './drawn-sources'
import { Section, shows } from './fields'
import {
  addToList,
  drawOf,
  editGroup,
  listAt,
  memberCount,
  memberKinds,
  removeFromList,
  setSources,
  waitingFor,
  type Draw,
  type Filters,
  type GroupView,
  type MemberKind,
} from './model'

const KIND_ICON: Partial<Record<MemberKind, LucideIcon>> = {
  group: WaypointsIcon,
  builtin: ShieldIcon,
  off: PowerOffIcon,
}

const KIND_NOTE: Record<MemberKind, string> = {
  group: '策略组',
  proxy: '节点',
  builtin: '内置',
  provider: '节点来源',
  self: '不能包含自己',
  off: '已停用',
  unknown: '',
  missing: '不存在',
}

// ---------------------------------------------------------------------------
// Members listed by name

function MemberRow({
  id,
  shown,
  name,
  kind,
  skipped,
  onRemove,
  onDrawFrom,
}: {
  id: string
  /** What it is found by. */
  shown: ReturnType<typeof shows>
  name: string
  kind: MemberKind
  /** Why devices do not get it here, though nothing is wrong with it. */
  skipped: string | undefined
  onRemove: () => void
  /** Draws nodes from the source that was taken for a member. */
  onDrawFrom: () => void
}) {
  const { row, grip, dragging } = useRow(id)
  const bad = kind === 'provider' || kind === 'self' || kind === 'missing'
  const Icon = KIND_ICON[kind] ?? ServerIcon
  return (
    <li
      {...row}
      {...shown}
      className={cn(
        'flex min-h-9 items-center gap-2 border-b bg-card pr-1.5 pl-1 text-sm last:border-b-0',
        dragging && 'relative z-10 shadow-md',
      )}
    >
      <Grip grip={grip} label={`调整“${name}”的顺序`} />
      <Icon className="size-3.5 shrink-0 text-muted-foreground" />
      <span
        className={cn(
          'min-w-0 flex-1 truncate',
          bad ? 'text-destructive' : skipped && 'text-muted-foreground',
        )}
      >
        {name}
      </span>
      {kind === 'provider' ? (
        <Button variant="ghost" size="xs" className="text-destructive" onClick={onDrawFrom}>
          改为加入它的节点
        </Button>
      ) : (
        <span
          className={cn('shrink-0 text-xs', bad ? 'text-destructive' : 'text-muted-foreground')}
        >
          {skipped ?? KIND_NOTE[kind]}
        </span>
      )}
      <Button
        variant="ghost"
        size="icon-xs"
        className="text-muted-foreground"
        onClick={onRemove}
        aria-label={`移除“${name}”`}
      >
        <XIcon />
      </Button>
    </li>
  )
}

function ListedSection({ group, empty }: { group: GroupView; empty: (name: string) => boolean }) {
  const doc = useDoc()
  const outbounds = useOutboundNames()
  const kindOf = useMemo(() => memberKinds(doc, outbounds), [doc, outbounds])
  const nameOf = useProviderNames()
  const ids = useRowIds(group.proxies)

  const onMove = (from: number, to: number) =>
    editGroup(group, `调整“${group.name}”的成员顺序`, (doc, node) => {
      const list = listAt(doc, node, 'proxies')
      if (list) move(list.items, from, to)
    })
  const drawFrom = (source: string, i: number) =>
    editGroup(group, `“${group.name}”加入来源“${nameOf(source)}”`, (doc, node) => {
      removeFromList(doc, node, 'proxies', i)
      if (!group.use.includes(source)) addToList(doc, node, 'use', source)
    })

  return (
    <Section
      shown={shows(group, 'proxies')}
      title="固定成员"
      actions={
        <OutboundPicker
          onSelectMany={(names) =>
            editGroup(group, `向“${group.name}”添加 ${names.length} 个成员`, (doc, node) => {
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
      }
    >
      {group.proxies.length > 0 && (
        <SortableList ids={ids} onMove={onMove}>
          <ul className="overflow-hidden rounded-lg border">
            {group.proxies.map((name, i) => (
              <MemberRow
                key={ids[i]}
                id={ids[i]!}
                shown={shows(group, 'proxies', i)}
                name={name}
                kind={kindOf(name, group.name)}
                skipped={outbounds.off.get(name) ?? (empty(name) ? '没有成员，已跳过' : undefined)}
                onDrawFrom={() => drawFrom(name, i)}
                onRemove={() =>
                  editGroup(group, `“${group.name}”移除成员“${name}”`, (doc, node) =>
                    removeFromList(doc, node, 'proxies', i),
                  )
                }
              />
            ))}
          </ul>
        </SortableList>
      )}
    </Section>
  )
}

// ---------------------------------------------------------------------------
// Nodes drawn from sources

const DRAWS: Option<Draw>[] = [
  { value: 'none', label: '不加入' },
  { value: 'all', label: '全部来源' },
  { value: 'some', label: '指定来源' },
]

interface Filtering {
  /** What is wrong with the filters. */
  errors: Record<keyof Filters, string | undefined>
  /** Hears of what is typed in a filter, and of null when that is over. */
  onDraft: (key: keyof Filters, text: string | null) => void
}

function DrawnSection({ group, errors, onDraft }: Filtering & { group: GroupView }) {
  const doc = useDoc()
  const nodes = useEditor((s) => s.inspection?.nodes)
  const sources = useMemo(() => keyedItems(doc, 'proxy-providers').map((p) => p.key), [doc])
  // 指定来源 stays chosen while none is ticked.
  const [picking, setPicking] = useState(false)
  const excludes = group.excludeFilter !== '' || group.excludeType !== ''
  // It stays while there is work on it, also when that leaves nothing out.
  const [excluding, setExcluding] = useState(excludes)
  const saved = drawOf(group)
  const draw = saved === 'none' && picking ? 'some' : saved

  const choose = (next: Draw) => {
    setPicking(next === 'some')
    // Starts from those that all of them were.
    const from = next === 'all' ? 'all' : next === 'some' ? (group.all ? sources : group.use) : []
    if (next === 'some' && !group.all) return
    editGroup(group, `修改“${group.name}”的节点来源`, (doc, node) => setSources(doc, node, from))
  }
  const set = (key: string, label: string) => (text: string) =>
    editGroup(group, `修改“${group.name}”的${label}`, (doc, node) => setValue(doc, node, key, text))
  const drawn = group.all ? sources : group.use
  const types = useMemo(
    () => (nodes ?? []).filter((n) => drawn.includes(n.provider)).map((n) => n.type),
    [nodes, drawn],
  )
  return (
    <Section
      shown={shows(group, 'use')}
      title="自动加入节点"
      actions={
        <Segmented aria-label="自动加入节点" value={draw} onChange={choose} options={DRAWS} />
      }
    >
      {draw === 'all' && (
        <p className="text-xs text-muted-foreground">顺序与“节点”页相同，可以在那里调整。</p>
      )}
      {draw === 'some' && <DrawnSources group={group} onPick={() => setPicking(true)} />}
      {draw !== 'none' && (
        <>
          <div {...shows(group, 'filter')}>
            <NameFilter
              label="保留节点"
              hint="不选时保留全部"
              error={errors.filter}
              value={group.filter}
              onDraft={(text) => onDraft('filter', text)}
              onChange={set('filter', '保留条件')}
            />
          </div>
          {excluding || excludes ? (
            <>
              <div {...shows(group, 'exclude-filter')}>
                <NameFilter
                  exclude
                  label="排除节点"
                  error={errors['exclude-filter']}
                  value={group.excludeFilter}
                  onDraft={(text) => onDraft('exclude-filter', text)}
                  onChange={set('exclude-filter', '排除条件')}
                />
              </div>
              <div {...shows(group, 'exclude-type')}>
                <TypeFilter
                  value={group.excludeType}
                  onChange={set('exclude-type', '排除协议')}
                  types={types}
                />
              </div>
            </>
          ) : (
            <Button
              variant="ghost"
              size="sm"
              className="-ml-2.5 justify-self-start text-muted-foreground"
              onClick={() => setExcluding(true)}
            >
              <PlusIcon />
              排除节点
            </Button>
          )}
        </>
      )}
    </Section>
  )
}

// ---------------------------------------------------------------------------
// What the group ends up with

interface Result {
  list: GroupMembers | null
  /** A filter cannot be read, so the list is the one from before. */
  broken: boolean
}

function Members({ list, broken }: Result) {
  const doc = useDoc()
  const { groups } = useOutboundNames()
  const { shown, more } = useRest(list?.members.length ?? 0, 24, { unit: '个' })
  const states = useEditor((s) => s.inspection?.providers)
  const { downloading = [], unseen = [] } = useMemo(
    () => waitingFor(doc, list?.pending, states),
    [doc, list, states],
  )
  const nameOf = useProviderNames()

  if (!list)
    return (
      <p className="text-[13px] text-muted-foreground">
        {broken ? '修正筛选条件后显示成员。' : '正在计算…'}
      </p>
    )
  const members = list.members
  const through = list.through ?? []
  return (
    <div className={cn('grid grid-cols-1 gap-3 transition-opacity', broken && 'opacity-40')}>
      {memberCount(list) === 0 ? (
        <p className="text-[13px] leading-relaxed text-muted-foreground">
          {list.fallback
            ? `没有成员，使用备用出口“${members[0]}”。`
            : list.pending?.length
              ? '还没有成员。'
              : '没有成员，其他策略组会跳过它。'}
        </p>
      ) : (
        <div className="flex flex-wrap gap-1.5">
          {members.slice(0, shown).map((m, i) => (
            <span
              key={`${i}:${m}`}
              title={m}
              className="inline-flex h-6 max-w-60 items-center gap-1 rounded-md bg-muted/70 px-2 text-xs"
            >
              {groups.includes(m) && (
                <WaypointsIcon className="size-3 shrink-0 text-muted-foreground" />
              )}
              <span className="truncate">{m}</span>
            </span>
          ))}
          {more}
        </div>
      )}
      <div className="grid gap-1.5 text-xs leading-relaxed text-muted-foreground empty:hidden">
        {downloading.length > 0 && (
          <span className="flex items-center gap-1.5">
            <Spinner className="size-3" />
            {quotedFew(downloading.map(nameOf), '个来源')}正在下载，成员还不完整。
          </span>
        )}
        {unseen.length > 0 && (
          <p>{quotedFew(unseen.map(nameOf), '个来源')}的节点无法读取，没有列在这里。</p>
        )}
        {through.length > 0 && (
          <p>{quotedFew(through, '个节点')}经这个策略组连接，不能再作为它的成员。</p>
        )}
      </div>
    </div>
  )
}

/** Which outbounds a group has: those it lists, and nodes it draws from sources. */
export function MembersSections({
  group,
  empty,
  list,
  broken,
  ...filtering
}: Result &
  Filtering & {
    group: GroupView
    /** Whether a member is a group that has none itself. */
    empty: (name: string) => boolean
  }) {
  const count = list && !broken ? memberCount(list) : undefined
  return (
    <>
      <ListedSection group={group} empty={empty} />
      <DrawnSection group={group} {...filtering} />
      {!group.off && (
        <Section title="全部成员" count={count}>
          <Members list={list} broken={broken} />
        </Section>
      )}
    </>
  )
}
