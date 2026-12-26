import { Code, ConnectError } from '@connectrpc/connect'
import {
  experimental_streamedQuery as streamedQuery,
  useQuery,
  type QueryFunctionContext,
} from '@tanstack/react-query'
import { RefreshCwIcon, ScrollTextIcon } from 'lucide-react'
import { Fragment, memo, useEffect, useMemo, useState } from 'react'

import { Button } from '@/components/ui/button'
import { SearchInput } from '@/components/ui/input'
import { Segmented, Switch, type Option } from '@/components/ui/menu'
import { Badge, Card, Empty, Loading } from '@/components/ui/misc'
import { Toolbar } from '@/components/ui/page'
import { api, errorMessage, isCode } from '@/lib/api'
import {
  KEEP,
  LEVEL_LABEL,
  dayLabel,
  describeFields,
  filterLogs,
  formatLogTime,
  formatLogTimestamp,
  mergeLogs,
  sameDay,
  type LevelFilter,
} from '@/lib/logs'
import { queryClient } from '@/lib/query'
import type { LogEntry, LogLevel, LogPage } from '@/lib/types'
import { cn, formatCount } from '@/lib/utils'

const logKey = ['logs'] as const

function mergePage(prev: LogPage | undefined, next: LogPage): LogPage {
  const entries = mergeLogs(prev?.entries ?? [], next.entries)
  if (prev && entries === prev.entries && prev.level === next.level) return prev
  return { level: next.level, entries }
}

async function fetchLogs({ signal }: QueryFunctionContext): Promise<LogPage> {
  const prev = queryClient.getQueryData<LogPage>(logKey)
  return mergePage(prev, await api.logs(prev?.entries.at(-1)?.seq ?? 0, signal))
}

const followLogs = streamedQuery<LogPage, LogPage>({
  refetchMode: 'append',
  initialValue: { level: 'info', entries: [] },
  reducer: mergePage,
  async *streamFn({ client, queryKey, signal }) {
    const last = client.getQueryData<LogPage>(queryKey)?.entries.at(-1)?.seq ?? 0
    yield* api.watchLogs(last, signal)
    if (!signal.aborted) throw new ConnectError('日志连接已关闭', Code.Unavailable)
  },
})

const VARIANT = {
  debug: 'outline',
  info: 'secondary',
  warn: 'warning',
  error: 'destructive',
} as const satisfies Record<LogLevel, string>

const LogRow = memo(function LogRow({ entry }: { entry: LogEntry }) {
  return (
    <div className="flex gap-3 px-4 py-2.5 [contain-intrinsic-size:auto_3.25rem] [content-visibility:auto]">
      <time
        dateTime={new Date(entry.time).toISOString()}
        title={formatLogTimestamp(entry.time)}
        className="shrink-0 pt-px font-mono text-xs leading-5 text-muted-foreground tabular-nums"
      >
        {formatLogTime(entry.time)}
      </time>
      <Badge variant={VARIANT[entry.level]} className="mt-0.5 h-4.5 w-9 justify-center">
        {LEVEL_LABEL[entry.level]}
      </Badge>
      <div className="min-w-0 flex-1">
        <p className="text-sm leading-5 break-words">{entry.msg}</p>
        {entry.attrs.length > 0 && (
          <dl className="mt-1 flex flex-wrap gap-x-4 gap-y-0.5 text-xs leading-5">
            {describeFields(entry.attrs).map((f) => (
              <div key={f.key} className="flex max-w-full min-w-0 gap-1.5">
                <dt className="shrink-0 text-muted-foreground">{f.label}</dt>
                <dd
                  title={f.id ? `${f.value}（ID ${f.id}）` : f.value}
                  className={cn(
                    'min-w-0 truncate text-foreground/85',
                    f.mono && 'font-mono text-[11.5px]',
                    f.key === 'error' && 'text-destructive',
                  )}
                >
                  {f.value}
                </dd>
              </div>
            ))}
          </dl>
        )}
      </div>
    </div>
  )
})

