import { Meter } from '@/components/ui/misc'
import type { SourceState } from '@/lib/types'
import { cn, formatBytes, formatCount, formatDate, timeAgo } from '@/lib/utils'

import { downloadHint, usageView } from './subscription'

export function StatusText({ state, proxy }: { state: SourceState; proxy: boolean }) {
  if (state.status === 'pending')
    return <span className="text-muted-foreground">正在下载订阅…</span>
  const hint = downloadHint(state.error, proxy)
  if (state.status === 'error') {
    return (
      <span className="text-destructive">
        {state.error || '无法读取订阅'}
        {hint && <span className="block text-xs text-muted-foreground">{hint}</span>}
      </span>
    )
  }
  const total = state.total ?? state.count
  return (
    <span className="text-muted-foreground">
      {state.format && <span>{state.format} · </span>}
      <span className="text-foreground tabular-nums">{formatCount(state.count)}</span> 个节点
      {total > state.count && `（筛选前 ${formatCount(total)} 个）`}
      {!!state.skipped && (
        <span className="text-warning"> · {formatCount(state.skipped)} 个无法使用</span>
      )}
      {state.fetched ? ` · ${timeAgo(state.fetched)}更新` : ''}
      {state.status === 'stale' && (
        <span className="text-warning"> · 最近一次更新失败：{state.error}</span>
      )}
      {state.status === 'stale' && hint && (
        <span className="block text-xs text-muted-foreground">{hint}</span>
      )}
    </span>
  )
}

export function UsageBlock({ state }: { state: SourceState }) {
  const u = usageView(state.usage)
  if (!u) return null
  const days = u.daysLeft
  return (
    <div className="grid gap-1.5">
      {u.ratio !== null && <Meter value={u.ratio} />}
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
        <span className="tabular-nums">
          已用 {formatBytes(u.used)}
          {u.total > 0 ? ` / ${formatBytes(u.total)}` : ''}
        </span>
        {u.expire > 0 && days !== null && (
          <span
            className={cn(
              'tabular-nums',
              days < 0 ? 'text-destructive' : days <= 7 ? 'text-warning' : '',
            )}
          >
            {days < 0
              ? `已于 ${formatDate(u.expire)}到期`
              : `${formatDate(u.expire)}到期 · ${days === 0 ? '今天' : `剩 ${days} 天`}`}
          </span>
        )}
      </div>
    </div>
  )
}
