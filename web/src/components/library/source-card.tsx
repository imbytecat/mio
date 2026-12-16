import { GlobeIcon, ListIcon, MoreHorizontalIcon, RefreshCwIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { parseDocument } from 'yaml'

import { usageView } from '@/components/proxies/helpers'
import { Problems } from '@/components/proxies/section'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  Tooltip,
} from '@/components/ui/menu'
import { Card, Meter, Mono, Spinner } from '@/components/ui/misc'
import type { Diagnostic, Source, SourceKind, SourceState } from '@/lib/types'
import { cn, formatBytes, formatDate, maskURL, timeAgo } from '@/lib/utils'
import { str } from '@/lib/yaml'

import { downloadHint } from './model'

function StatusDot({ state }: { state: SourceState | undefined }) {
  if (!state || state.status === 'pending' || state.refreshing)
    return <Spinner className="size-3.5" />
  // Nodes written by hand have nothing to download.
  if (state.status === 'local') return null
  const tone =
    state.status === 'ok'
      ? 'tone-green'
      : state.status === 'stale'
        ? 'tone-amber'
        : state.status === 'error'
          ? 'tone-red'
          : 'tone-gray'
  return <span className={cn('tone-dot size-1.5 shrink-0 rounded-full', tone)} />
}

function StatusText({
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

function UsageBlock({ state }: { state: SourceState | undefined }) {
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

/** The names of a set's nodes, for a card's second line. */
export function nodeNames(nodes: string | undefined): string {
  if (!nodes) return ''
  const doc = parseDocument(nodes)
  const list: unknown = doc.toJSON()
  if (!Array.isArray(list)) return ''
  return list
    .map((n: unknown) =>
      n && typeof n === 'object' ? str((n as Record<string, unknown>)['name']) : '',
    )
    .filter(Boolean)
    .join('、')
}

/** Where a source's nodes come from, in a line. */
export function SourceOrigin({
  kind,
  source,
  slot = false,
}: {
  kind: SourceKind
  source: Source | undefined
  /** A shared profile left the provider for a source of this library. */
  slot?: boolean
}) {
  if (slot)
    return (
      <span className="truncate text-xs text-muted-foreground">
        分享来的配置，还没有选节点库里的订阅或节点
      </span>
    )
  if (!source) return <span className="truncate text-xs text-muted-foreground">节点库里没有它</span>
  if (kind === 'subscription') {
    return (
      <Mono className="truncate text-xs text-muted-foreground">
        {maskURL(source.url ?? '') || '未填写地址'}
      </Mono>
    )
  }
  const names = nodeNames(source.nodes)
  return (
    <span className="truncate text-xs text-muted-foreground" title={names}>
      {names || '还没有节点'}
    </span>
  )
}

/**
 * A subscription or a set of nodes: where its nodes come from, how many
 * there are and the traffic left.
 */
export function SourceCard({
  id,
  title,
  kind,
  origin,
  badge,
  state,
  refreshing,
  onRefresh,
  onOpen,
  menu,
  toggle,
  inactive = false,
  action,
  footer,
  problems = [],
  proxy,
}: {
  /** For revealing the card. */
  id: string
  title: string
  kind: SourceKind
  origin: ReactNode
  badge?: ReactNode
  state: SourceState | undefined
  refreshing: boolean
  onRefresh?: (() => void) | undefined
  onOpen: () => void
  menu: ReactNode
  /** A switch at the end of the title row. */
  toggle?: ReactNode
  /** Not in use where it is shown: the card says less. */
  inactive?: boolean
  /** What the card needs done, in place of its status and status dot. */
  action?: ReactNode
  footer?: ReactNode
  problems?: Diagnostic[]
  /** Whether a source of the library downloads through a proxy; undefined for others. */
  proxy?: boolean | undefined
}) {
  return (
    <Card
      data-provider={id}
      className={cn(
        'grid content-start gap-3 p-4',
        inactive && 'border border-dashed bg-transparent shadow-none',
      )}
    >
      <div className="flex items-start gap-2.5">
        <div className="mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground [&_svg]:size-3.5">
          {kind === 'subscription' ? <GlobeIcon /> : <ListIcon />}
        </div>
        <button type="button" onClick={onOpen} className="grid min-w-0 flex-1 gap-0.5 text-left">
          <span className="flex min-w-0 items-center gap-2">
            <span className="truncate font-medium">{title}</span>
            {!action && <StatusDot state={refreshing ? { status: 'pending', count: 0 } : state} />}
            {badge}
          </span>
          {origin}
        </button>
        <div className="flex shrink-0 items-center">
          {onRefresh && (
            <Tooltip content="立即更新">
              <Button
                variant="ghost"
                size="icon-xs"
                onClick={onRefresh}
                disabled={refreshing}
                aria-label="立即更新"
              >
                <RefreshCwIcon className={cn(refreshing && 'animate-spin')} />
              </Button>
            </Tooltip>
          )}
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon-xs" aria-label="更多操作">
                <MoreHorizontalIcon />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent>{menu}</DropdownMenuContent>
          </DropdownMenu>
          {toggle && <span className="ml-1.5 flex">{toggle}</span>}
        </div>
      </div>

      {action ?? (
        <div className="text-sm">
          <StatusText state={state} proxy={proxy} />
        </div>
      )}
      {!inactive && <UsageBlock state={state} />}

      {footer && (
        <div className="flex min-w-0 items-center gap-1.5 border-t pt-3 text-xs">{footer}</div>
      )}
      <Problems items={problems} />
    </Card>
  )
}
