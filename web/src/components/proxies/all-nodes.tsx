import { useVirtualizer } from '@tanstack/react-virtual'
import { CopyIcon, SquareCodeIcon } from 'lucide-react'
import { useMemo, useRef } from 'react'

import { showInYaml } from '@/components/form/model'
import { providersOf } from '@/components/library/model'
import { address, typeLabel } from '@/components/library/node'
import { Button } from '@/components/ui/button'
import { SearchInput } from '@/components/ui/input'
import { Select, Tooltip } from '@/components/ui/menu'
import { Badge, Card, Mono, SectionHeader, Spinner } from '@/components/ui/misc'
import { copyText } from '@/lib/clipboard'
import { downloading } from '@/lib/library'
import type { Node } from '@/lib/types'
import { finds } from '@/lib/utils'
import { findNamed } from '@/lib/yaml'
import { useDoc, useEditor } from '@/store/editor'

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
  return source === '' ? '内联节点' : source
}

export function AllNodes({
  source: asked,
  onSource,
  query,
  onQuery,
}: {
  source: SourceFilter
  onSource: (source: SourceFilter) => void
  query: string
  onQuery: (query: string) => void
}) {
  const doc = useDoc()
  const nodes = useEditor((s) => s.inspection?.nodes)
  const states = useEditor((s) => s.inspection?.providers)
  const providers = useMemo(() => providersOf(doc).map((p) => p.name), [doc])
  const pending = providers.filter((p) => !states?.[p] || downloading(states[p]))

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

  const total = nodes?.length ?? 0
  const loose = bySource.get('')?.length ?? 0
  const options = [
    { value: ALL, label: `全部来源 · ${total}` },
    ...providers.map((p) => ({
      value: providerSource(p),
      label: `${p} · ${bySource.get(p)?.length ?? 0}`,
    })),
    ...(loose > 0 ? [{ value: LOOSE, label: `${sourceLabel('')} · ${loose}` }] : []),
  ]
  // The one asked for may be gone since.
  const source = options.some((o) => o.value === asked) ? asked : ALL

  const rows = useMemo(() => {
    const out: Row[] = []
    for (const [src, list] of bySource) {
      if (source !== ALL && source !== (src ? providerSource(src) : LOOSE)) continue
      const hits = list.filter((n) => finds(query, n.name, n.original, n.type, n.server))
      if (hits.length === 0) continue
      if (source === ALL) out.push({ kind: 'header', source: src, count: hits.length })
      for (const node of hits) out.push({ kind: 'node', node })
    }
    return out
  }, [bySource, source, query])

  const shown = rows.filter((r) => r.kind === 'node').length

  const scrollRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: (i) => (rows[i]?.kind === 'header' ? HEADER : ROW),
    overscan: 12,
  })

  return (
    <section className="grid gap-4">
      <SectionHeader title="草稿预览" count={shown === total ? total : `${shown} / ${total}`} />
      <div className="flex flex-wrap items-center gap-2">
        <SearchInput
          value={query}
          onChange={onQuery}
          placeholder="搜索名称、协议或服务器"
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
            {pending.length === 1 ? `${pending[0]} 正在下载` : `${pending.length} 个订阅正在下载`}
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
                ? '正在加载订阅节点。'
                : '暂无节点。'
              : '未找到匹配的节点。'}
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
                      <span className="font-normal tabular-nums">{row.count}</span>
                    </div>
                  )
                }
                const n = row.node
                const action =
                  n.source === ''
                    ? {
                        label: '在 YAML 中编辑',
                        icon: <SquareCodeIcon />,
                        run: () => showInYaml(findNamed(doc, 'proxies', n.name)?.node),
                      }
                    : {
                        label: '复制节点名',
                        icon: <CopyIcon />,
                        run: () => void copyText(n.name, '已复制节点名'),
                      }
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
                        content={`原名「${n.original}」与其他节点或策略组重名，已自动重命名`}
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
                        className="text-muted-foreground md:opacity-0 md:group-hover:opacity-100 md:focus-visible:opacity-100 md:[@media(hover:none)]:opacity-100"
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
