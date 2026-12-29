import { useQuery } from '@tanstack/react-query'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useMemo, useRef, useState } from 'react'

import { LinesLeftOut } from '@/components/lines-left-out'
import { SearchInput } from '@/components/ui/input'
import { Segmented } from '@/components/ui/menu'
import { Badge, Mono } from '@/components/ui/misc'
import { NothingToShow, Preview, PREVIEW_LIST } from '@/components/ui/preview'
import { api, errorMessage } from '@/lib/api'
import { downloading } from '@/lib/library'
import type { RuleSetSpec, RuleSetView } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'
import { useLast } from '@/lib/use-last'
import { formatCount } from '@/lib/utils'

import { SKIP_KIND, skippedLines } from './model'

type Tab = 'entries' | 'skipped'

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
  // What it is called and the note change nothing about the rules.
  const settled = useDebounced(
    spec ? JSON.stringify({ ...spec, key: 'x', name: 'x', note: '' }) : '',
    400,
  )
  const asked = useMemo(() => (settled ? (JSON.parse(settled) as RuleSetSpec) : null), [settled])
  const [query, setQuery] = useState('')
  const search = useDebounced(query.trim(), 250)
  const [tab, setTab] = useState<Tab>('entries')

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
  const state = view?.state
  const busy = spec !== null && (!answered || preview.isFetching || downloading(state))
  const problem = answered && preview.error ? errorMessage(preview.error) : state?.error
  const old = state?.status === 'stale'
  const count = state?.count ?? 0
  const skipped = view ? skippedLines(view) : 0
  // What a search does not find among the lines left out still tells that there are some.
  const complete = skipped === 0 && !state?.skipped
  const searching = search !== ''

  return (
    <Preview
      title="规则预览"
      format={state?.format}
      busy={busy}
      count={
        !complete || count === 0
          ? undefined
          : view && searching
            ? `匹配 ${formatCount(view.matched)} 条`
            : `${formatCount(count)} 条`
      }
      message={
        problem && (
          <p className={old ? 'text-warning' : 'text-destructive'}>
            {old && '更新失败，以下是上次下载的内容。'}
            {problem}
          </p>
        )
      }
      controls={
        (count > 0 || !complete) && (
          <>
            <SearchInput
              value={query}
              onChange={setQuery}
              placeholder="搜索规则或原文"
              aria-label="搜索规则"
            />
            {!complete && (
              <Segmented
                size="sm"
                aria-label="显示哪些规则"
                className="justify-self-start"
                value={tab}
                onChange={setTab}
                options={[
                  {
                    value: 'entries',
                    label: `规则 ${formatCount(searching ? (view?.matched ?? 0) : count)}`,
                  },
                  { value: 'skipped', label: `跳过 ${formatCount(skipped)}` },
                ]}
              />
            )}
          </>
        )
      }
    >
      {!view || (view.entries.length === 0 && view.skipped.length === 0) ? (
        <div className={PREVIEW_LIST}>
          <NothingToShow>
            {!spec
              ? '填写后显示其中的规则'
              : busy
                ? '正在读取…'
                : searching
                  ? '没有匹配的规则'
                  : !problem && '没有规则'}
          </NothingToShow>
        </div>
      ) : tab === 'entries' || complete ? (
        <Entries view={view} searching={searching} />
      ) : (
        <Skipped view={view} searching={searching} />
      )}
    </Preview>
  )
}

/** The height of a row. */
const ROW = 32

function Entries({ view, searching }: { view: RuleSetView; searching: boolean }) {
  const rows = view.entries
  const scrollRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW,
    overscan: 16,
  })
  return (
    <>
      <div ref={scrollRef} className={PREVIEW_LIST}>
        {rows.length === 0 && (
          <NothingToShow>
            {searching ? '没有匹配的规则' : '没有可以使用的规则，请查看“跳过”中的原因'}
          </NothingToShow>
        )}
        <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
          {virtualizer.getVirtualItems().map((v) => {
            const { rule, from } = rows[v.index]!
            const at = rule.indexOf(',')
            return (
              <div
                key={v.index}
                style={{ height: v.size, transform: `translateY(${v.start}px)` }}
                className="absolute inset-x-0 top-0 flex items-center gap-2 border-b border-border/65 px-3"
              >
                <span className="min-w-[7.25rem] shrink-0 text-xs text-muted-foreground">
                  {rule.slice(0, at)}
                </span>
                <Mono className="min-w-0 flex-1 truncate" title={rule}>
                  {rule.slice(at + 1)}
                </Mono>
                {from && (
                  <Mono
                    className="max-w-[40%] shrink-0 truncate text-xs text-muted-foreground max-sm:hidden"
                    title={`原文：${from}`}
                  >
                    {from}
                  </Mono>
                )}
              </div>
            )
          })}
        </div>
      </div>
      {view.matched > rows.length && (
        <p className="shrink-0 border-t px-3 py-2 text-xs text-muted-foreground">
          只显示前 {formatCount(rows.length)} 条，其余可以搜索
        </p>
      )}
    </>
  )
}

/** Lines left out, by why that is. */
function Skipped({ view, searching }: { view: RuleSetView; searching: boolean }) {
  return (
    <div className={PREVIEW_LIST}>
      {view.skipped.length === 0 && (
        <NothingToShow>{searching ? '没有匹配的行' : '没有跳过任何内容'}</NothingToShow>
      )}
      {view.skipped.map(({ kind, reason, count, lines }) => (
        <div
          key={`${kind}:${reason}`}
          className="grid grid-cols-1 gap-1.5 border-b border-border/65 px-3 py-2.5"
        >
          <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-[13px]">
            <Badge variant={SKIP_KIND[kind].tone}>{SKIP_KIND[kind].label}</Badge>
            <span className="min-w-0 flex-1">{reason}</span>
            <span className="text-xs text-muted-foreground tabular-nums">
              {formatCount(count)} 行
            </span>
          </div>
          <LinesLeftOut lines={lines} count={count} hint="，可以搜索" />
        </div>
      ))}
    </div>
  )
}
