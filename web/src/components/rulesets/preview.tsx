import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import {
  AlertCircleIcon,
  ChevronDownIcon,
  CornerDownRightIcon,
  SearchIcon,
  WandSparklesIcon,
  XIcon,
} from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { Segmented } from '@/components/ui/menu'
import { Badge, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import type { Behavior, RuleSetSpec, RuleSetView } from '@/lib/types'
import { cn, timeAgo } from '@/lib/utils'

import { BEHAVIOR, betterBehavior, SKIP_KIND, skippedLines } from './model'

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

const n = (v: number) => v.toLocaleString('zh-CN')

/**
 * What Mio reads from a rule set as it is being edited: the entries devices
 * get, the lines they were converted from, and every line left out with the
 * reason.
 */
export function RuleSetPreview({
  spec,
  behavior,
  onBehavior,
  autoFit,
  className,
}: {
  /** Null while there is nothing to read, such as no address yet. */
  spec: RuleSetSpec | null
  behavior: Behavior
  onBehavior: (b: Behavior) => void
  /** Switch to the behavior that uses the most lines without asking. */
  autoFit: boolean
  className?: string
}) {
  // The name and note change nothing about the rules.
  const key = useDebounced(spec ? JSON.stringify({ ...spec, name: 'x', note: '' }) : '', 400)
  const [query, setQuery] = useState('')
  const search = useDebounced(query.trim(), 250)
  const [tab, setTab] = useState<'entries' | 'skipped'>('entries')

  const preview = useQuery({
    queryKey: ['ruleset-preview', key, search],
    queryFn: () => api.previewRuleSet(JSON.parse(key) as RuleSetSpec, search),
    enabled: key !== '',
    placeholderData: keepPreviousData,
    retry: false,
    refetchInterval: (q) => {
      const s = q.state.data?.state
      return s && (s.status === 'pending' || s.refreshing) ? 1000 : false
    },
  })
  const view = key ? preview.data : undefined
  const better = view ? betterBehavior(view, behavior) : null

  useEffect(() => {
    if (autoFit && better && !preview.isPlaceholderData) onBehavior(better.behavior)
  }, [autoFit, better, preview.isPlaceholderData, onBehavior])

  return (
    <section className={cn('grid min-w-0 content-start gap-3', className)}>
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
        <h3 className="text-sm font-medium">解析结果</h3>
        {view?.state.format && <Badge variant="outline">{view.state.format}</Badge>}
        {preview.isFetching && <Spinner className="size-3.5 text-muted-foreground" />}
      </div>

      {!spec ? (
        <Placeholder>
          填好地址或内容后，这里会显示 Mio 读出的规则，以及没用上的行和原因。
        </Placeholder>
      ) : preview.error ? (
        <Problem>{errorMessage(preview.error)}</Problem>
      ) : !view ? (
        <Placeholder>
          <Spinner className="size-3.5" />
          正在读取…
        </Placeholder>
      ) : view.state.status === 'pending' ? (
        <Placeholder>
          <Spinner className="size-3.5" />
          正在下载…
        </Placeholder>
      ) : view.state.status === 'error' ? (
        <Problem>{view.state.error ?? '无法读取'}</Problem>
      ) : (
        <Result
          view={view}
          behavior={behavior}
          better={autoFit ? null : better}
          onBehavior={onBehavior}
          query={query}
          onQuery={setQuery}
          searching={search !== ''}
          tab={tab}
          onTab={setTab}
        />
      )}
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
  behavior,
  better,
  onBehavior,
  query,
  onQuery,
  searching,
  tab,
  onTab,
}: {
  view: RuleSetView
  behavior: Behavior
  better: { behavior: Behavior; gain: number } | null
  onBehavior: (b: Behavior) => void
  query: string
  onQuery: (q: string) => void
  searching: boolean
  tab: 'entries' | 'skipped'
  onTab: (t: 'entries' | 'skipped') => void
}) {
  const { state } = view
  const skipped = skippedLines(view)
  return (
    <>
      <p className="text-xs text-muted-foreground">
        设备拿到 {n(state.count)} 条
        {view.converted > 0 && `，其中 ${n(view.converted)} 条由 Mio 转换成 Mihomo 的写法`}
        {state.skipped ? `；${n(state.skipped)} 行没用上` : ''}
        {state.fetched ? ` · ${timeAgo(state.fetched)}下载` : ''}
        {state.status === 'stale' && (
          <span className="text-warning"> · 最近一次更新失败：{state.error}</span>
        )}
      </p>

      {better && (
        <div className="flex flex-wrap items-center gap-2 rounded-lg bg-brand/5 px-3 py-2 text-sm">
          <WandSparklesIcon className="size-4 shrink-0 text-brand" />
          <span className="min-w-0 flex-1">
            改成「{BEHAVIOR[better.behavior].label}」类型能多用上 {n(better.gain)} 行
          </span>
          <Button size="xs" variant="outline" onClick={() => onBehavior(better.behavior)}>
            改成{BEHAVIOR[better.behavior].label}
          </Button>
        </div>
      )}

      <div className="flex flex-wrap items-center gap-2">
        <Segmented
          size="sm"
          value={tab}
          onChange={onTab}
          options={[
            { value: 'entries', label: `规则 ${n(searching ? view.matched : state.count)}` },
            { value: 'skipped', label: `没用上 ${n(skipped)}` },
          ]}
        />
        <div className="relative min-w-40 flex-1">
          <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <input
            value={query}
            onChange={(e) => onQuery(e.target.value)}
            placeholder="搜索规则或原文"
            spellCheck={false}
            aria-label="搜索解析结果"
            className="h-7 w-full rounded-md border border-input bg-card pr-7 pl-7 text-[13px] shadow-xs outline-none placeholder:text-muted-foreground/70 focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25"
          />
          {query && (
            <button
              type="button"
              onClick={() => onQuery('')}
              aria-label="清除搜索"
              className="absolute top-1/2 right-1 flex size-5 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground"
            >
              <XIcon className="size-3.5" />
            </button>
          )}
        </div>
      </div>

      {tab === 'entries' ? (
        <Entries view={view} behavior={behavior} searching={searching} />
      ) : (
        <Skipped view={view} searching={searching} />
      )}
    </>
  )
}

const ROW = 30
const ROW_FROM = 48

function Entries({
  view,
  behavior,
  searching,
}: {
  view: RuleSetView
  behavior: Behavior
  searching: boolean
}) {
  const rows = view.entries
  const scrollRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: (i) => (rows[i]?.from ? ROW_FROM : ROW),
    overscan: 16,
  })
  if (rows.length === 0) {
    return (
      <Placeholder>
        {searching
          ? '没有匹配的规则。'
          : `没有能放进「${BEHAVIOR[behavior].label}」类型集合的规则，看看「没用上」里的原因。`}
      </Placeholder>
    )
  }
  return (
    <div className="grid gap-1.5">
      <div
        ref={scrollRef}
        className="h-[min(56vh,520px)] overflow-y-auto rounded-lg border bg-card"
      >
        <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
          {virtualizer.getVirtualItems().map((v) => {
            const row = rows[v.index]
            if (!row) return null
            return (
              <div
                key={v.index}
                style={{ height: v.size, transform: `translateY(${v.start}px)` }}
                className="absolute inset-x-0 top-0 flex flex-col justify-center border-b border-border/60 px-3"
              >
                <Mono className="truncate text-[12.5px]" title={row.entry}>
                  {row.entry}
                </Mono>
                {row.from && (
                  <span
                    className="flex min-w-0 items-center gap-1 text-xs text-muted-foreground"
                    title={row.from}
                  >
                    <CornerDownRightIcon className="size-3 shrink-0" />
                    <span className="truncate">原文 {row.from}</span>
                  </span>
                )}
              </div>
            )
          })}
        </div>
      </div>
      {view.matched > rows.length && (
        <p className="text-xs text-muted-foreground">
          只列出前 {n(rows.length)} 条，共 {n(view.matched)} 条，用搜索找其余的。
        </p>
      )}
    </div>
  )
}