/** What happened lately, as it happens. */
export function Logs() {
  const [level, setLevel] = useState<LevelFilter>('all')
  const [query, setQuery] = useState('')
  const [live, setLive] = useState(true)
  const logs = useQuery({
    queryKey: logKey,
    queryFn: live ? followLogs : fetchLogs,
    enabled: live,
    staleTime: 0,
    retry: (attempt, err) =>
      live &&
      attempt < 5 &&
      !isCode(err, Code.Unauthenticated) &&
      !isCode(err, Code.PermissionDenied),
  })

  // Disabling a query prevents future fetches but leaves an open stream running.
  useEffect(() => {
    if (!live) void queryClient.cancelQueries({ queryKey: logKey })
  }, [live])

  const trouble = logs.error ?? logs.failureReason
  const recorded = logs.data?.level ?? 'info'
  const entries = logs.data?.entries
  const shown = useMemo(() => filterLogs(entries ?? [], level, query), [entries, level, query])
  const filtered = level !== 'all' || query.trim() !== ''

  // Debug entries exist only when Mio records them; then "信息" hides them.
  const levels: Option<LevelFilter>[] = [
    { value: 'all', label: '全部' },
    ...(recorded === 'debug' ? [{ value: 'info' as const, label: '信息' }] : []),
    { value: 'warn', label: '警告' },
    { value: 'error', label: '错误' },
  ]

  return (
    <section className="grid grid-cols-1 gap-4">
      <Toolbar>
        <SearchInput
          value={query}
          onChange={setQuery}
          placeholder="搜索内容、配置、IP…"
          aria-label="搜索日志"
          className="min-w-48 flex-1 sm:max-w-xs"
        />
        <Segmented
          aria-label="级别"
          value={levels.some((o) => o.value === level) ? level : 'all'}
          onChange={setLevel}
          options={levels}
        />
        <div className="ml-auto flex items-center gap-3">
          {entries && (
            <span className="text-xs text-muted-foreground tabular-nums">
              {filtered && `${formatCount(shown.length)} / `}
              {formatCount(entries.length)} 条
            </span>
          )}
          <label className="flex items-center gap-2 text-[13px] text-muted-foreground">
            <Switch checked={live} onCheckedChange={setLive} />
            实时日志
          </label>
          {!live && (
            <Button
              variant="outline"
              size="sm"
              disabled={logs.isFetching}
              onClick={() => void logs.refetch()}
            >
              <RefreshCwIcon className={cn(logs.isFetching && 'animate-spin')} />
              刷新
            </Button>
          )}
        </div>
      </Toolbar>

      {trouble && (
        <div role="status" className="flex items-center gap-3 text-[13px] text-muted-foreground">
          {errorMessage(trouble)}
          {!logs.isError && '，正在重试'}
          {live && logs.isError && (
            <Button size="sm" variant="outline" onClick={() => void logs.refetch()}>
              重新连接
            </Button>
          )}
        </div>
      )}
      <Card className="overflow-hidden">
        {trouble && !entries ? (
          <Empty icon={<ScrollTextIcon />} title="无法加载日志" />
        ) : logs.isPending && logs.isFetching ? (
          <Loading className="py-10" />
        ) : shown.length === 0 ? (
          filtered ? (
            <Empty
              title="未找到匹配的日志"
              action={
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setLevel('all')
                    setQuery('')
                  }}
                >
                  清除筛选
                </Button>
              }
            />
          ) : (
            <Empty icon={<ScrollTextIcon />} title="暂无日志">
              记录订阅下载、设备请求、登录和发布等事件。
            </Empty>
          )
        ) : (
          <div className="divide-y divide-border/70">
            {shown.map((e, i) => {
              const prev = shown[i - 1]
              return (
                <Fragment key={e.seq}>
                  {(prev === undefined || !sameDay(prev.time, e.time)) && (
                    <div className="bg-muted/40 px-4 py-1.5 text-xs font-medium text-muted-foreground">
                      {dayLabel(e.time)}
                    </div>
                  )}
                  <LogRow entry={e} />
                </Fragment>
              )
            })}
          </div>
        )}
      </Card>
      <p className="text-xs leading-relaxed text-muted-foreground">
        最近 {formatCount(KEEP)} 条，仅保存在内存中，重启后清空。订阅和规则集地址仅记录域名。
        {recorded !== 'debug' && (
          <>
            当前记录「{LEVEL_LABEL[recorded]}」及以上级别，使用{' '}
            <code className="font-mono">-log-level debug</code> 启动可记录每次请求。
          </>
        )}
      </p>
    </section>
  )
}
