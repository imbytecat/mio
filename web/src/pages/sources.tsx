import {
  ChevronRightIcon,
  GlobeIcon,
  ServerIcon,
  LibraryBigIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  Trash2Icon,
} from 'lucide-react'
import { useState, useMemo, type ReactNode } from 'react'

import { formOf, readNodes, specOf } from '@/components/library/model'
import { typeLabel, address, type NodeSummary } from '@/components/library/node'
import { NodesPreview } from '@/components/library/preview'
import { RefreshAll } from '@/components/library/refresh-all'
import { SourceSheet } from '@/components/library/source-sheet'
import { StatusText, UsageBlock } from '@/components/library/source-status'
import { useLibrary } from '@/components/library/use-library'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { SearchInput } from '@/components/ui/input'
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu } from '@/components/ui/menu'
import { Card, Empty, Loading, SectionHeader } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { useIntentOf } from '@/lib/intent'
import { queries } from '@/lib/query'
import type { Source } from '@/lib/types'
import { cn, finds } from '@/lib/utils'

/** A source with the nodes written in it. */
interface Entry {
  src: Source
  nodes: NodeSummary[]
}

/** The places of the nodes a search finds in a source; null when it finds nothing there. */
function search({ src, nodes }: Entry, query: string): { all: boolean; at: number[] } | null {
  const all = finds(query, src.name)
  const at = [...nodes.keys()].filter((i) => {
    const { name, server, type } = nodes[i]!
    return all || finds(query, name, server, type, typeLabel(type))
  })
  return all || at.length > 0 ? { all, at } : null
}

/** The node library: every subscription and set of nodes, whichever profiles use them. */
export function SourcesPage() {
  const { library, refresh, refreshing, remove } = useLibrary(
    'sources',
    queries.sources,
    api.refreshSource,
    api.deleteSource,
  )
  // The source being edited; null while adding one.
  const [sheet, setSheet] = useState<{ source: Source | null; index?: number | undefined } | null>(
    null,
  )
  const [query, setQuery] = useState('')
  const entries = useMemo(
    () =>
      (library.data ?? []).map((src): Entry => ({
        src,
        nodes: readNodes(src.nodes ?? '').map((n) => n.summary),
      })),
    [library.data],
  )
  const found = entries.flatMap((entry) => {
    const hits = search(entry, query)
    return hits ? [{ ...entry, hits }] : []
  })

  const add = () => {
    setQuery('')
    setSheet({ source: null })
  }
  useIntentOf('add-nodes', add)

  let body: ReactNode
  if (library.isPending) {
    body = <Loading className="py-16" />
  } else if (library.isError) {
    body = <p className="text-sm text-destructive">{errorMessage(library.error)}</p>
  } else if (entries.length === 0) {
    body = (
      <Card className="shadow-none">
        <Empty
          icon={<LibraryBigIcon />}
          title="暂无节点"
          action={
            <Button size="sm" onClick={add}>
              <PlusIcon />
              添加节点
            </Button>
          }
        >
          添加订阅、单个节点，或导入分享链接。
        </Empty>
      </Card>
    )
  } else {
    body = (
      <>
        <SectionHeader
          title="全部节点"
          count={library.data.reduce((n, s) => n + s.state.count, 0)}
          description="全局资源"
          actions={
            <>
              <RefreshAll
                entries={library.data.filter((s) => s.kind === 'subscription')}
                refresh={refresh}
              />
              <Button size="sm" onClick={add}>
                <PlusIcon />
                添加节点
              </Button>
            </>
          }
        />
        <SearchInput
          value={query}
          onChange={setQuery}
          placeholder="搜索来源、自建节点或服务器"
          aria-label="搜索节点库"
        />
        {(['nodes', 'subscription'] as const).map((kind) => {
          const items = found.filter(({ src }) => src.kind === kind)
          return (
            items.length > 0 && (
              <section className="grid min-w-0 gap-2" key={kind}>
                <SectionHeader
                  title={kind === 'nodes' ? '自建节点' : '订阅'}
                  count={items.reduce((n, { src }) => n + src.state.count, 0) + ' 个节点'}
                />
                <div className="min-w-0 divide-y overflow-hidden rounded-xl border bg-card">
                  {items.map(({ src, nodes, hits }) => (
                    <LibraryRow
                      key={src.id}
                      src={src}
                      nodes={nodes}
                      hits={hits}
                      busy={refreshing(src)}
                      onRefresh={() => refresh.mutate([src.id])}
                      onEdit={(index) => setSheet({ source: src, index })}
                      onRemove={() => void remove(src)}
                    />
                  ))}
                </div>
              </section>
            )
          )
        })}
        {found.length === 0 && (
          <p className="text-center text-sm text-muted-foreground">未找到匹配的来源</p>
        )}
      </>
    )
  }

  return (
    <div className="mx-auto grid max-w-4xl grid-cols-1 gap-6 px-4 py-6 md:px-6">
      {body}
      <Dialog open={sheet !== null} onOpenChange={(open) => !open && setSheet(null)}>
        {sheet && (
          <SourceSheet
            key={sheet.source?.id ?? '+'}
            source={sheet.source}
            editIndex={sheet.index}
            onDone={() => setSheet(null)}
          />
        )}
      </Dialog>
    </div>
  )
}

