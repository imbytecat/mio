import { useVirtualizer } from '@tanstack/react-virtual'
import { ArrowRightIcon, CheckIcon, CircleMinusIcon, RotateCcwIcon } from 'lucide-react'
import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { SearchInput } from '@/components/ui/input'
import { Segmented, Tooltip, type Option } from '@/components/ui/menu'
import { Spinner } from '@/components/ui/misc'
import type { PreviewNode } from '@/lib/types'
import { cn, finds, formatCount } from '@/lib/utils'

import { typeLabel } from './node'

type Tab = 'all' | 'kept' | 'dropped' | 'renamed'

/** Why a node is left out, see PreviewNode.dropped. */
const DROP_REASON: Record<NonNullable<PreviewNode['dropped']>, string> = {
  type: '协议已排除',
  exclude: '匹配排除规则',
  filter: '未匹配保留条件',
  dialer: '前置节点已排除',
}

/** Keep the source order stable while editing. The retained tab follows output order. */
export function comparisonRows(nodes: PreviewNode[], tab: Tab, search: string) {
  const rows = nodes.filter((n) => {
    if (tab === 'kept' && n.dropped) return false
    if (tab === 'dropped' && !n.dropped) return false
    if (tab === 'renamed' && (!n.original || n.dropped)) return false
    return finds(search, n.name, n.original, n.type, typeLabel(n.type), n.server)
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
  format,
}: {
  nodes: PreviewNode[]
  busy: boolean
  selection?: Selection
  message?: ReactNode
  format?: string | undefined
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
  const options: Option<Tab>[] = [
    { value: 'all', label: `全部 ${formatCount(nodes.length)}` },
    { value: 'kept', label: `保留 ${formatCount(nodes.length - dropped)}` },
    { value: 'dropped', label: `排除 ${formatCount(dropped)}` },
    { value: 'renamed', label: `重命名 ${formatCount(renamed)}` },
  ]
  const virtual = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scroller.current,
    getItemKey: (i) => rows[i]!.index,
    estimateSize: () => 62,
    overscan: 9,
  })
  const reset = () => scroller.current?.scrollTo({ top: 0 })
  // The row whose button was pressed last keeps it until the server has caught up. When the row
  // leaves the list, the one in its place takes over the focus.
  const [pressed, setPressed] = useState<{ name: string; at: number } | null>(null)
  useLayoutEffect(() => {
    if (!pressed || document.activeElement !== document.body) return
    const row = `[data-index="${Math.min(pressed.at, rows.length - 1)}"]`
    scroller.current?.querySelector<HTMLElement>(`${row} button`)?.focus()
  }, [rows, pressed])
  const columns = cn(
    'grid items-center gap-2 px-3',
    selection
      ? 'grid-cols-[minmax(0,1fr)_1rem_minmax(0,1fr)_2rem]'
      : 'grid-cols-[minmax(0,1fr)_1rem_minmax(0,1fr)]',
  )
  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden rounded-xl border bg-card">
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
          <span className="ml-auto text-xs text-muted-foreground tabular-nums" aria-live="polite">
            {search.trim()
              ? '匹配 ' + rows.length + ' 个'
              : '保留 ' + (nodes.length - dropped) + ' / ' + nodes.length}
          </span>
        </div>
        <SearchInput
          aria-label="搜索预览节点"
          placeholder="搜索节点名称、协议或服务器"
          value={search}
          onChange={(text) => {
            setSearch(text)
            reset()
          }}
        />
        <Segmented
          size="sm"
          aria-label="显示哪些节点"
          className="justify-self-start"
          value={tab}
          onChange={(next) => {
            setTab(next)
            reset()
          }}
          options={options}
        />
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
        <span>原始名称</span>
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
                  {selection && (!n.dropped || manual || pressed?.name === original) && (
                    <Tooltip content={label}>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        className="text-muted-foreground"
                        aria-label={label + ' ' + original}
                        onClick={() => {
                          setPressed({ name: original, at: item.index })
                          selection.toggle(original)
                        }}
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
