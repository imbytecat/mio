import { Facts } from '@/components/ui/item'
import { Meter } from '@/components/ui/misc'
import { unavailable } from '@/lib/library'
import type { SourceState } from '@/lib/types'
import { cn, formatBytes, formatCount, formatDate, timeAgo } from '@/lib/utils'

import { downloadHint, usageView } from './subscription'

/** How many nodes a source has, how old they are and what is wrong with them. */
export function StatusText({
  state,
  proxy = false,
  saved = true,
}: {
  state: SourceState
  /** It is downloaded through one. */
  proxy?: boolean
  /** It is in the library, not only a preview. */
  saved?: boolean
}) {
  const { status, count, total = count, skipped, fetched, error } = state
  if (status === 'pending') return <>正在下载…</>
  const hint = downloadHint(error, { proxy, saved })
  if (unavailable(state)) {
    return (
      <>
        <span className="text-destructive">{error || '无法读取订阅'}</span>
        {hint && `。${hint}`}
      </>
    )
  }
  return (
    <Facts
      of={[
        `${formatCount(count)} 个节点${total > count ? `（共 ${formatCount(total)} 个）` : ''}`,
        !!skipped && <span className="text-warning">{formatCount(skipped)} 个无法使用</span>,
        fetched && `${timeAgo(fetched)}更新`,
        status === 'stale' && (
          <>
            <span className="text-warning">最近一次更新失败：{error}</span>
            {hint && `。${hint}`}
          </>
        ),
      ]}
    />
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
              ? `已于 ${formatDate(u.expire)} 到期`
              : `${formatDate(u.expire)} 到期 · ${days === 0 ? '今天' : `剩 ${days} 天`}`}
          </span>
        )}
      </div>
    </div>
  )
}
