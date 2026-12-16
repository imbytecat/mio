import { useMutation, useQuery } from '@tanstack/react-query'
import {
  ChevronRightIcon,
  MoreHorizontalIcon,
  GlobeIcon,
  ServerIcon,
  LibraryBigIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  Trash2Icon,
} from 'lucide-react'
import { useState, useMemo, type ReactNode } from 'react'
import { toast } from 'sonner'

import { readNodes, sourceSpec } from '@/components/library/model'
import { NodesPreview } from '@/components/library/preview'
import { StatusText, UsageBlock } from '@/components/library/source-card'
import { SourceSheet, sourcesChanged } from '@/components/library/source-sheet'
import { typeLabel, address } from '@/components/proxies/helpers'
import { SectionHeader } from '@/components/proxies/section'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from '@/components/ui/menu'
import { Card, Empty, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { useIntentOf } from '@/lib/intent'
import { queryClient } from '@/lib/query'
import type { Source } from '@/lib/types'
import { cn } from '@/lib/utils'

const busy = (s: Source) => s.state.status === 'pending' || Boolean(s.state.refreshing)

/** The node library: every subscription and set of nodes, whichever profiles use them. */
export function SourcesPage() {
  const library = useQuery({
    queryKey: ['sources'],
    queryFn: api.sources,
    staleTime: 0,
    // New subscriptions download in the background.
    refetchInterval: (q) => (q.state.data?.some(busy) ? 1500 : false),
  })
  // The source being edited; null while adding one.
  const [sheet, setSheet] = useState<{ source: Source | null; index?: number | undefined } | null>(
    null,
  )
  const [search, setSearch] = useState('')
  const q = search.toLowerCase().trim()
  const list = library.data ?? []
  const subscriptions = list.filter((s) => s.kind === 'subscription')
  const sets = list.filter((s) => s.kind === 'nodes')

  const replace = (src: Source) =>
    queryClient.setQueryData<Source[]>(['sources'], (old) =>
      old?.map((s) => (s.id === src.id ? src : s)),
    )
  const refresh = useMutation({
    mutationFn: (ids: string[]) => Promise.all(ids.map((id) => api.refreshSource(id))),
    onSuccess: (updated) => {
      updated.forEach(replace)
      sourcesChanged()
      const failed = updated.filter((s) => s.state.status === 'error' || s.state.status === 'stale')
      if (failed.length > 0) {
        toast.error(`更新失败：${failed.map((s) => s.name).join('、')}`, {
          description: failed[0]!.state.error,
        })
      } else {
        toast.success(updated.length === 1 ? '订阅已更新' : `${updated.length} 个订阅都已更新`)
      }
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  const refreshing = (id: string) => refresh.isPending && (refresh.variables ?? []).includes(id)

  const remove = async (src: Source) => {
    const ok = await confirm({
      title: `删除「${src.name}」？`,
      description: '没有配置在用它，删除后不能恢复。',
      confirm: '删除',
      destructive: true,
    })
    if (!ok) return
    try {
      await api.deleteSource(src.id)
      sourcesChanged()
      toast.success(`已删除「${src.name}」`)
    } catch (err) {
      toast.error(errorMessage(err))
    }
  }

  const add = () => {
    setSearch('')
    setSheet({ source: null })
  }
  const edit = (src: Source, index?: number) => setSheet({ source: src, index })
  useIntentOf('add-nodes', add)

  const card = (src: Source) => (
    <LibraryRow
      key={src.id}
      src={src}
      query={q}
      busy={refreshing(src.id) || busy(src)}
      onRefresh={() => refresh.mutate([src.id])}
      onEdit={(i) => edit(src, i)}
      onRemove={() => void remove(src)}
    />
  )

  let body: ReactNode
  if (library.isPending) {
    body = (
      <div className="flex justify-center py-16">
        <Spinner />
      </div>
    )
  } else if (library.isError) {
    body = <p className="text-sm text-destructive">{errorMessage(library.error)}</p>
  } else if (list.length === 0) {
    body = (
      <Card className="shadow-none">
        <Empty
          icon={<LibraryBigIcon />}
          title="节点库是空的"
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
          count={list.reduce((n, s) => n + s.state.count, 0)}
          description="全局资源"
          actions={
            <>
              {subscriptions.length > 1 && (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => refresh.mutate(subscriptions.map((s) => s.id))}
                  disabled={refresh.isPending}
                >
                  <RefreshCwIcon className={cn(refresh.isPending && 'animate-spin')} />
                  全部更新
                </Button>
              )}
              <Button size="sm" onClick={add}>
                <PlusIcon />
                添加节点
              </Button>
            </>
          }
        />
        <Input
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder="搜索来源、自建节点或服务器"
          aria-label="搜索节点库"
        />
        {[
          { title: '自建节点', items: sets },
          { title: '订阅', items: subscriptions },
        ].map(
          ({ title, items }) =>
            items.length > 0 && (
              <section className="grid min-w-0 gap-2 has-[.library-list:empty]:hidden" key={title}>
                <SectionHeader
                  title={title}
                  count={items.reduce((sum, s) => sum + s.state.count, 0) + ' 个节点'}
                />
                <div className="library-list min-w-0 divide-y overflow-hidden rounded-xl border bg-card">
                  {items.map(card)}
                </div>
              </section>
            ),
        )}
        {q && (
          <p className="hidden text-center text-sm text-muted-foreground [div:not(:has(.library-entry))>_&]:block">
            没有匹配的来源
          </p>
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
  query,
  busy,
  onRefresh,
  onEdit,
  onRemove,
}: {
  src: Source
  query: string
  busy: boolean
  onRefresh: () => void
  onEdit: (index?: number) => void
  onRemove: () => void
}) {
  const sub = src.kind === 'subscription'
  const nodes = useMemo(() => readNodes(src.nodes ?? ''), [src.nodes])
  const [expanded, setExpanded] = useState(false)
  const single = !sub && nodes.length === 1
  const first = nodes[0]?.summary
  const matches = src.name.toLowerCase().includes(query)
  const visible = nodes.flatMap(({ summary }, i) =>
    matches ||
    [summary.name, summary.server, summary.type, typeLabel(summary.type)].some((v) =>
      v.toLowerCase().includes(query),
    )
      ? [{ ...summary, i }]
      : [],
  )
  if (!matches && !visible.length) return null
  const open = expanded || (!matches && !!visible.length)
  const Icon = sub ? GlobeIcon : ServerIcon
  return (
    <article className="library-entry min-w-0">
      <div className="flex items-center gap-1.5 px-3 py-3 sm:px-4">
        <button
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
              {single && first ? (
                typeLabel(first.type) + ' · ' + address(first.server, first.port)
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
          {src.users.length ? '用于 ' + src.users.join('、') : '未使用'}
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
          onClick={() => onEdit(single ? 0 : undefined)}
        >
          <PencilIcon />
        </Button>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button size="icon-sm" aria-label={'管理 ' + src.name} variant="ghost">
              <MoreHorizontalIcon />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={() => onEdit()}>
              <PencilIcon />
              编辑共享设置
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem destructive disabled={src.users.length > 0} onSelect={onRemove}>
              <Trash2Icon />
              {src.users.length ? '有配置在用，不能删除' : '从节点库删除'}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      {!!src.users.length && (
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
              <NodesPreview spec={sourceSpec(src)} ready waiting="" />
            </div>
          ) : (
            <div className="max-h-80 divide-y overflow-y-auto">
              {visible.map((n) => (
                <button
                  key={n.i}
                  onClick={() => onEdit(n.i)}
                  className="flex w-full min-w-0 items-center gap-3 px-4 py-3 text-left text-sm hover:bg-muted sm:pl-16"
                >
                  <span className="min-w-0 flex-1 truncate">{n.name}</span>
                  <span className="text-xs text-muted-foreground">{typeLabel(n.type)}</span>
                  <span className="hidden max-w-48 truncate font-mono text-xs text-muted-foreground sm:block">
                    {address(n.server, n.port)}
                  </span>
                  <ChevronRightIcon className="size-4 text-muted-foreground" />
                </button>
              ))}
            </div>
          )}
        </div>
      )}
    </article>
  )
}
