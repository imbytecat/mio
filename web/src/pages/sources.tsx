import { useMutation, useQuery } from '@tanstack/react-query'
import {
  ClipboardPasteIcon,
  LibraryBigIcon,
  PencilIcon,
  PencilLineIcon,
  PlusIcon,
  RefreshCwIcon,
  Trash2Icon,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'

import { SourceCard, SourceOrigin } from '@/components/library/source-card'
import {
  SourceSheet,
  sourcesChanged,
  type SheetTarget,
  type Start,
} from '@/components/library/source-sheet'
import { SectionHeader } from '@/components/proxies/section'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { Dialog } from '@/components/ui/dialog'
import { DropdownMenuItem, DropdownMenuSeparator } from '@/components/ui/menu'
import { Card, Empty, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { Source, SourceKind } from '@/lib/types'
import { cn } from '@/lib/utils'

const busy = (s: Source) => s.state.status === 'pending' || Boolean(s.state.refreshing)

/** Every subscription and set of nodes, whichever profiles use them. */
export function SourcesPage() {
  const library = useQuery({
    queryKey: ['sources'],
    queryFn: api.sources,
    // New subscriptions download in the background.
    refetchInterval: (q) => (q.state.data?.some(busy) ? 1500 : false),
  })
  const [sheet, setSheet] = useState<SheetTarget | null>(null)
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

  const add = (kind: SourceKind, start?: Start, url?: string) =>
    setSheet({ source: null, kind, ...(start ? { start } : {}), ...(url ? { url } : {}) })
  const edit = (src: Source, start?: Start) =>
    setSheet({ source: src, kind: src.kind, ...(start ? { start } : {}) })

  const card = (src: Source) => (
    <SourceCard
      key={src.id}
      id={src.id}
      title={src.name}
      kind={src.kind}
      origin={<SourceOrigin kind={src.kind} source={src} />}
      proxy={Boolean(src.proxy)}
      state={src.state}
      refreshing={refreshing(src.id) || Boolean(src.state.refreshing)}
      onRefresh={src.kind === 'subscription' ? () => refresh.mutate([src.id]) : undefined}
      onOpen={() => edit(src)}
      menu={
        <>
          <DropdownMenuItem onSelect={() => edit(src)}>
            <PencilIcon />
            编辑
          </DropdownMenuItem>
          {src.kind === 'nodes' && (
            <>
              <DropdownMenuItem onSelect={() => edit(src, 'paste')}>
                <ClipboardPasteIcon />
                粘贴分享链接
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => edit(src, 'write')}>
                <PencilLineIcon />
                手动填写节点
              </DropdownMenuItem>
            </>
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem
            destructive
            disabled={src.users.length > 0}
            onSelect={() => void remove(src)}
          >
            <Trash2Icon />
            {src.users.length > 0 ? '有配置在用，不能删除' : '删除'}
          </DropdownMenuItem>
        </>
      }
      footer={
        src.users.length > 0 ? (
          <>
            <span className="shrink-0 text-muted-foreground">用于</span>
            <span className="truncate" title={src.users.join('、')}>
              {src.users.map((u) => `「${u}」`).join('')}
            </span>
          </>
        ) : (
          <span className="text-muted-foreground">还没有配置在用</span>
        )
      }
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
          title="订阅库是空的"
          action={
            <div className="flex flex-wrap justify-center gap-2">
              <Button size="sm" onClick={() => add('subscription')}>
                <PlusIcon />
                添加订阅
              </Button>
              <Button size="sm" variant="outline" onClick={() => add('nodes', 'paste')}>
                <ClipboardPasteIcon />
                粘贴分享链接
              </Button>
              <Button size="sm" variant="outline" onClick={() => add('nodes', 'write')}>
                <PencilLineIcon />
                手动填写
              </Button>
            </div>
          }
        >
          机场的订阅和自己的节点都存在这里，每份配置按需选用。在这里改了筛选和改名，用到它的配置都跟着变。
        </Empty>
      </Card>
    )
  } else {
    body = (
      <>
        <section className="grid gap-4">
          <SectionHeader
            title="订阅"
            count={subscriptions.length}
            description="Mio 按各自的间隔在后台下载，没有配置在用的也一样，流量和到期时间随时可查。"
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
                <Button size="sm" onClick={() => add('subscription')}>
                  <PlusIcon />
                  添加订阅
                </Button>
              </>
            }
          />
          {subscriptions.length > 0 ? (
            <div className="grid gap-3 md:grid-cols-2">{subscriptions.map(card)}</div>
          ) : (
            <p className="rounded-xl border border-dashed px-4 py-3.5 text-sm text-muted-foreground">
              还没有订阅。
            </p>
          )}
        </section>
        <section className="grid gap-4">
          <SectionHeader
            title="手动节点"
            count={sets.length}
            description="自建的服务器或单独买的线路，按用途分组，不随订阅更新。"
            actions={
              <Button size="sm" variant="outline" onClick={() => add('nodes')}>
                <PlusIcon />
                新建一组
              </Button>
            }
          />
          {sets.length > 0 ? (
            <div className="grid gap-3 md:grid-cols-2">{sets.map(card)}</div>
          ) : (
            <p className="rounded-xl border border-dashed px-4 py-3.5 text-sm text-muted-foreground">
              还没有手动节点。
            </p>
          )}
        </section>
      </>
    )
  }

  return (
    <div className="mx-auto grid max-w-5xl gap-10 px-4 py-4 md:px-6">
      {body}
      <Dialog open={sheet !== null} onOpenChange={(open) => !open && setSheet(null)}>
        {sheet && (
          <SourceSheet
            key={`${sheet.kind}:${sheet.source?.id ?? '+'}:${sheet.url ?? ''}:${sheet.start ?? ''}`}
            target={sheet}
            onDone={() => setSheet(null)}
            onSubscribe={(url) => add('subscription', undefined, url)}
          />
        )}
      </Dialog>
    </div>
  )
}
