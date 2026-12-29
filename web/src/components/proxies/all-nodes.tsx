import { useVirtualizer } from '@tanstack/react-virtual'
import {
  CheckIcon,
  CopyIcon,
  LibraryBigIcon,
  SquareCodeIcon,
  Trash2Icon,
  WaypointsIcon,
} from 'lucide-react'
import { useMemo, useRef, type ReactNode } from 'react'
import { toast } from 'sonner'
import { isMap } from 'yaml'

import { showInYaml } from '@/components/form/model'
import { addToList, editGroup, readGroups } from '@/components/groups/model'
import { dropNode, namesOf, placesOf, providersOf } from '@/components/library/model'
import { address, typeLabel } from '@/components/library/node'
import { offMark } from '@/components/library/source-status'
import { useProviders } from '@/components/library/use-providers'
import { SearchInput } from '@/components/ui/input'
import {
  DropdownMenuItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  MoreMenu,
  Select,
  SwitchItem,
  Tooltip,
} from '@/components/ui/menu'
import { Badge, Card, Mono, Off, SectionHeader, Spinner } from '@/components/ui/misc'
import { copyText } from '@/lib/clipboard'
import { isOff, namedItems, seqOf, switchedOff } from '@/lib/config'
import { downloading } from '@/lib/library'
import { partsOf } from '@/lib/patterns'
import type { Node, OffNode } from '@/lib/types'
import { cn, finds, formatCount } from '@/lib/utils'
import { docOf, type Doc } from '@/lib/yaml/doc'
import { str } from '@/lib/yaml/values'
import {
  change,
  diagnosticsAt,
  undoable,
  useDiagnostics,
  useDoc,
  useEditor,
  useLocked,
} from '@/store/editor'

import { patternOf, switchNode } from './use-source'

/** "all", "loose" or "p:<provider>"; the key of a provider can be anything. */
export type SourceFilter = string

export const ALL = 'all'
/** Nodes listed in `proxies` itself, from a pasted config. */
export const LOOSE = 'loose'
export const providerSource = (key: string): SourceFilter => `p:${key}`

/** Why devices do without a node: its source is switched off, or what it says on it. */
type Cause = 'source' | keyof typeof CAUSES
const CAUSES = { here: '已停用', library: '已在节点库停用', dialer: '前置代理不可用' } as const

interface Listed {
  node: Node
  /** Its place in `proxies`, or null for a node of a source. */
  at: number | null
  problem?: string
  off: Cause | undefined
}

type Row =
  | { kind: 'header'; key: string; provider: string; count: number }
  | ({ kind: 'node'; key: string } & Listed)

/** What is wrong with a node, below its name. */
function problemOf(node: Node, message = ''): string {
  const name = `节点“${node.name}”：`
  return message.startsWith(name) ? message.slice(name.length) : message
}

/** Tells whether a config leaves a node of a source out by its name, which is how it is switched off. */
function leftOutBy(doc: Doc): (node: Node) => boolean {
  const patterns = new Map(
    providersOf(doc).map(({ key, node }) => [
      key,
      new Set(partsOf(str(node.get('exclude-filter')))),
    ]),
  )
  return (node) => patterns.get(node.provider)?.has(patternOf(node)) ?? false
}

/** Why devices do without a node of a source; `out` when the config leaves it out as it is now. */
export function causeOf({ dropped, inLibrary }: OffNode, out: boolean): Cause | undefined {
  if (dropped === 'dialer') return 'dialer'
  if (dropped === 'disabled' && inLibrary) return 'library'
  return out ? 'here' : undefined
}

/** The nodes of a source, with those that are switched off where they would be. */
export function inPlace<T extends { node: Pick<Node, 'index'> }>(on: T[], off: T[]): T[] {
  const out = [...on]
  const place = ({ node }: T) => node.index ?? 0
  for (const node of off) out.splice(out.findLastIndex((n) => place(n) < place(node)) + 1, 0, node)
  return out
}

