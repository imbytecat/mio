import { useQuery } from '@tanstack/react-query'
import {
  BookMarkedIcon,
  GlobeIcon,
  ListIcon,
  ListPlusIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  Trash2Icon,
} from 'lucide-react'
import { useState } from 'react'
import { Redirect } from 'wouter'
import { navigate } from 'wouter/use-browser-location'

import { InUse } from '@/components/library/in-use'
import { RefreshAll } from '@/components/library/refresh-all'
import { useRuleSets } from '@/components/library/use-library'
import { GeoDatabases } from '@/components/rulesets/geo'
import { findsSet, KIND } from '@/components/rulesets/model'
import { Origin } from '@/components/rulesets/origin'
import { RuleSetSheet, USE, type RuleSetTarget } from '@/components/rulesets/sheet'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { DialogFor } from '@/components/ui/dialog'
import { SearchInput } from '@/components/ui/input'
import { Facts, Item, Items } from '@/components/ui/item'
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu, Tooltip } from '@/components/ui/menu'
import { Card, Empty, SectionHeader } from '@/components/ui/misc'
import { Page, Tabs, Toolbar } from '@/components/ui/page'
import { request, useIntentOf } from '@/lib/intent'
import { lastProfile } from '@/lib/last-profile'
import { queries } from '@/lib/query'
import type { RuleSet, RuleSetKind } from '@/lib/types'
import { formatCount, timeAgo } from '@/lib/utils'

function Status({ set, busy }: { set: RuleSet; busy: boolean }) {
  const { status, error, count, fetched } = set.state
  if (busy || status === 'pending') return <>正在下载…</>
  if (status === 'error') return <span className="text-destructive">{error || '无法读取'}</span>
  return (
    <Facts
      of={[
        `${formatCount(count)} 条`,
        fetched && `${timeAgo(fetched)}更新`,
        set.url && <Origin url={set.url} />,
        status === 'stale' && <span className="text-warning">最近一次更新失败：{error}</span>,
      ]}
    />
  )
}

function Row({
  set,
  busy,
  onUse,
  onEdit,
  onRefresh,
  onRemove,
}: {
  set: RuleSet
  busy: boolean
  /** Makes a rule of it, where there is a config for that. */
  onUse: (() => void) | undefined
  onEdit: () => void
  onRefresh: () => void
  onRemove: () => void
}) {
  const remote = set.kind === 'remote'
  const used = set.users.length > 0
  return (
    <Item
      icon={remote ? GlobeIcon : ListIcon}
      name={set.name}
      marks={
        set.note && (
          <span className="min-w-0 truncate text-xs text-muted-foreground max-sm:hidden">
            {set.note}
          </span>
        )
      }
      detail={<Status set={set} busy={busy} />}
      aside={
        used ? (
          <span title={set.users.join('、')}>用于 {set.users.join('、')}</span>
        ) : (
          !onUse && '未使用'
        )
      }
      onOpen={onEdit}
      actions={
        <>
          {!used && onUse && (
            <Button
              variant="ghost"
              size="xs"
              className="text-muted-foreground max-sm:hidden"
              onClick={onUse}
            >
              {USE}
            </Button>
          )}
          {remote && (
            <Tooltip content="立即更新">
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={onRefresh}
                disabled={busy}
                aria-label={`更新“${set.name}”`}
              >
                <RefreshCwIcon className={busy ? 'animate-spin' : ''} />
              </Button>
            </Tooltip>
          )}
          <MoreMenu label={`管理“${set.name}”`}>
            <DropdownMenuItem onSelect={onEdit}>
              <PencilIcon />
              编辑
            </DropdownMenuItem>
            {onUse && (
              <DropdownMenuItem onSelect={onUse}>
                <ListPlusIcon />
                {USE}
              </DropdownMenuItem>
            )}
            <DropdownMenuSeparator />
            <DropdownMenuItem destructive onSelect={onRemove}>
              <Trash2Icon />
              删除
            </DropdownMenuItem>
          </MoreMenu>
        </>
      }
    />
  )
}

const KINDS: RuleSetKind[] = ['remote', 'manual']

/** Every rule set, whichever profiles use them. */
function RuleSets() {
  const { library, refresh, refreshing, remove } = useRuleSets()
  const profile = lastProfile(useQuery(queries.profiles).data)
  const use =
    profile &&
    ((set: RuleSet) => {
      navigate(`/p/${profile.id}/rules`)
      request({ kind: 'add-rule', set: set.id })
    })
  const [sheet, setSheet] = useState<RuleSetTarget | null>(null)
  const [inUse, setInUse] = useState<RuleSet | null>(null)
  const [query, setQuery] = useState('')
  const list = library.data ?? []
  const found = list.filter((s) => findsSet(s, query))

  useIntentOf(
    'ruleset',
    ({ id }) => {
      const set = list.find((s) => s.id === id)
      if (set) setSheet({ set })
    },
    library.isSuccess,
  )

  const add = (
    <Button size="sm" onClick={() => setSheet({ set: null })}>
      <PlusIcon />
      添加规则集
    </Button>
  )
  return (
    <>
      {!library.data ? (
        <Awaiting of={library} className="py-16" />
      ) : list.length === 0 ? (
        <Card>
          <Empty icon={<BookMarkedIcon />} title="还没有规则集" action={add}>
            规则集是一组域名、IP 段或规则，所有配置都可以使用。
          </Empty>
        </Card>
      ) : (
        <>
          <Toolbar>
            <SearchInput
              value={query}
              onChange={setQuery}
              placeholder="搜索名称、备注或地址"
              aria-label="搜索规则集"
              className="mr-auto min-w-40 flex-1 sm:max-w-xs"
            />
            <RefreshAll entries={list.filter((s) => s.kind === 'remote')} refresh={refresh} />
            {add}
          </Toolbar>
          {KINDS.map((kind) => {
            const sets = found.filter((s) => s.kind === kind)
            return (
              sets.length > 0 && (
                <section key={kind} className="grid grid-cols-1 gap-3">
                  <SectionHeader title={KIND[kind]} count={sets.length} />
                  <Items>
                    {sets.map((set) => (
                      <Row
                        key={set.id}
                        set={set}
                        busy={refreshing(set)}
                        onUse={use && (() => use(set))}
                        onEdit={() => setSheet({ set })}
                        onRefresh={() => refresh.mutate([set.id])}
                        onRemove={() => (set.users.length > 0 ? setInUse(set) : void remove(set))}
                      />
                    ))}
                  </Items>
                </section>
              )
            )
          })}
          {found.length === 0 && (
            <p className="py-6 text-center text-sm text-muted-foreground">没有匹配的规则集</p>
          )}
        </>
      )}
      <DialogFor value={sheet} onClose={() => setSheet(null)}>
        {(target) => <RuleSetSheet target={target} onDone={() => setSheet(null)} onUse={use} />}
      </DialogFor>
      <DialogFor value={inUse} onClose={() => setInUse(null)}>
        {(set) => <InUse entry={set} page="rules" />}
      </DialogFor>
    </>
  )
}

const TABS = [
  { href: '/rulesets', label: '规则集' },
  { href: '/rulesets/geo', label: 'GEO 数据库' },
]

export function RuleSetsPage({ tab }: { tab: string | undefined }) {
  if (tab && tab !== 'geo') return <Redirect to="/rulesets" replace />
  return (
    <Page className="pt-3">
      <Tabs label="规则库" parts={TABS} active={tab ? '/rulesets/geo' : '/rulesets'} />
      {tab ? <GeoDatabases /> : <RuleSets />}
    </Page>
  )
}
