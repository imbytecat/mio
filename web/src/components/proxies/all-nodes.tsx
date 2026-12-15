import { useQuery } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import { CopyIcon, PencilIcon, SearchIcon, SquareCodeIcon, XIcon } from 'lucide-react'
import { useMemo, useRef } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import { kindOf, providersOf } from '@/components/library/model'
import { Button } from '@/components/ui/button'
import { Select, Tooltip } from '@/components/ui/menu'
import { Badge, Card, Mono, Spinner } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { request } from '@/lib/intent'
import type { Node } from '@/lib/types'
import { copyText } from '@/lib/utils'
import { findNamed, lineOf } from '@/lib/yaml'
import { docOf, useDoc, useEditor } from '@/store/editor'

import { address, typeLabel } from './helpers'
import { SectionHeader } from './section'

/** "all", "loose" or "p:<provider>"; provider names can be anything. */
export type SourceFilter = string

export const ALL = 'all'
// Nodes listed in `proxies` itself, from a pasted config.
const LOOSE = 'loose'
export const providerSource = (name: string): SourceFilter => `p:${name}`

const ROW = 40
const HEADER = 34

type Row = { kind: 'header'; source: string; count: number } | { kind: 'node'; node: Node }

function sourceLabel(source: string): string {
  return source === '' ? 'proxies 里的节点' : source
}

/** Opens the YAML page at a node of `proxies`. */
function showInYAML(profileId: string | null, name: string) {
  const text = useEditor.getState().text
  const found = findNamed(docOf(text), 'proxies', name)
  navigate(`/p/${profileId}/yaml`)
  const line = found ? lineOf(text, found.node) : null
  if (line) request({ kind: 'line', line })
}