/** The groups to put a node into. Those that have it are marked. */
function GroupItems({ node }: { node: string }) {
  const doc = useDoc()
  const found = useEditor((s) => s.inspection?.groups)
  return readGroups(doc).map((group) => {
    const { members = [], through = [] } = found?.[group.name] ?? {}
    const has = members.includes(node) || group.proxies.includes(node)
    const label = `将“${node}”加入“${group.name}”`
    return (
      <DropdownMenuItem
        key={group.index}
        disabled={has || through.includes(node)}
        onSelect={() => {
          if (editGroup(group, label, (doc, at) => addToList(doc, at, 'proxies', node)))
            toast.success(`已${label}`, undoable())
        }}
      >
        <span className="truncate">{group.name}</span>
        {has && <CheckIcon className="ml-auto" />}
      </DropdownMenuItem>
    )
  })
}

function NodeMenu({
  name,
  joins,
  children,
}: {
  name: string
  /** There are groups to put it into. */
  joins: boolean
  children?: ReactNode
}) {
  return (
    <MoreMenu label={`管理“${name}”`} size="icon-xs">
      <DropdownMenuSub>
        <DropdownMenuSubTrigger disabled={!joins || !name}>
          <WaypointsIcon />
          加入策略组
        </DropdownMenuSubTrigger>
        <DropdownMenuSubContent>
          <GroupItems node={name} />
        </DropdownMenuSubContent>
      </DropdownMenuSub>
      <DropdownMenuItem onSelect={() => void copyText(name, '已复制节点名')}>
        <CopyIcon />
        复制节点名
      </DropdownMenuItem>
      {children}
    </MoreMenu>
  )
}

