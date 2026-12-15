import { useMutation, useQuery } from '@tanstack/react-query'
import {
  AlertCircleIcon,
  BookMarkedIcon,
  GlobeIcon,
  ListChecksIcon,
  ListIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PencilLineIcon,
  PlusIcon,
  RefreshCwIcon,
  SearchIcon,
  Trash2Icon,
  XIcon,
} from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { toast } from 'sonner'

import { SectionHeader } from '@/components/proxies/section'
import { GeoSection } from '@/components/rulesets/geo'
import { BEHAVIOR, findsSet, intervalLabel, urlLabel } from '@/components/rulesets/model'
import { RuleSetSheet, ruleSetsChanged, type RuleSetTarget } from '@/components/rulesets/sheet'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { Dialog } from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Tooltip,
} from '@/components/ui/menu'
import { Badge, Card, Empty, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { useIntentOf } from '@/lib/intent'
import { queryClient } from '@/lib/query'
import type { RuleSet } from '@/lib/types'
import { cn, timeAgo } from '@/lib/utils'

const busy = (s: RuleSet) => s.state.status === 'pending' || Boolean(s.state.refreshing)
const n = (v: number) => v.toLocaleString('zh-CN')

function Status({ set, refreshing }: { set: RuleSet; refreshing: boolean }) {
  const st = set.state
  const skipped = st.skipped ? ` · ${n(st.skipped)} 行没用上` : ''
  if (refreshing || st.status === 'pending') {
    return (
      <span className="flex items-center gap-1.5 text-muted-foreground">
        <Spinner className="size-3" />
        正在下载
      </span>
    )
  }
  if (st.status === 'error') {
    return (
      <span className="flex min-w-0 items-center gap-1 text-destructive">
        <AlertCircleIcon className="size-3.5 shrink-0" />
        <span className="truncate">{st.error || '无法读取'}</span>
      </span>
    )
  }
  if (st.status === 'stale') {
    return (
      <Tooltip content={st.error}>
        <span className="truncate text-warning">
          {n(st.count)} 条 · 最近一次更新失败
          {st.fetched ? `，用的是 ${timeAgo(st.fetched)}的内容` : ''}
        </span>
      </Tooltip>
    )
  }
  return (
    <span className="truncate text-muted-foreground">
      {n(st.count)} 条{st.fetched ? ` · ${timeAgo(st.fetched)}更新` : ''}
      {skipped}
    </span>
  )
}

function Row({
  set,
  refreshing,
  onEdit,
  onPreview,
  onRefresh,
  onRemove,
}: {
  set: RuleSet
  refreshing: boolean
  onEdit: () => void
  onPreview: () => void
  onRefresh: () => void
  onRemove: () => void
}) {
  const remote = set.kind === 'remote'
  const used = set.users.length > 0
  return (
    <div data-ruleset={set.id} className="group flex items-center gap-3 px-4 py-3">
      <div className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground [&_svg]:size-4">
        {remote ? <GlobeIcon /> : <ListIcon />}
      </div>
      <button type="button" className="grid min-w-0 flex-1 gap-0.5 text-left" onClick={onEdit}>
        <span className="flex min-w-0 items-center gap-1.5">
          <span className="truncate font-medium">{set.name}</span>
          <Badge variant="secondary">{BEHAVIOR[set.behavior].label}</Badge>
          {remote && set.state.format && <Badge variant="outline">{set.state.format}</Badge>}
        </span>
        {set.note && <span className="truncate text-sm text-muted-foreground">{set.note}</span>}
        <span className="flex min-w-0 items-center gap-2 text-xs">
          {remote && (
            <span className="max-w-[45%] shrink-0 truncate text-muted-foreground" title={set.url}>
              {urlLabel(set.url ?? '')} · {intervalLabel(set.interval)}
            </span>
          )}
          <Status set={set} refreshing={refreshing} />
        </span>
      </button>
      <span
        className="hidden max-w-48 shrink-0 truncate text-xs text-muted-foreground md:block"
        title={used ? set.users.join('、') : undefined}
      >
        {used ? `用于${set.users.map((u) => `「${u}」`).join('')}` : '没有配置在用'}
      </span>
      <div className="flex shrink-0 items-center">
        {remote && (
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
          <DropdownMenuContent>
            <DropdownMenuItem onSelect={onEdit}>
              <PencilIcon />
              编辑
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={onPreview}>
              <ListChecksIcon />
              查看解析结果
            </DropdownMenuItem>
            {remote && (
              <DropdownMenuItem onSelect={onRefresh}>
                <RefreshCwIcon />
                立即更新
              </DropdownMenuItem>
            )}
            <DropdownMenuSeparator />
            <DropdownMenuItem destructive disabled={used} onSelect={onRemove}>
              <Trash2Icon />
              {used ? '有配置在用，不能删除' : '删除'}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </div>
  )
}

/** Every rule set, whichever profiles use them. */
export function RuleSetsPage() {
  const library = useQuery({
    queryKey: ['rulesets'],
    queryFn: api.ruleSets,
    // New lists download in the background.
    refetchInterval: (q) => (q.state.data?.some(busy) ? 1500 : false),
  })
  const [sheet, setSheet] = useState<RuleSetTarget | null>(null)
  const [query, setQuery] = useState('')
  const [opening, setOpening] = useState<string | null>(null)
  const list = library.data ?? []
  const found = list.filter((s) => findsSet(s, query))
  const remote = found.filter((s) => s.kind === 'remote')
  const manual = found.filter((s) => s.kind === 'manual')

  useIntentOf('ruleset', (i) => setOpening(i.id))
  useEffect(() => {
    if (!opening || !library.data) return
    setOpening(null)
    const set = library.data.find((s) => s.id === opening)
    if (set) setSheet({ set })
  }, [opening, library.data])

  const replace = (set: RuleSet) =>
    queryClient.setQueryData<RuleSet[]>(['rulesets'], (old) =>
      old?.map((s) => (s.id === set.id ? set : s)),
    )
  const refresh = useMutation({
    mutationFn: (ids: string[]) => Promise.all(ids.map((id) => api.refreshRuleSet(id))),
    onSuccess: (updated) => {
      updated.forEach(replace)
      ruleSetsChanged()
      const failed = updated.filter((s) => s.state.status === 'error' || s.state.status === 'stale')
      if (failed.length > 0) {
        toast.error(`更新失败：${failed.map((s) => s.name).join('、')}`, {
          description: failed[0]!.state.error,
        })
      } else {
        toast.success(updated.length === 1 ? '已更新' : `${updated.length} 个规则集合都已更新`)
      }
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  const refreshing = (id: string) => refresh.isPending && (refresh.variables ?? []).includes(id)

  const remove = async (set: RuleSet) => {
    const ok = await confirm({
      title: `删除规则集合「${set.name}」？`,
      description: '没有配置在用它，删除后不能恢复。',
      confirm: '删除',
      destructive: true,
    })
    if (!ok) return
    try {
      await api.deleteRuleSet(set.id)
      ruleSetsChanged()
      toast.success(`已删除「${set.name}」`)
    } catch (err) {
      toast.error(errorMessage(err))
    }
  }

  const add = (kind: 'remote' | 'manual') => setSheet({ set: null, start: { kind } })
  const rows = (sets: RuleSet[], empty: string) =>
    sets.length > 0 ? (
      <Card className="divide-y overflow-hidden">
        {sets.map((set) => (
          <Row
            key={set.id}
            set={set}
            refreshing={refreshing(set.id) || Boolean(set.state.refreshing)}
            onEdit={() => setSheet({ set })}
            onPreview={() => setSheet({ set, preview: true })}
            onRefresh={() => refresh.mutate([set.id])}
            onRemove={() => void remove(set)}
          />
        ))}
      </Card>
    ) : (
      <p className="rounded-xl border border-dashed px-4 py-3.5 text-sm text-muted-foreground">
        {query ? '没有匹配的规则集合。' : empty}
      </p>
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
          icon={<BookMarkedIcon />}
          title="规则库是空的"
          action={
            <div className="flex flex-wrap justify-center gap-2">
              <Button size="sm" onClick={() => add('remote')}>
                <PlusIcon />
                添加规则列表
              </Button>
              <Button size="sm" variant="outline" onClick={() => add('manual')}>
                <PencilLineIcon />
                自己写
              </Button>
            </div>
          }
        >
          规则集合是一组域名、IP 段或规则，每份配置的规则都从这里选用。geosite、geoip
          分类不用建集合，在规则页直接选。
        </Empty>
      </Card>
    )
  } else {
    const remoteAll = list.filter((s) => s.kind === 'remote')
    body = (
      <>
        <div className="relative max-w-sm">
          <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => e.key === 'Escape' && setQuery('')}
            placeholder="搜索名称、说明或地址"
            spellCheck={false}
            aria-label="搜索规则集合"
            className="h-8 w-full rounded-md border border-input bg-card pr-8 pl-8 text-sm shadow-xs outline-none placeholder:text-muted-foreground/70 focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25"
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery('')}
              className="absolute top-1/2 right-2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:bg-accent"
              aria-label="清除搜索"
            >
              <XIcon className="size-3.5" />
            </button>
          )}
        </div>
        <div className="grid gap-10">
          <section className="grid gap-4">
            <SectionHeader
              title="下载的列表"
              count={remote.length}
              description="网上的规则列表，Surge、Quantumult X、Clash 等格式都行。Mio 定时下载，转换成 Mihomo 的写法交给设备。"
              actions={
                <>
                  {remoteAll.length > 1 && (
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => refresh.mutate(remoteAll.map((s) => s.id))}
                      disabled={refresh.isPending}
                    >
                      <RefreshCwIcon className={cn(refresh.isPending && 'animate-spin')} />
                      全部更新
                    </Button>
                  )}
                  <Button size="sm" onClick={() => add('remote')}>
                    <PlusIcon />
                    添加规则列表
                  </Button>
                </>
              }
            />
            {rows(remote, '还没有下载的列表。')}
          </section>
          <section className="grid gap-4">
            <SectionHeader
              title="自己写的"
              count={manual.length}
              description="自己的域名、IP 段或规则，比如公司内网、常去的网站。"
              actions={
                <Button size="sm" variant="outline" onClick={() => add('manual')}>
                  <PencilLineIcon />
                  自己写
                </Button>
              }
            />
            {rows(manual, '还没有自己写的规则集合。')}
          </section>
        </div>
      </>
    )
  }

  return (
    <div className="mx-auto grid max-w-5xl gap-6 px-4 py-4 md:px-6">
      {body}
      <GeoSection />
      <Dialog open={sheet !== null} onOpenChange={(open) => !open && setSheet(null)}>
        {sheet && (
          <RuleSetSheet
            key={`${sheet.set?.id ?? '+'}:${sheet.start?.kind ?? ''}`}
            target={sheet}
            onDone={() => setSheet(null)}
          />
        )}
      </Dialog>
    </div>
  )
}