export function AllNodes({
  source,
  onSource,
  query,
  onQuery,
  onEditSet,
}: {
  source: SourceFilter
  onSource: (source: SourceFilter) => void
  query: string
  onQuery: (query: string) => void
  /** Opens a set of nodes of the library. */
  onEditSet: (name: string) => void
}) {
  const doc = useDoc()
  const profileId = useEditor((s) => s.profileId)
  const nodes = useEditor((s) => s.inspection?.nodes)
  const states = useEditor((s) => s.inspection?.providers)
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  const list = useMemo(() => providersOf(doc), [doc])
  const providers = useMemo(() => list.map((p) => p.name), [list])
  // Sets of the library open in the sheet; others are edited as YAML.
  const sets = useMemo(
    () =>
      new Set(
        list
          .filter((p) => p.kind === 'library' && kindOf(p, library.data) === 'nodes')
          .map((p) => p.name),
      ),
    [list, library.data],
  )
  const pending = providers.filter((p) => {
    const st = states?.[p]
    return !st || st.status === 'pending' || st.refreshing
  })

  // Providers in the order the profile lists them, then nodes of `proxies`.
  const bySource = useMemo(() => {
    const map = new Map<string, Node[]>()
    for (const p of providers) map.set(p, [])
    for (const n of nodes ?? []) {
      const list = map.get(n.source)
      if (list) list.push(n)
      else map.set(n.source, [n])
    }
    return map
  }, [nodes, providers])

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase()
    const match = (n: Node) =>
      !q ||
      n.name.toLowerCase().includes(q) ||
      (n.original ?? '').toLowerCase().includes(q) ||
      n.type.toLowerCase().includes(q) ||
      (n.server ?? '').toLowerCase().includes(q)
    const out: Row[] = []
    for (const [src, list] of bySource) {
      if (source === LOOSE && src !== '') continue
      if (source.startsWith('p:') && src !== source.slice(2)) continue
      const hits = list.filter(match)
      if (hits.length === 0) continue
      if (source === ALL) out.push({ kind: 'header', source: src, count: hits.length })
      for (const node of hits) out.push({ kind: 'node', node })
    }
    return out
  }, [bySource, source, query])

  const shown = rows.filter((r) => r.kind === 'node').length
  const total = nodes?.length ?? 0

  const scrollRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: (i) => (rows[i]?.kind === 'header' ? HEADER : ROW),
    overscan: 12,
  })

  const loose = bySource.get('')?.length ?? 0
  const options = [
    { value: ALL, label: `全部来源 · ${total}` },
    ...providers.map((p) => ({
      value: providerSource(p),
      label: `${p} · ${bySource.get(p)?.length ?? 0}`,
    })),
    ...(loose > 0 ? [{ value: LOOSE, label: `${sourceLabel('')} · ${loose}` }] : []),
  ]

  const copy = async (name: string) => {
    if (await copyText(name)) toast.success('已复制节点名')
  }

  return (
    <section className="grid gap-4">
      <SectionHeader
        title="全部节点"
        count={shown === total ? total : `${shown} / ${total}`}
        description="订阅和手动节点汇总在这里，名称是设备上看到的样子。订阅里的节点由机场决定，只能查看。"
      />
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-48 flex-1 sm:max-w-xs">
          <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <input
            value={query}
            onChange={(e) => onQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape' && query) {
                e.preventDefault()
                onQuery('')
              }
            }}
            placeholder="搜索名称、协议或服务器"
            spellCheck={false}
            aria-label="搜索节点"
            className="h-8 w-full rounded-md border border-input bg-card pr-8 pl-8 text-sm shadow-xs outline-none placeholder:text-muted-foreground/70 focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25"
          />
          {query && (
            <button
              type="button"
              onClick={() => onQuery('')}
              aria-label="清除搜索"
              className="absolute top-1/2 right-1.5 flex size-5 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground"
            >
              <XIcon className="size-3.5" />
            </button>
          )}
        </div>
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
            {pending.length === 1 ? `${pending[0]} 还在下载` : `${pending.length} 个订阅还在下载`}
          </span>
        )}
      </div>

      <Card className="overflow-hidden">
        {nodes === undefined ? (
          <p className="flex items-center justify-center gap-2 px-4 py-10 text-sm text-muted-foreground">
            <Spinner className="size-3.5" />
            正在读取节点…
          </p>
        ) : rows.length === 0 ? (
          <p className="px-4 py-10 text-center text-sm text-muted-foreground">
            {total === 0
              ? pending.length > 0
                ? '订阅下载完成后，节点会出现在这里。'
                : '还没有节点。'
              : '没有匹配的节点。'}
          </p>
        ) : (
          <div ref={scrollRef} className="max-h-[min(60vh,560px)] overflow-y-auto">
            <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
              {virtualizer.getVirtualItems().map((v) => {
                const row = rows[v.index]
                if (!row) return null
                const style = { height: v.size, transform: `translateY(${v.start}px)` }
                if (row.kind === 'header') {
                  return (
                    <div
                      key={`h:${row.source}`}
                      style={style}
                      className="absolute inset-x-0 top-0 flex items-end gap-2 border-b bg-muted/40 px-4 pb-1.5 text-xs font-medium text-muted-foreground"
                    >
                      <span className="truncate">{sourceLabel(row.source)}</span>
                      <span className="font-normal tabular">{row.count}</span>
                    </div>
                  )
                }
                const n = row.node
                const action =
                  n.source === ''
                    ? {
                        label: '在 YAML 中编辑',
                        icon: <SquareCodeIcon />,
                        run: () => showInYAML(profileId, n.name),
                      }
                    : sets.has(n.source)
                      ? { label: '编辑这组', icon: <PencilIcon />, run: () => onEditSet(n.source) }
                      : { label: '复制节点名', icon: <CopyIcon />, run: () => void copy(n.name) }
                return (
                  <div
                    key={`n:${n.source}:${v.index}`}
                    style={style}
                    className="group absolute inset-x-0 top-0 flex items-center gap-3 border-b border-border/60 px-4 text-sm"
                  >
                    <span className="min-w-0 flex-1 truncate" title={n.name}>
                      {n.name}
                    </span>
                    {n.original !== undefined && (
                      <Tooltip
                        content={`在订阅里叫「${n.original}」，和前面的节点或策略组重名，设备上用现在这个名字`}
                      >
                        <Badge variant="warning">重名</Badge>
                      </Tooltip>
                    )}
                    {n.dialer && (
                      <span className="hidden max-w-40 shrink-0 truncate text-xs text-muted-foreground lg:block">
                        经由 {n.dialer}
                      </span>
                    )}
                    <span className="hidden w-36 shrink-0 truncate text-xs text-muted-foreground sm:block">
                      {typeLabel(n.type)}
                      {n.udp ? ' · UDP' : ''}
                    </span>
                    <Mono className="hidden w-52 shrink-0 truncate text-xs text-muted-foreground md:block">
                      {address(n.server, n.port)}
                    </Mono>
                    {source !== ALL && (
                      <span className="hidden w-28 shrink-0 truncate text-right text-xs text-muted-foreground sm:block">
                        {sourceLabel(n.source)}
                      </span>
                    )}
                    <Tooltip content={action.label}>
                      <Button
                        variant="ghost"
                        size="icon-xs"
                        aria-label={action.label}
                        className="text-muted-foreground md:opacity-0 md:group-hover:opacity-100 md:focus-visible:opacity-100"
                        onClick={action.run}
                      >
                        {action.icon}
                      </Button>
                    </Tooltip>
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
