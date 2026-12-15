import { useQuery } from '@tanstack/react-query'
import { RefreshCwIcon, ScrollTextIcon, SearchIcon, XIcon } from 'lucide-react'
import { Fragment, memo, useMemo, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Segmented, Switch, type Option } from '@/components/ui/menu'
import { Badge, Card, Empty, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import {
  KEEP,
  LEVEL_LABEL,
  dayLabel,
  describeField,
  filterLogs,
  formatLogTime,
  formatLogTimestamp,
  mergeLogs,
  sameDay,
  type LevelFilter,
} from '@/lib/logs'
import { queryClient } from '@/lib/query'
import type { LogEntry, LogLevel, LogPage } from '@/lib/types'
import { cn } from '@/lib/utils'

/** How often the page asks for new entries while following. */
const POLL_MS = 3000

/** Asks only for what is newer than the entries already here. */
async function fetchLogs(): Promise<LogPage> {
  const prev = queryClient.getQueryData<LogPage>(['logs'])
  const page = await api.logs(prev?.entries.at(-1)?.seq ?? 0)
  const entries = mergeLogs(prev?.entries ?? [], page.entries)
  if (prev && entries === prev.entries && prev.level === page.level) return prev
  return { level: page.level, entries }
}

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
        className="shrink-0 pt-px font-mono text-xs leading-5 text-muted-foreground tabular"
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
            {entry.attrs.map((a, i) => {
              const f = describeField(a)
              return (
                <div key={i} className="flex max-w-full min-w-0 gap-1.5">
                  <dt className="shrink-0 text-muted-foreground">{f.label}</dt>
                  <dd
                    title={a.value}
                    className={cn(
                      'min-w-0 truncate text-foreground/85',
                      f.mono && 'font-mono text-[11.5px]',
                      a.key === 'error' && 'text-destructive',
                    )}
                  >
                    {f.value}
                  </dd>
                </div>
              )
            })}
          </dl>
        )}
      </div>
    </div>
  )
})

function SearchBox({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <div className="relative min-w-48 flex-1 sm:max-w-xs">
      <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
      <input
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Escape' && value) {
            e.preventDefault()
            onChange('')
          }
        }}
        placeholder="搜索内容、配置、IP…"
        spellCheck={false}
        aria-label="搜索日志"
        className="h-8 w-full rounded-md border border-input bg-card pr-8 pl-8 text-sm shadow-xs outline-none placeholder:text-muted-foreground/70 focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25"
      />
      {value && (
        <button
          type="button"
          onClick={() => onChange('')}
          aria-label="清除搜索"
          className="absolute top-1/2 right-1.5 flex size-5 -translate-y-1/2 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground"
        >
          <XIcon className="size-3.5" />
        </button>
      )}
    </div>
  )
}

export function LogsPage() {
  const [level, setLevel] = useState<LevelFilter>('all')
  const [query, setQuery] = useState('')
  const [live, setLive] = useState(true)
  const logs = useQuery({
    queryKey: ['logs'],
    queryFn: fetchLogs,
    refetchInterval: live ? POLL_MS : false,
    refetchOnWindowFocus: live,
  })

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
    <div className="mx-auto grid max-w-5xl gap-4 px-4 py-6 md:px-6">
      <div className="min-w-0">
        <h2 className="text-sm font-medium">运行日志</h2>
        <p className="mt-0.5 text-[13px] leading-relaxed text-muted-foreground">
          最近 {KEEP}{' '}
          条，只保存在内存里，重启后清空。订阅和规则集的地址只记录域名，令牌和密码不会出现在日志里。
          {recorded !== 'debug' && (
            <>
              当前记录「{LEVEL_LABEL[recorded]}」及以上；用{' '}
              <code className="font-mono">-log-level debug</code> 启动可以看到每个请求。
            </>
          )}
        </p>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <SearchBox value={query} onChange={setQuery} />
        <Segmented
          value={levels.some((o) => o.value === level) ? level : 'all'}
          onChange={setLevel}
          options={levels}
        />
        <div className="ml-auto flex items-center gap-3">
          {entries && (
            <span className="text-xs text-muted-foreground tabular">
              {filtered ? `${shown.length} / ${entries.length} 条` : `${entries.length} 条`}
            </span>
          )}
          <label className="flex items-center gap-2 text-[13px] text-muted-foreground">
            <Switch checked={live} onCheckedChange={setLive} />
            自动刷新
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
      </div>

      <Card className="overflow-hidden">
        {logs.isPending ? (
          <div className="flex justify-center py-10">
            <Spinner />
          </div>
        ) : logs.isError && !entries ? (
          <p className="px-4 py-10 text-center text-sm text-muted-foreground">
            无法加载日志：{errorMessage(logs.error)}
          </p>
        ) : shown.length === 0 ? (
          filtered ? (
            <Empty
              title="没有匹配的日志"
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
            <Empty icon={<ScrollTextIcon />} title="还没有日志">
              下载订阅、设备拉取配置、登录和发布等事件会记录在这里。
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
    </div>
  )
}
