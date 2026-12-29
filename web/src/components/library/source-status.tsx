import { Facts } from '@/components/ui/item'
import { Dot, Meter, Off } from '@/components/ui/misc'
import { cacheOf, expired, OUTDATED, unavailable } from '@/lib/library'
import type { SourceState } from '@/lib/types'
import { cn, formatBytes, formatCount, formatDate, timeAgo } from '@/lib/utils'

import { downloadHint, usageView } from './subscription'

/** Says of a source in a config that it is switched off, there or for everyone. */
export const offMark = (here: boolean, source: { disabled?: boolean } | undefined) =>
  here ? <Off /> : source?.disabled && <Off>已在节点库停用</Off>

/** How many nodes a source has, of all there are when it leaves some out. */
export const nodeCount = ({ count, total = count }: SourceState) =>
  `${total > count ? `${formatCount(count)} / ` : ''}${formatCount(total)} 个节点`

/** How many nodes a source has, how old they are and what is wrong with them. */
export function StatusText({
  state,
  proxy = false,
  saved = true,
  busy = false,
}: {
  state: SourceState
  /** It is downloaded through one. */
  proxy?: boolean
  /** It is in the library, not only a preview. */
  saved?: boolean
  /** It is being downloaded again. */
  busy?: boolean
}) {
  const { status, count, total = count, skipped, fetched, error } = state
  if (status === 'pending' || (busy && unavailable(state))) return <>正在下载…</>
  // Nobody asked for it before it was switched off.
  if (status === 'disabled' && total === 0 && !fetched) return <>还没有下载</>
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
        nodeCount(state),
        !!skipped && <span className="text-warning">{formatCount(skipped)} 个无法使用</span>,
        busy ? '正在更新…' : fetched && `${timeAgo(fetched)}更新`,
        status === 'stale' && !busy && (
          <>
            <span className="text-warning">
              {OUTDATED}：{error}
            </span>
            {hint && `。${hint}`}
          </>
        ),
      ]}
    />
  )
}

/** The same in a word or two, to go beside its name. */
export function StatusNote({
  of: { url, state },
  off = state.status === 'disabled',
}: {
  of: { url?: string | undefined; state: SourceState }
  /** It is switched off, here or in the library. */
  off?: boolean
}) {
  const cache = cacheOf({ url, state })
  return (
    <span className="flex items-center gap-1.5">
      {cache && <Dot {...(off ? { tone: 'gray' } : cache)} />}
      {off ? (
        '已停用'
      ) : state.status === 'pending' ? (
        '正在下载…'
      ) : unavailable(state) ? (
        <span className="text-destructive">
          {state.status === 'missing' ? '没有来源' : '下载失败'}
        </span>
      ) : expired(state) ? (
        <span className="text-warning">已到期</span>
      ) : (
        `${formatCount(state.count)} 个节点`
      )}
    </span>
  )
}

/** The traffic and the time that are left of a subscription, for below its row. */
export function Usage({ state, className }: { state: SourceState; className?: string }) {
  const u = usageView(state.usage)
  if (!u) return null
  const days = u.daysLeft
  return (
    <div className={cn('grid gap-1.5 px-3 pb-3.5 sm:pr-4 sm:pl-(--inset)', className)}>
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
