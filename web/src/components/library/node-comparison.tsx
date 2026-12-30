import { useVirtualizer } from '@tanstack/react-virtual'
import { ArrowRightIcon, PowerIcon, PowerOffIcon } from 'lucide-react'
import { useLayoutEffect, useMemo, useRef, useState } from 'react'

import { Button } from '@/components/ui/button'
import { SearchInput } from '@/components/ui/input'
import { Segmented, Tooltip, type Option } from '@/components/ui/menu'
import { Mono, Off } from '@/components/ui/misc'
import { NothingToShow, Preview, PREVIEW_LIST, type PreviewFrame } from '@/components/ui/preview'
import type { PreviewNode } from '@/lib/types'
import { cn, finds, formatCount } from '@/lib/utils'

import { address, typeLabel } from './node'

type Tab = 'all' | 'kept' | 'dropped' | 'renamed'

/** The height of a row whose names take one line each. */
const ROW = 53

/** Why a node is left out, see PreviewNode.dropped, unless it is switched off. */
const DROP_REASON: Record<Exclude<NonNullable<PreviewNode['dropped']>, 'disabled'>, string> = {
  type: '协议已排除',
  exclude: '已排除',
  filter: '不在保留范围内',
  dialer: '前置代理已排除',
}

/** What comes of a node, unless it is taken as it is. */
function Outcome({
  node: { name, original, dropped },
  busy,
}: {
  node: PreviewNode
  busy: boolean
}) {
  if (dropped === 'disabled') return <Off />
  if (dropped && busy) return <span className="text-xs text-muted-foreground">正在更新…</span>
  if (dropped) return <span className="text-xs text-warning">{DROP_REASON[dropped]}</span>
  return (
    original && (
      <span className="flex min-w-0 flex-1 items-center gap-2">
        <ArrowRightIcon className="size-3.5 shrink-0 text-muted-foreground/60" />
        <span className="min-w-0 font-medium wrap-anywhere text-brand">{name}</span>
      </span>
    )
  )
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

/** Switches nodes off and on again, by the names they have in their source. */
export interface Switches {
  off: (name: string) => boolean
  toggle: (name: string) => void
}

export function NodeComparison({
  nodes,
  busy,
  switches,
  none = '暂无节点',
  doing = '正在更新…',
  ...frame
}: PreviewFrame & {
  nodes: PreviewNode[]
  busy: boolean
  switches?: Switches | undefined
  /** What to say while there are no nodes; nothing when the message says why. */
  none?: string | undefined
  /** What to say while there will be some soon. */
  doing?: string | undefined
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
    estimateSize: () => ROW,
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
  return (
    <Preview
      {...frame}
      title="节点预览"
      busy={busy}
      count={search.trim() ? `匹配 ${formatCount(rows.length)} 个` : undefined}
      controls={
        nodes.length > 0 && (
          <>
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
              aria-label="显示范围"
              className="justify-self-start"
              value={tab}
              onChange={(next) => {
                setTab(next)
                reset()
              }}
              options={options}
            />
          </>
        )
      }
    >
      <div ref={scroller} aria-busy={busy} className={PREVIEW_LIST}>
        {rows.length === 0 ? (
          <NothingToShow>
            {busy
              ? doing
              : nodes.length === 0
                ? none
                : search
                  ? '没有匹配的节点'
                  : tab === 'dropped'
                    ? '没有排除的节点'
                    : tab === 'renamed'
                      ? '没有重命名的节点'
                      : '没有保留的节点'}
          </NothingToShow>
        ) : (
          <div className="relative" style={{ height: virtual.getTotalSize() }}>
            {virtual.getVirtualItems().map((item) => {
              const n = rows[item.index]!
              const original = n.original ?? n.name
              const off = switches?.off(original) ?? false
              const label = off ? '启用' : '停用'
              const waiting = pressed?.name === original
              return (
                <div
                  key={item.key}
                  ref={virtual.measureElement}
                  data-index={item.index}
                  data-preview-node={n.index}
                  style={{ transform: 'translateY(' + item.start + 'px)' }}
                  className="absolute inset-x-0 top-0 flex min-h-13 items-center gap-3 border-b border-border/65 px-3 py-2 text-[13px] leading-5 hover:bg-muted/40"
                >
                  <div className="min-w-0 flex-1">
                    <p
                      className={cn('wrap-anywhere', (off || n.dropped) && 'text-muted-foreground')}
                    >
                      {original}
                    </p>
                    <p className="truncate text-xs text-muted-foreground" title={n.server}>
                      {typeLabel(n.type)}
                      {n.server && ' · '}
                      {n.server && <Mono className="text-xs">{address(n.server, n.port)}</Mono>}
                      {n.udp && ' · UDP'}
                    </p>
                  </div>
                  <Outcome node={off ? { ...n, dropped: 'disabled' } : n} busy={busy && waiting} />
                  {switches && (
                    <span className="-mr-1 size-8 shrink-0">
                      {(!n.dropped || off || waiting) && (
                        <Tooltip content={label}>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            className="text-muted-foreground"
                            aria-label={`${label}“${original}”`}
                            onClick={() => {
                              setPressed({ name: original, at: item.index })
                              switches.toggle(original)
                            }}
                          >
                            {off ? <PowerIcon /> : <PowerOffIcon />}
                          </Button>
                        </Tooltip>
                      )}
                    </span>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </div>
    </Preview>
  )
}
