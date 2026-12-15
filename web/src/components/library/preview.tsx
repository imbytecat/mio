import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import { SearchIcon } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'

import { DROP_REASON, typeLabel, useDebounced } from '@/components/proxies/helpers'
import { Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import type { PreviewNode, SourceSpec } from '@/lib/types'
import { cn } from '@/lib/utils'

import { downloadHint } from './model'

type Row = { kind: 'node'; node: PreviewNode } | { kind: 'header'; count: number }

const ROW = 34
const HEADER = 30

function Message({ children, busy }: { children: React.ReactNode; busy?: boolean }) {
  return (
    <p className="flex flex-1 items-center justify-center gap-2 px-4 py-10 text-center text-sm text-muted-foreground">
      {busy && <Spinner className="size-3.5 shrink-0" />}
      <span>{children}</span>
    </p>
  )
}

/**
 * What devices get from a source being edited, refreshed as the form
 * changes: kept nodes under their final names, then the ones left out and why.
 */
export function NodesPreview({
  spec,
  ready,
  waiting,
}: {
  spec: SourceSpec
  /** The form is complete enough to ask the server. */
  ready: boolean
  /** Shown while not ready. */
  waiting: string
}) {
  const json = JSON.stringify(spec)
  const settled = useDebounced(json, 400)
  const query = useQuery({
    queryKey: ['preview-source', settled],
    queryFn: () => api.previewSource(JSON.parse(settled) as SourceSpec),
    enabled: ready,
    placeholderData: keepPreviousData,
    retry: false,
    refetchInterval: (q) => {
      const st = q.state.data?.state
      return st && (st.status === 'pending' || st.refreshing) ? 1000 : false
    },
  })
  const [search, setSearch] = useState('')

  const data = ready ? query.data : undefined
  const rows = useMemo(() => {
    const q = search.trim().toLowerCase()
    const match = (n: PreviewNode) =>
      !q || n.name.toLowerCase().includes(q) || (n.original ?? '').toLowerCase().includes(q)
    const nodes = (data?.nodes ?? []).filter(match)
    const kept = nodes.filter((n) => !n.dropped)
    const dropped = nodes.filter((n) => n.dropped)
    const out: Row[] = kept.map((node) => ({ kind: 'node', node }))
    if (dropped.length > 0) {
      out.push({ kind: 'header', count: dropped.length })
      for (const node of dropped) out.push({ kind: 'node', node })
    }
    return out
  }, [data, search])

  const scrollRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: (i) => (rows[i]?.kind === 'header' ? HEADER : ROW),
    overscan: 12,
  })

  const state = data?.state
  const droppedCount = data?.nodes.filter((n) => n.dropped).length ?? 0
  const updating = ready && (json !== settled || query.isFetching)

  let body: React.ReactNode
  if (!ready) body = <Message>{waiting}</Message>
  else if (query.error && !data) body = <Message>{errorMessage(query.error)}</Message>
  else if (!state) body = <Message busy>正在读取…</Message>
  else if (state.status === 'pending') body = <Message busy>正在下载订阅…</Message>
  else if (state.status === 'error') {
    const hint =
      spec.kind === 'subscription' ? downloadHint(state.error, Boolean(spec.proxy)) : null
    body = (
      <div className="grid flex-1 content-center gap-1.5 px-4 py-10 text-center">
        <p className="text-sm text-destructive">{state.error || '无法读取'}</p>
        {hint && <p className="text-xs leading-relaxed text-muted-foreground">{hint}</p>}
      </div>
    )
  } else if (data.nodes.length === 0) body = <Message>没有节点。</Message>
  else if (rows.length === 0) body = <Message>没有匹配的节点。</Message>
  else
    body = (
      <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto">
        <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
          {virtualizer.getVirtualItems().map((v) => {
            const row = rows[v.index]
            if (!row) return null
            const style = { height: v.size, transform: `translateY(${v.start}px)` }
            if (row.kind === 'header') {
              return (
                <div
                  key="header"
                  style={style}
                  className="absolute inset-x-0 top-0 flex items-end border-b bg-muted/40 px-3 pb-1.5 text-xs font-medium text-muted-foreground"
                >
                  排除 {row.count} 个
                </div>
              )
            }
            const n = row.node
            return (
              <div
                key={v.index}
                style={style}
                className="absolute inset-x-0 top-0 flex items-center gap-2 border-b border-border/60 px-3 text-sm"
              >
                <span
                  className={cn(
                    'min-w-0 flex-1 truncate',
                    n.dropped &&
                      'text-muted-foreground line-through decoration-muted-foreground/60',
                  )}
                  title={n.original ? `${n.name}（原名 ${n.original}）` : n.name}
                >
                  {n.name}
                  {n.original && (
                    <span className="ml-2 text-xs text-muted-foreground no-underline">
                      原名 {n.original}
                    </span>
                  )}
                </span>
                <span
                  className={cn(
                    'shrink-0 text-xs',
                    n.dropped ? 'text-warning' : 'text-muted-foreground',
                  )}
                >
                  {n.dropped ? DROP_REASON[n.dropped] : typeLabel(n.type)}
                </span>
              </div>
            )
          })}
        </div>
      </div>
    )

  return (
    <div className="flex h-96 min-h-0 flex-col overflow-hidden rounded-lg border lg:h-full">
      <div className="grid gap-2 border-b px-3 py-2.5">
        <div className="flex items-center justify-between gap-2">
          <span className="text-sm font-medium">设备上的节点</span>
          {updating && <Spinner className="size-3.5 text-muted-foreground" />}
        </div>
        {state && state.status !== 'pending' && state.status !== 'error' && (
          <p className="text-xs text-muted-foreground">
            <span className="text-foreground tabular">{state.count.toLocaleString('zh-CN')}</span>{' '}
            个{droppedCount > 0 && `，排除了 ${droppedCount.toLocaleString('zh-CN')} 个`}
            {state.status === 'stale' && (
              <span className="text-warning">。最近一次更新失败，这是上次下载的内容</span>
            )}
          </p>
        )}
        {state && state.count === 0 && (state.total ?? 0) > 0 && (
          <p className="text-xs text-destructive">一个节点都不剩，这样保存不了。</p>
        )}
        {data && data.nodes.length > 12 && (
          <div className="relative">
            <SearchIcon className="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜索节点"
              spellCheck={false}
              aria-label="搜索预览里的节点"
              className="h-7 w-full rounded-md border border-input bg-card pr-2 pl-7 text-xs outline-none placeholder:text-muted-foreground/70 focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25"
            />
          </div>
        )}
      </div>
      {body}
    </div>
  )
}
