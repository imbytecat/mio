import { useVirtualizer } from '@tanstack/react-virtual'
import { ArrowRightIcon, CheckIcon, CircleMinusIcon, RotateCcwIcon, SearchIcon } from 'lucide-react'
import { useMemo, useRef, useState, type ReactNode } from 'react'

import { DROP_REASON, typeLabel } from '@/components/proxies/helpers'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tooltip } from '@/components/ui/menu'
import { Spinner } from '@/components/ui/misc'
import type { PreviewNode } from '@/lib/types'
import { cn } from '@/lib/utils'

type Tab = 'all' | 'kept' | 'dropped' | 'renamed'

/** Keep the source order stable while editing. The retained tab follows output order. */
export function comparisonRows(nodes: PreviewNode[], tab: Tab, search: string) {
  const terms = search.trim().toLowerCase().split(/\s+/).filter(Boolean)
  const rows = nodes.filter((n) => {
    if (tab === 'kept' && n.dropped) return false
    if (tab === 'dropped' && !n.dropped) return false
    if (tab === 'renamed' && (!n.original || n.dropped)) return false
    if (!terms.length) return true
    const haystack = [n.name, n.original, n.type, typeLabel(n.type), n.server]
      .join(' ')
      .toLowerCase()
    return terms.every((term) => haystack.includes(term))
  })
  return tab === 'kept' ? rows : rows.sort((a, b) => a.index - b.index)
}

interface Selection {
  excluded: (name: string) => boolean
  toggle: (name: string) => void
}

