import { usageView } from '@/components/proxies/helpers'
import { Meter } from '@/components/ui/misc'
import type { SourceState } from '@/lib/types'
import { cn, formatBytes, formatDate, timeAgo } from '@/lib/utils'

import { downloadHint } from './model'

export function StatusText({
  state,
  proxy,
}: {
  state: SourceState | undefined
  proxy: boolean | undefined
}) {
  if (!state) return <span className="text-muted-foreground">等待检查…</span>
  if (state.status === 'pending')
    return <span className="text-muted-foreground">正在下载订阅…</span>
  // Hints point at the download settings, which only the library has.
  const hint = proxy === undefined ? null : downloadHint(state.error, proxy)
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
      <span className="text-foreground tabular">{state.count.toLocaleString('zh-CN')}</span> 个节点
      {total > state.count && `（筛选前 ${total.toLocaleString('zh-CN')} 个）`}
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

export function UsageBlock({ state }: { state: SourceState | undefined }) {
  const u = usageView(state?.usage)
  if (!u) return null
  const days = u.daysLeft
  return (
    <div className="grid gap-1.5">
      {u.ratio !== null && <Meter value={u.ratio} />}
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
        <span className="tabular">
          已用 {formatBytes(u.used)}
          {u.total > 0 ? ` / ${formatBytes(u.total)}` : ''}
        </span>
        {u.expire > 0 && days !== null && (
          <span
            className={cn(
              'tabular',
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