const FOLDED = 3

function Skipped({ view, searching }: { view: RuleSetView; searching: boolean }) {
  const [open, setOpen] = useState<Set<number>>(new Set())
  if (view.skipped.length === 0) {
    return <Placeholder>{searching ? '没有匹配的行。' : '每一行都用上了。'}</Placeholder>
  }
  const toggle = (i: number) =>
    setOpen((s) => {
      const next = new Set(s)
      if (next.has(i)) next.delete(i)
      else next.add(i)
      return next
    })
  return (
    <div className="grid max-h-[min(56vh,520px)] content-start gap-2 overflow-y-auto">
      {view.skipped.map((g, i) => {
        const expanded = open.has(i)
        const lines = expanded ? g.lines : g.lines.slice(0, FOLDED)
        const kind = SKIP_KIND[g.kind]
        return (
          <div key={`${g.kind}:${g.reason}`} className="grid gap-1.5 rounded-lg border bg-card p-3">
            <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-sm">
              <Badge variant={kind.tone}>{kind.label}</Badge>
              <span className="min-w-0 flex-1">{g.reason}</span>
              <span className="text-xs text-muted-foreground tabular">{n(g.count)} 行</span>
            </div>
            <div className="grid gap-0.5">
              {lines.map((line, j) => (
                <Mono key={j} className="truncate text-xs text-muted-foreground" title={line}>
                  {line}
                </Mono>
              ))}
            </div>
            {(g.lines.length > FOLDED || g.count > g.lines.length) && (
              <div className="flex items-center gap-2 text-xs text-muted-foreground">
                {g.lines.length > FOLDED && (
                  <button
                    type="button"
                    onClick={() => toggle(i)}
                    className="flex items-center gap-0.5 hover:text-foreground"
                  >
                    <ChevronDownIcon
                      className={cn('size-3.5 transition', expanded && 'rotate-180')}
                    />
                    {expanded ? '收起' : `展开 ${n(g.lines.length - FOLDED)} 行`}
                  </button>
                )}
                {expanded && g.count > g.lines.length && (
                  <span>还有 {n(g.count - g.lines.length)} 行没有列出，可以用搜索查找</span>
                )}
              </div>
            )}
          </div>
        )
      })}
    </div>
  )
}