export function NodeComparison({
  nodes,
  busy,
  selection,
  message,
  from = '原始名称',
  format,
  className,
}: {
  nodes: PreviewNode[]
  busy: boolean
  selection?: Selection
  message?: ReactNode
  from?: string
  format?: string | undefined
  className?: string
}) {
  const [tab, setTab] = useState<Tab>('all')
  const [search, setSearch] = useState('')
  const scroller = useRef<HTMLDivElement>(null)
  const rows = useMemo(() => comparisonRows(nodes, tab, search), [nodes, tab, search])
  const { dropped, renamed } = useMemo(() => {
    let dropped = 0,
      renamed = 0
    for (const n of nodes) {
      if (n.dropped) dropped++
      else if (n.original) renamed++
    }
    return { dropped, renamed }
  }, [nodes])
  const options = [
    ['all', '全部', nodes.length],
    ['kept', '保留', nodes.length - dropped],
    ['dropped', '排除', dropped],
    ['renamed', '重命名', renamed],
  ] as const
  const virtual = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scroller.current,
    getItemKey: (i) => rows[i]!.index,
    estimateSize: () => 62,
    overscan: 9,
  })
  const reset = () => scroller.current?.scrollTo({ top: 0 })
  const columns = cn(
    'grid items-center gap-2 px-3',
    selection
      ? 'grid-cols-[minmax(0,1fr)_1rem_minmax(0,1fr)_2rem]'
      : 'grid-cols-[minmax(0,1fr)_1rem_minmax(0,1fr)]',
  )
  return (
    <div
      className={cn(
        'flex h-full min-h-0 min-w-0 flex-col overflow-hidden rounded-xl border bg-card',
        className,
      )}
    >
      <div className="grid min-w-0 gap-3 p-3">
        <div className="flex items-center gap-2">
          <h3 className="text-sm font-semibold">节点预览</h3>
          {format && (
            <span
              className="truncate text-xs text-muted-foreground"
              aria-label={'输入格式 · ' + format}
            >
              {format}
            </span>
          )}
          {busy && <Spinner className="size-3.5 text-muted-foreground" />}
          <span className="ml-auto text-xs text-muted-foreground tabular" aria-live="polite">
            {search.trim()
              ? '匹配 ' + rows.length + ' 个'
              : '保留 ' + (nodes.length - dropped) + ' / ' + nodes.length}
          </span>
        </div>
        <div className="relative">
          <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            aria-label="搜索预览节点"
            type="search"
            className="h-8 pl-8 text-[13px]"
            placeholder="搜索节点名称、协议或服务器"
            value={search}
            onChange={(e) => {
              setSearch(e.target.value)
              reset()
            }}
          />
        </div>
        <div className="flex flex-wrap items-center gap-1" role="group" aria-label="预览范围">
          {options.map(([value, label, n]) => (
            <button
              type="button"
              key={value}
              aria-pressed={tab === value}
              className={cn(
                'flex items-center gap-1 rounded-md px-2 py-1.5 text-xs font-medium tabular transition-colors',
                tab === value ? 'bg-brand/10 text-brand' : 'text-muted-foreground hover:bg-muted',
              )}
              onClick={() => {
                setTab(value)
                reset()
              }}
            >
              {label}
              <span>{n}</span>
            </button>
          ))}
        </div>
      </div>
      {message && (
        <div className="max-h-32 overflow-auto border-t px-3 py-2 text-xs leading-relaxed">
          {message}
        </div>
      )}
      <div
        className={cn(
          columns,
          'border-y bg-muted/50 py-2 text-xs font-medium text-muted-foreground',
        )}
      >
        <span>{from}</span>
        <span />
        <span>处理结果</span>
        {selection && <span className="text-center">操作</span>}
      </div>
      <div
        ref={scroller}
        aria-busy={busy}
        className="min-h-0 flex-1 overflow-y-auto overscroll-contain"
      >
        {rows.length === 0 ? (
          <div className="grid min-h-20 place-items-center p-5 text-center text-sm text-muted-foreground">
            {busy
              ? '正在更新…'
              : search
                ? '未找到匹配的节点'
                : tab === 'dropped'
                  ? '未排除任何节点'
                  : tab === 'renamed'
                    ? '未重命名任何节点'
                    : tab === 'kept'
                      ? '无保留节点'
                      : '暂无节点'}
          </div>
        ) : (
          <div className="relative" style={{ height: virtual.getTotalSize() }}>
            {virtual.getVirtualItems().map((item) => {
              const n = rows[item.index]!
              const original = n.original ?? n.name
              const manual = selection?.excluded(original)
              const label = manual ? '取消排除' : '排除此节点'
              return (
                <div
                  key={item.key}
                  ref={virtual.measureElement}
                  data-index={item.index}
                  data-preview-node={n.index}
                  style={{ transform: 'translateY(' + item.start + 'px)' }}
                  className={cn(
                    columns,
                    'absolute inset-x-0 top-0 min-h-[62px] border-b border-border/65 py-2 text-[13px] leading-5 hover:bg-muted/40',
                    n.dropped && 'bg-warning/[0.055]',
                  )}
                >
                  <div className="min-w-0">
                    <p className="wrap-anywhere">{original}</p>
                    <p className="truncate text-xs text-muted-foreground" title={n.server}>
                      {typeLabel(n.type)}
                      {n.udp ? ' · UDP' : ''}
                    </p>
                  </div>
                  <ArrowRightIcon className="size-3.5 text-muted-foreground/60" />
                  {n.dropped ? (
                    <div className="grid gap-0.5">
                      <span className="text-xs font-medium text-amber-800 dark:text-amber-300">
                        已排除
                      </span>
                      <span className="text-xs text-muted-foreground">
                        {manual ? '手动排除' : DROP_REASON[n.dropped]}
                      </span>
                    </div>
                  ) : n.original ? (
                    <span className="font-medium wrap-anywhere text-brand">{n.name}</span>
                  ) : (
                    <span className="flex items-center gap-1 text-xs text-muted-foreground">
                      <CheckIcon className="size-3.5 text-success" />
                      保留原名
                    </span>
                  )}
                  {selection && (!n.dropped || manual) && (
                    <Tooltip content={label}>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        className="text-muted-foreground"
                        aria-label={label + ' ' + original}
                        disabled={busy}
                        onClick={() => selection.toggle(original)}
                      >
                        {manual ? <RotateCcwIcon /> : <CircleMinusIcon />}
                      </Button>
                    </Tooltip>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