export function AllNodes({
  source: asked,
  onSource,
  query,
  onQuery,
  onEditSource,
}: {
  source: SourceFilter
  onSource: (source: SourceFilter) => void
  query: string
  onQuery: (query: string) => void
  /** Opens the source in the library that a provider stands for. */
  onEditSource: (provider: string) => void
}) {
  const doc = useDoc()
  const locked = useLocked()
  const problems = useDiagnostics()
  const inspected = useEditor((s) => s.inspection?.nodes)
  const left = useEditor((s) => s.inspection?.off)
  const about = useEditor((s) => s.inspected)
  const states = useEditor((s) => s.inspection?.providers)
  const own = useProviders()
  const providers = useMemo(() => own.map((p) => p.key), [own])
  const nameOf = useMemo(() => namesOf(own), [own])
  /** Said over the nodes of a source, or over those that have none. */
  const labelOf = (provider: string) => (provider ? nameOf(provider) : '直接写在配置里的节点')
  /** Those that are switched off as a whole, with what it says on them. */
  const stops = useMemo(
    () =>
      new Map(
        own.flatMap(({ key, node }) => {
          const mark = offMark(isOff(node), { disabled: states?.[key]?.status === 'disabled' })
          return mark ? [[key, mark] as const] : []
        }),
      ),
    [own, states],
  )
  const pending = states ? providers.filter((p) => downloading(states[p])) : []
  const joins = !locked && namedItems(doc, 'proxy-groups').length > 0

  // The config may have been edited since they were looked at. Those of `proxies`
  // are where they are now, and what is switched off is what is so now.
  const nodes = useMemo(() => {
    if (!inspected || !left || about === null) return undefined
    const places = placesOf(docOf(about), doc)
    const items = seqOf(doc, 'proxies')?.items
    const isOut = leftOutBy(doc)
    const listed = (node: OffNode): Listed[] => {
      const { provider, index = 0 } = node
      if (provider !== '')
        return [
          { node, at: null, off: stops.has(provider) ? 'source' : causeOf(node, isOut(node)) },
        ]
      const at = places[index]
      if (at === undefined) return []
      const [wrong] = diagnosticsAt(problems, 'proxies', index)
      const item = items?.[at]
      const off = isMap(item) && isOff(item) ? 'here' : undefined
      return [{ node, at, problem: problemOf(node, wrong?.message), off }]
    }
    return { on: inspected.flatMap(listed), off: switchedOff(left).flatMap(listed) }
  }, [inspected, left, about, doc, stops, problems])

  // Nodes of `proxies`, which have to go elsewhere, then the providers in the
  // order the profile lists them.
  const byProvider = useMemo(() => {
    const keys = new Set(['', ...providers, ...(nodes?.on ?? []).map((n) => n.node.provider)])
    const [on, off] = [nodes?.on ?? [], nodes?.off ?? []].map((list) =>
      Map.groupBy(list, (n) => n.node.provider),
    )
    return new Map([...keys].map((key) => [key, inPlace(on?.get(key) ?? [], off?.get(key) ?? [])]))
  }, [nodes, providers])

  const listed = [...byProvider.values()].flat()
  const total = listed.length
  /** There are none, and none will come by themselves. */
  const none = nodes !== undefined && total === 0 && pending.length === 0
  const stopped = listed.filter((n) => n.off).length
  const loose = byProvider.get('')?.length ?? 0
  const counted = (label: string, count = 0) => (nodes ? `${label} · ${count}` : label)
  const options = [
    { value: ALL, label: counted('全部来源', total) },
    ...providers.map((p) => ({
      value: providerSource(p),
      label: counted(nameOf(p), byProvider.get(p)?.length),
    })),
    ...(loose > 0 ? [{ value: LOOSE, label: counted(labelOf(''), loose) }] : []),
  ]
  // The one asked for may be gone since.
  const source = options.some((o) => o.value === asked) ? asked : ALL
  /** Some that would be shown are still to come. */
  const awaited = pending.some((p) => source === ALL || source === providerSource(p))

  const rows = useMemo(() => {
    const out: Row[] = []
    for (const [provider, list] of byProvider) {
      if (source !== ALL && source !== (provider ? providerSource(provider) : LOOSE)) continue
      const hits = list.flatMap((listed, i) => {
        const { name, original, type, server } = listed.node
        if (!finds(query, name, original, type, server)) return []
        return [{ kind: 'node' as const, key: `n:${provider}:${i}`, ...listed }]
      })
      if (hits.length === 0) continue
      if (source === ALL || stops.has(provider))
        out.push({ kind: 'header', key: `h:${provider}`, provider, count: hits.length })
      out.push(...hits)
    }
    return out
  }, [byProvider, stops, source, query])

  const shown = rows.filter((r) => r.kind === 'node').length

  const scrollRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    getItemKey: (i) => rows[i]!.key,
    estimateSize: (i) => (rows[i]?.kind === 'header' ? 34 : 40),
    overscan: 12,
  })

  const drop = (at: number, { name }: Node) => {
    const twin = listed.filter((n) => n.node.name === name).length > 1
    const label = `删除节点“${name || '未命名'}”`
    if (change(label, (d, shared) => dropNode(d, shared, at, twin ? '' : name)))
      toast.success(`已${label}`, undoable())
  }

  return (
    <section className="grid gap-4">
      <SectionHeader
        title="全部节点"
        count={
          nodes &&
          (shown < total
            ? `${formatCount(shown)} / ${formatCount(total)}`
            : formatCount(total - stopped) +
              (stopped > 0 ? `，另有 ${formatCount(stopped)} 个已停用` : ''))
        }
      />
      {!none && (
        <div className="flex flex-wrap items-center gap-2">
          <SearchInput
            value={query}
            onChange={onQuery}
            placeholder="搜索名称或服务器"
            aria-label="搜索节点"
            className="min-w-48 flex-1 sm:max-w-xs"
          />
          <Select
            value={source}
            onChange={onSource}
            options={options}
            size="sm"
            className="w-auto min-w-36 sm:max-w-60"
            aria-label="来源"
          />
          {pending.length > 0 && (
            <span className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <Spinner className="size-3.5" />
              {pending.length === 1
                ? `“${nameOf(pending[0]!)}”正在下载`
                : `${pending.length} 个订阅正在下载`}
            </span>
          )}
        </div>
      )}

      <Card className="overflow-hidden">
        {nodes === undefined ? (
          <p className="flex items-center justify-center gap-2 px-4 py-10 text-sm text-muted-foreground">
            <Spinner className="size-3.5" />
            正在读取节点…
          </p>
        ) : rows.length === 0 ? (
          <p className="px-4 py-10 text-center text-sm text-muted-foreground">
            {query.trim() ? '没有匹配的节点' : awaited ? '正在下载…' : '没有可用的节点'}
          </p>
        ) : (
          <div ref={scrollRef} className="max-h-[min(60vh,560px)] overflow-y-auto">
            <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
              {virtualizer.getVirtualItems().map((v) => {
                const row = rows[v.index]
                if (!row) return null
                const place = {
                  ref: virtualizer.measureElement,
                  'data-index': v.index,
                  style: { transform: `translateY(${v.start}px)` },
                }
                if (row.kind === 'header') {
                  return (
                    <div
                      key={row.key}
                      {...place}
                      className="absolute inset-x-0 top-0 flex h-[34px] items-end gap-2 border-b bg-muted/40 px-4 pb-1.5 text-xs font-medium text-muted-foreground"
                    >
                      <span className="truncate">{labelOf(row.provider)}</span>
                      <span className="font-normal tabular-nums">{formatCount(row.count)}</span>
                      {stops.get(row.provider)}
                    </div>
                  )
                }
                const { node: n, at, problem, off } = row
                return (
                  <div
                    key={row.key}
                    {...place}
                    className="group absolute inset-x-0 top-0 flex min-h-10 items-center gap-3 border-b border-border/60 px-4 py-1.5 text-sm"
                  >
                    <span className="grid min-w-0 flex-1">
                      <span className="flex min-w-0 items-center gap-1.5">
                        <span
                          className={cn('truncate', off && 'text-muted-foreground')}
                          title={n.name}
                        >
                          {n.name || '未命名'}
                        </span>
                        {off && off !== 'source' && <Off>{CAUSES[off]}</Off>}
                      </span>
                      {problem && !off && (
                        <span className="text-xs wrap-anywhere text-destructive">{problem}</span>
                      )}
                    </span>
                    {n.original !== undefined && !off && (
                      <Tooltip content={`原名“${n.original}”与其他出口重名，已自动改名`}>
                        <Badge variant="warning">重名</Badge>
                      </Tooltip>
                    )}
                    {n.dialer && (
                      <span className="hidden max-w-40 shrink-0 truncate text-xs text-muted-foreground xl:block">
                        经由 {n.dialer}
                      </span>
                    )}
                    <span className="hidden w-36 shrink-0 truncate text-xs text-muted-foreground sm:block">
                      {typeLabel(n.type)}
                      {n.udp ? ' · UDP' : ''}
                    </span>
                    <Mono className="hidden w-52 shrink-0 truncate text-xs text-muted-foreground lg:block">
                      {address(n.server, n.port)}
                    </Mono>
                    <span
                      className={cn(
                        'flex text-muted-foreground',
                        !problem &&
                          'md:opacity-0 md:group-focus-within:opacity-100 md:group-hover:opacity-100 md:has-[[data-state=open]]:opacity-100 md:[@media(hover:none)]:opacity-100',
                      )}
                    >
                      <NodeMenu name={n.name} joins={joins && !off}>
                        {(!off || off === 'here') && (
                          <SwitchItem
                            off={off === 'here'}
                            disabled={locked}
                            onSwitch={(off) => switchNode(n, at, off)}
                          />
                        )}
                        {off === 'library' && (
                          <DropdownMenuItem onSelect={() => onEditSource(n.provider)}>
                            <LibraryBigIcon />
                            在节点库中编辑
                          </DropdownMenuItem>
                        )}
                        {at !== null && (
                          <>
                            <DropdownMenuItem
                              onSelect={() => showInYaml(seqOf(doc, 'proxies')?.items[at])}
                            >
                              <SquareCodeIcon />在 YAML 中编辑
                            </DropdownMenuItem>
                            <DropdownMenuItem
                              destructive
                              disabled={locked}
                              onSelect={() => drop(at, n)}
                            >
                              <Trash2Icon />
                              删除
                            </DropdownMenuItem>
                          </>
                        )}
                      </NodeMenu>
                    </span>
                  </div>
                )
              })}
            </div>
          </div>
        )}
      </Card>
    </section>
  )
}
