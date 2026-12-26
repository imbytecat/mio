import { useQuery } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import { AlertCircleIcon } from 'lucide-react'
import { useMemo, useRef, useState, type ReactNode } from 'react'

import { LinesLeftOut } from '@/components/lines-left-out'
import { SearchInput } from '@/components/ui/input'
import { Facts } from '@/components/ui/item'
import { Segmented } from '@/components/ui/menu'
import { Badge, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { downloading } from '@/lib/library'
import type { RuleSetSpec, RuleSetView } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'
import { useLast } from '@/lib/use-last'
import { formatCount, timeAgo } from '@/lib/utils'

import { SKIP_KIND, skippedLines } from './model'

/**
 * What Mio reads from a rule set as it is being edited: its rules, the
 * lines they were written as, and every line left out with the reason.
 */
export function RuleSetPreview({
  id,
  spec,
}: {
  /** The set being edited; '' for a new one. */
  id: string
  /** Null while there is nothing to read, such as no address yet. */
  spec: RuleSetSpec | null
}) {
  // The name and note change nothing about the rules.
  const settled = useDebounced(spec ? JSON.stringify({ ...spec, name: 'x', note: '' }) : '', 400)
  const asked = useMemo(() => (settled ? (JSON.parse(settled) as RuleSetSpec) : null), [settled])
  const [query, setQuery] = useState('')
  const search = useDebounced(query.trim(), 250)

  const preview = useQuery({
    queryKey: ['ruleset-preview', id, settled, search],
    queryFn: ({ signal }) => api.previewRuleSet(id, asked!, search, signal),
    enabled: asked !== null,
    retry: false,
    refetchInterval: (q) => (downloading(q.state.data?.state) ? 1000 : false),
  })
  const last = useLast(preview.data, asked?.url)
  // What another address had is not in this set.
  const answered = asked !== null && asked.url === spec?.url
  const view = answered ? last : null

  let body: ReactNode
  if (!spec) body = <Placeholder>填写后可以在这里看到规则。</Placeholder>
  else if (answered && preview.error) body = <Problem>{errorMessage(preview.error)}</Problem>
  else if (!view || view.state.status === 'pending')
    body = (
      <Placeholder>
        <Spinner className="size-3.5" />
        {view ? '正在下载…' : '正在读取…'}
      </Placeholder>
    )
  else if (view.state.status === 'error') body = <Problem>{view.state.error ?? '无法读取'}</Problem>
  else body = <Result view={view} query={query} onQuery={setQuery} searching={search !== ''} />

  return (
    <section className="flex h-full min-w-0 flex-col gap-3">
      <div className="flex min-h-5 min-w-0 items-center gap-2 max-md:hidden">
        <h3 className="text-sm font-medium">内容</h3>
        {preview.isFetching && <Spinner className="size-3.5 text-muted-foreground" />}
      </div>
      {body}
    </section>
  )
}

function Placeholder({ children }: { children: ReactNode }) {
  return (
    <p className="flex items-center justify-center gap-2 rounded-lg border border-dashed px-4 py-10 text-center text-sm text-muted-foreground">
      {children}
    </p>
  )
}

function Problem({ children }: { children: ReactNode }) {
  return (
    <p className="flex items-start gap-2 rounded-lg bg-destructive/5 px-3 py-2.5 text-sm text-destructive">
      <AlertCircleIcon className="mt-0.5 size-4 shrink-0" />
      <span className="min-w-0 break-words">{children}</span>
    </p>
  )
}

function Result({
  view,
  query,
  onQuery,
  searching,
}: {
  view: RuleSetView
  query: string
  onQuery: (q: string) => void
  searching: boolean
}) {
  const [tab, setTab] = useState<'entries' | 'skipped'>('entries')
  const { state } = view
  const skipped = skippedLines(view)
  // Everything was read, unless a search found nothing among what was not.
  const complete = skipped === 0 && !state.skipped
  return (
    <>
      <p className="text-xs text-muted-foreground">
        <Facts
          of={[
            state.format,
            `${formatCount(state.count)} 条规则`,
            state.skipped && `跳过 ${formatCount(state.skipped)} 行`,
            state.fetched && `${timeAgo(state.fetched)}下载`,
            state.status === 'stale' && (
              <span className="text-warning">最近一次更新失败：{state.error}</span>
            ),
          ]}
        />
      </p>
      <div className="flex flex-wrap items-center gap-2">
        {!complete && (
          <Segmented
            size="sm"
            aria-label="显示哪些规则"
            value={tab}
            onChange={setTab}
            options={[
              {
                value: 'entries',
                label: `规则 ${formatCount(searching ? view.matched : state.count)}`,
              },
              { value: 'skipped', label: `跳过 ${formatCount(skipped)}` },
            ]}
          />
        )}
        <SearchInput
          value={query}
          onChange={onQuery}
          placeholder="搜索规则或原文"
          aria-label="搜索规则"
          className="min-w-40 flex-1"
        />
      </div>
      {tab === 'entries' || complete ? (
        <Entries view={view} searching={searching} />
      ) : (
        <Skipped view={view} searching={searching} />
      )}
    </>
  )
}

const ROW = 30

function Entries({ view, searching }: { view: RuleSetView; searching: boolean }) {
  const rows = view.entries
  const scrollRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW,
    overscan: 16,
  })
  if (rows.length === 0) {
    return (
      <Placeholder>
        {searching ? '未找到匹配的规则。' : '没有可以使用的规则，请查看「跳过」中的原因。'}
      </Placeholder>
    )
  }
  return (
    <>
      <div
        ref={scrollRef}
        className="min-h-0 flex-1 overflow-y-auto overscroll-contain rounded-lg border bg-card"
      >
        <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
          {virtualizer.getVirtualItems().map((v) => {
            const row = rows[v.index]
            if (!row) return null
            return (
              <div
                key={v.index}
                style={{ height: v.size, transform: `translateY(${v.start}px)` }}
                className="absolute inset-x-0 top-0 flex items-center gap-4 border-b border-border/60 px-3"
              >
                <Mono className="min-w-0 flex-1 truncate" title={row.rule}>
                  {row.rule}
                </Mono>
                {row.from && (
                  <Mono
                    className="max-w-[45%] shrink-0 truncate text-xs text-muted-foreground"
                    title={`原文：${row.from}`}
                  >
                    {row.from}
                  </Mono>
                )}
              </div>
            )
          })}
        </div>
      </div>
      {view.matched > rows.length && (
        <p className="text-xs text-muted-foreground">
          只显示前 {formatCount(rows.length)} 条，共 {formatCount(view.matched)}{' '}
          条，其余可以通过搜索查看。
        </p>
      )}
    </>
  )
}

/** Lines left out for the same reason. */
function SkippedGroup({ kind, reason, count, lines }: RuleSetView['skipped'][number]) {
  const { label, tone } = SKIP_KIND[kind]
  return (
    <div className="grid grid-cols-1 gap-1.5 rounded-lg border bg-card p-3">
      <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-sm">
        <Badge variant={tone}>{label}</Badge>
        <span className="min-w-0 flex-1">{reason}</span>
        <span className="text-xs text-muted-foreground tabular-nums">{formatCount(count)} 行</span>
      </div>
      <LinesLeftOut lines={lines} count={count} hint="，可通过搜索查看" />
    </div>
  )
}

function Skipped({ view, searching }: { view: RuleSetView; searching: boolean }) {
  if (view.skipped.length === 0) {
    return <Placeholder>{searching ? '未找到匹配的行。' : '没有跳过任何内容。'}</Placeholder>
  }
  return (
    <div className="grid min-h-0 flex-1 grid-cols-1 content-start gap-2 overflow-y-auto overscroll-contain">
      {view.skipped.map((group) => (
        <SkippedGroup key={`${group.kind}:${group.reason}`} {...group} />
      ))}
    </div>
  )
}