function LibraryRow({
  src,
  nodes,
  hits,
  busy,
  onRefresh,
  onEdit,
  onRemove,
}: Entry & {
  hits: { all: boolean; at: number[] }
  busy: boolean
  onRefresh: () => void
  onEdit: (index?: number) => void
  onRemove: () => void
}) {
  const [expanded, setExpanded] = useState(false)
  const sub = src.kind === 'subscription'
  const single = !sub && nodes.length === 1 ? nodes[0] : undefined
  // Shows the nodes that were found, when it is not the source itself.
  const open = expanded || !hits.all
  const Icon = sub ? GlobeIcon : ServerIcon
  return (
    <article className="min-w-0">
      <div className="flex items-center gap-1.5 px-3 py-3 sm:px-4">
        <button
          type="button"
          className="flex min-w-0 flex-1 items-center gap-3 text-left"
          aria-expanded={single ? undefined : open}
          onClick={() => (single ? onEdit(0) : setExpanded(!expanded))}
        >
          <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-muted text-muted-foreground">
            <Icon className="size-4" />
          </span>
          <span className="grid min-w-0 flex-1 gap-1">
            <span className="flex min-w-0 items-center gap-1.5">
              <span className="truncate text-sm font-medium">{src.name}</span>
              {!single && (
                <ChevronRightIcon
                  className={cn(
                    'size-3.5 shrink-0 text-muted-foreground transition',
                    open && 'rotate-90',
                  )}
                />
              )}
            </span>
            <span className="truncate text-xs text-muted-foreground">
              {single ? (
                typeLabel(single.type) + ' · ' + address(single.server, single.port)
              ) : (
                <StatusText state={src.state} proxy={Boolean(src.proxy)} />
              )}
            </span>
          </span>
        </button>
        <span
          className="hidden max-w-44 truncate text-xs text-muted-foreground sm:block"
          title={src.users.join('、')}
        >
          {src.users.length > 0 ? '用于 ' + src.users.join('、') : '未使用'}
        </span>
        {sub && (
          <Button
            aria-label={'更新 ' + src.name}
            size="icon-sm"
            variant="ghost"
            disabled={busy}
            onClick={onRefresh}
          >
            <RefreshCwIcon className={busy ? 'animate-spin' : ''} />
          </Button>
        )}
        <Button
          size="icon-sm"
          aria-label={'编辑 ' + src.name}
          variant="ghost"
          onClick={() => onEdit(single && 0)}
        >
          <PencilIcon />
        </Button>
        <MoreMenu label={'管理 ' + src.name}>
          <DropdownMenuItem onSelect={() => onEdit()}>
            <PencilIcon />
            编辑共享设置
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem destructive disabled={src.users.length > 0} onSelect={onRemove}>
            <Trash2Icon />
            {src.users.length > 0 ? '已被配置引用，无法删除' : '从节点库删除'}
          </DropdownMenuItem>
        </MoreMenu>
      </div>
      {src.users.length > 0 && (
        <p className="truncate px-4 pb-2 text-xs text-muted-foreground sm:hidden">
          用于 {src.users.join('、')}
        </p>
      )}
      {src.state.usage && (
        <div className="px-4 pb-3">
          <UsageBlock state={src.state} />
        </div>
      )}
      {!single && open && (
        <div className="border-t bg-muted/20">
          {sub ? (
            <div className="h-80 p-3">
              <NodesPreview spec={specOf(formOf(src))} ready waiting="" />
            </div>
          ) : (
            <div className="max-h-80 divide-y overflow-y-auto">
              {hits.at.map((i) => {
                const { name, type, server, port } = nodes[i]!
                return (
                  <button
                    type="button"
                    key={i}
                    onClick={() => onEdit(i)}
                    className="flex w-full min-w-0 items-center gap-3 px-4 py-3 text-left text-sm hover:bg-muted sm:pl-16"
                  >
                    <span className="min-w-0 flex-1 truncate">{name}</span>
                    <span className="text-xs text-muted-foreground">{typeLabel(type)}</span>
                    <span className="hidden max-w-48 truncate font-mono text-xs text-muted-foreground sm:block">
                      {address(server, port)}
                    </span>
                    <ChevronRightIcon className="size-4 text-muted-foreground" />
                  </button>
                )
              })}
            </div>
          )}
        </div>
      )}
    </article>
  )
}
