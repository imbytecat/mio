import {
  AlertCircleIcon,
  BookMarkedIcon,
  GlobeIcon,
  ListChecksIcon,
  ListIcon,
  PencilIcon,
  PencilLineIcon,
  PlusIcon,
  RefreshCwIcon,
  Trash2Icon,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'

import { RefreshAll } from '@/components/library/refresh-all'
import { useLibrary } from '@/components/library/use-library'
import { GeoSection } from '@/components/rulesets/geo'
import { BEHAVIOR, findsSet, intervalLabel, urlLabel } from '@/components/rulesets/model'
import { RuleSetSheet, type RuleSetTarget } from '@/components/rulesets/sheet'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { SearchInput } from '@/components/ui/input'
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu, Tooltip } from '@/components/ui/menu'
import { Badge, Card, Empty, Loading, SectionHeader, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { useIntentOf } from '@/lib/intent'
import { queries } from '@/lib/query'
import type { RuleSet } from '@/lib/types'
import { cn, formatCount, quoted, timeAgo } from '@/lib/utils'

function Status({ set, refreshing }: { set: RuleSet; refreshing: boolean }) {
  const st = set.state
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
          {formatCount(st.count)} 条 · 最近一次更新失败
          {st.fetched ? `，使用 ${timeAgo(st.fetched)}的缓存` : ''}
        </span>
      </Tooltip>
    )
  }
  return (
    <span className="truncate text-muted-foreground">
      {formatCount(st.count)} 条{st.fetched ? ` · ${timeAgo(st.fetched)}更新` : ''}
      {!!st.skipped && ` · ${formatCount(st.skipped)} 行未导入`}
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
        {used ? `用于${quoted(set.users)}` : '未被引用'}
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
        <MoreMenu size="icon-xs">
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
            {used ? '已被配置引用，无法删除' : '删除'}
          </DropdownMenuItem>
        </MoreMenu>
      </div>
    </div>
  )
}

/** Every rule set, whichever profiles use them. */
export function RuleSetsPage() {
  const { library, refresh, refreshing, remove } = useLibrary(
    'rulesets',
    queries.ruleSets,
    api.refreshRuleSet,
    api.deleteRuleSet,
  )
  const [sheet, setSheet] = useState<RuleSetTarget | null>(null)
  const [query, setQuery] = useState('')
  const list = library.data ?? []
  const found = list.filter((s) => findsSet(s, query))
  const remote = found.filter((s) => s.kind === 'remote')
  const manual = found.filter((s) => s.kind === 'manual')

  useIntentOf(
    'ruleset',
    ({ id }) => {
      const set = list.find((s) => s.id === id)
      if (set) setSheet({ set })
    },
    library.isSuccess,
  )

  const add = (kind: 'remote' | 'manual') => setSheet({ set: null, start: { kind } })
  const rows = (sets: RuleSet[], empty: string) =>
    sets.length > 0 ? (
      <Card className="divide-y overflow-hidden">
        {sets.map((set) => (
          <Row
            key={set.id}
            set={set}
            refreshing={refreshing(set)}
            onEdit={() => setSheet({ set })}
            onPreview={() => setSheet({ set, preview: true })}
            onRefresh={() => refresh.mutate([set.id])}
            onRemove={() => void remove(set)}
          />
        ))}
      </Card>
    ) : (
      <p className="rounded-xl border border-dashed px-4 py-3.5 text-sm text-muted-foreground">
        {query ? '未找到匹配的规则集。' : empty}
      </p>
    )

  let body: ReactNode
  if (library.isPending) {
    body = <Loading className="py-16" />
  } else if (library.isError) {
    body = <p className="text-sm text-destructive">{errorMessage(library.error)}</p>
  } else if (list.length === 0) {
    body = (
      <Card className="shadow-none">
        <Empty
          icon={<BookMarkedIcon />}
          title="暂无规则集"
          action={
            <div className="flex flex-wrap justify-center gap-2">
              <Button size="sm" onClick={() => add('remote')}>
                <PlusIcon />
                添加远程规则集
              </Button>
              <Button size="sm" variant="outline" onClick={() => add('manual')}>
                <PencilLineIcon />
                新建规则集
              </Button>
            </div>
          }
        >
          添加远程规则集或新建自定义规则集，供多个配置引用。
        </Empty>
      </Card>
    )
  } else {
    body = (
      <>
        <SearchInput
          value={query}
          onChange={setQuery}
          placeholder="搜索名称、说明或地址"
          aria-label="搜索规则集"
          className="max-w-sm"
        />
        <div className="grid gap-10">
          <section className="grid gap-4">
            <SectionHeader
              title="远程规则集"
              count={remote.length}
              description="按设定的间隔自动更新。"
              actions={
                <>
                  <RefreshAll entries={list.filter((s) => s.kind === 'remote')} refresh={refresh} />
                  <Button size="sm" onClick={() => add('remote')}>
                    <PlusIcon />
                    添加远程规则集
                  </Button>
                </>
              }
            />
            {rows(remote, '暂无远程规则集。')}
          </section>
          <section className="grid gap-4">
            <SectionHeader
              title="自定义规则集"
              count={manual.length}
              actions={
                <Button size="sm" variant="outline" onClick={() => add('manual')}>
                  <PencilLineIcon />
                  新建规则集
                </Button>
              }
            />
            {rows(manual, '暂无自定义规则集。')}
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
