import { useMutation, useQuery } from '@tanstack/react-query'
import {
  ChevronDownIcon,
  GlobeIcon,
  LinkIcon,
  ListIcon,
  ListTreeIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  SquareCodeIcon,
  Trash2Icon,
  XIcon,
} from 'lucide-react'
import { useMemo, type ReactNode } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import {
  addSource,
  assignSource,
  dropSource,
  providersOf,
  setDialer,
  type Provider,
} from '@/components/library/model'
import { SourceCard, SourceOrigin } from '@/components/library/source-card'
import { sourcesChanged } from '@/components/library/source-sheet'
import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Switch,
} from '@/components/ui/menu'
import { api, errorMessage } from '@/lib/api'
import { request } from '@/lib/intent'
import { queryClient } from '@/lib/query'
import { referencesTo } from '@/lib/refs'
import type { Source } from '@/lib/types'
import { cn } from '@/lib/utils'
import { lineOf } from '@/lib/yaml'
import {
  apply,
  diagnosticsAt,
  docOf,
  undo,
  useDiagnostics,
  useDoc,
  useEditor,
} from '@/store/editor'

import { groupInfos, type GroupInfo } from './helpers'
import { SectionHeader } from './section'

function showInYAML(profileId: string | null, p: Provider) {
  const line = lineOf(useEditor.getState().text, p.node)
  navigate(`/p/${profileId}/yaml`)
  if (line) request({ kind: 'line', line })
}

const SYNTAX = 'YAML 有语法错误，请先在 YAML 页修复'

/** Which groups use a provider, or that none does. */
/** The groups a provider's nodes end up in. */
function GroupsLine({ name, groups }: { name: string; groups: GroupInfo[] }) {
  const inspection = useEditor((s) => s.inspection)
  const users = useMemo(() => {
    const draws = (g: GroupInfo) => g.allProviders || g.use.includes(name)
    const own = new Set(
      (inspection?.nodes ?? []).filter((n) => n.source === name).map((n) => n.name),
    )
    // Until its nodes are known, the groups that draw on it; then where they
    // are, past filters and the groups they connect through.
    if (!inspection || own.size === 0) return groups.filter(draws).map((g) => g.name)
    return groups
      .filter((g) => {
        const members = inspection.groups[g.name]?.members
        return members ? members.some((m) => own.has(m)) : draws(g)
      })
      .map((g) => g.name)
  }, [inspection, name, groups])
  if (users.length === 0)
    return <span className="truncate text-warning">没有策略组用它，节点到不了设备上</span>
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <span className="shrink-0 text-muted-foreground">用于</span>
      <span className="truncate" title={users.join('、')}>
        {users.join('、')}
      </span>
    </span>
  )
}

/** What a source a profile starts using joined, said after the fact. */
function joinedText(joined: string[], groups: GroupInfo[]): string {
  if (joined.length > 0) return `加入了策略组${joined.map((g) => `「${g}」`).join('')}`
  const all = groups.filter((g) => g.allProviders)
  if (all.length > 0) return `包含全部节点的 ${all.length} 个策略组会自动用上它`
  return '还没有策略组用它，到「策略组」页把它加进需要的组'
}

/** Makes the profile use a source; says what that did, or nothing when it could not. */
export function takeSource(src: Source): string | undefined {
  let said: string | undefined
  const ok = apply((d) => {
    const { joined } = addSource(d, src)
    said = joinedText(joined, groupInfos(d))
  }, `选用 ${src.name}`)
  if (!ok) toast.error(SYNTAX)
  return said
}

// The card says these itself.
const notUsed = (message: string) => message.includes('没有用在任何策略组里')
const noSource = (message: string) =>
  message.includes('还没有选用节点库里的') || message.includes('不在节点库里')

/** What the nodes of a provider connect through. */
function DialerControl({ provider, own }: { provider: Provider; own: string[] }) {
  const set = (dialer: string) => {
    const label = dialer ? `${provider.name} 经 ${dialer} 连接` : `${provider.name} 不用前置代理`
    if (!apply((d) => setDialer(d, provider.name, dialer), label)) toast.error(SYNTAX)
  }
  return (
    <span className="flex shrink-0 items-center">
      <OutboundPicker
        value={provider.dialer}
        onChange={set}
        include={['groups', 'proxies']}
        exclude={own}
        align="end"
        trigger={
          <Button
            variant="ghost"
            size="xs"
            className={cn('max-w-48', !provider.dialer && 'text-muted-foreground')}
          >
            <LinkIcon />
            <span className="truncate">
              {provider.dialer ? `经「${provider.dialer}」` : '前置代理'}
            </span>
          </Button>
        }
      />
      {provider.dialer && (
        <Button
          variant="ghost"
          size="icon-xs"
          className="text-muted-foreground"
          aria-label="不用前置代理"
          onClick={() => set('')}
        >
          <XIcon />
        </Button>
      )}
    </span>
  )
}

/** Gives a provider waiting for one a source of the library. */
function AssignSource({
  choices,
  onPick,
  onAdd,
}: {
  /** Sources of the library the profile does not use yet. */
  choices: Source[]
  onPick: (source: Source) => void
  onAdd: () => void
}) {
  return (
    // Not modal: a modal menu takes back the focus the sheet an item opens
    // gives its first field.
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger asChild>
        <Button size="sm" className="justify-self-start">
          选一个
          <ChevronDownIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="start"
        className="max-h-80 overflow-y-auto"
        onCloseAutoFocus={(e) => e.preventDefault()}
      >
        {choices.length > 0 && (
          <>
            <DropdownMenuLabel>节点库里的</DropdownMenuLabel>
            {choices.map((s) => (
              <DropdownMenuItem key={s.id} onSelect={() => onPick(s)}>
                {s.kind === 'subscription' ? <GlobeIcon /> : <ListIcon />}
                <span className="truncate">{s.name}</span>
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
          </>
        )}
        <DropdownMenuItem onSelect={onAdd}>
          <PlusIcon />
          添加节点…
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/**
 * The node library as one profile sees it: every source, switched on where
 * the profile uses it, with what its nodes connect through. First come the
 * providers a shared profile left for sources of this library.
 */
export function ProfileSources({
  onAdd,
  onEdit,
  onShowNodes,
}: {
  /**
   * Opens the sheet to add a source. `after` takes the saved one and says
   * what it did; without it, the profile uses it.
   */
  onAdd: (after?: (saved: Source) => string | undefined) => void
  onEdit: (source: Source) => void
  onShowNodes: (provider: string) => void
}) {
  const doc = useDoc()
  const profileId = useEditor((s) => s.profileId)
  const states = useEditor((s) => s.inspection?.providers)
  const nodes = useEditor((s) => s.inspection?.nodes)
  const diagnostics = useDiagnostics()
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  const providers = useMemo(() => providersOf(doc), [doc])
  const groups = useMemo(() => groupInfos(doc), [doc])
  const list = library.data ?? []
  const has = (id: string | null) => list.some((s) => s.id === id)
  // Slots of a shared profile, and sources the library no longer has.
  const waiting = providers.filter((p) => p.id === '' || (p.id && library.isSuccess && !has(p.id)))
  const usedBy = (src: Source) => providers.find((p) => p.id === src.id)
  const choices = list.filter((s) => !usedBy(s))
  const nodesOf = (provider: string) =>
    (nodes ?? []).filter((n) => n.source === provider).map((n) => n.name)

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
  const refreshing = (src: Source) =>
    (refresh.isPending && (refresh.variables ?? []).includes(src.id)) ||
    Boolean(src.state.refreshing)

  const drop = async (p: Provider) => {
    const current = docOf(useEditor.getState().text)
    const lists = groupInfos(current).filter((g) => g.use.includes(p.name))
    // Groups left with nothing to choose from.
    const emptied = lists.filter(
      (g) => !g.allProviders && !g.allProxies && g.proxies.length === 0 && g.use.length === 1,
    )
    // Nodes of it named in groups, rules and dialers, which then point nowhere.
    const named = nodesOf(p.name).filter((n) => referencesTo(current, n).length > 0)
    if (emptied.length > 0 || named.length > 0) {
      const ok = await confirm({
        title: `不再用「${p.name}」？`,
        description: (
          <>
            {lists.length > 0 &&
              `它会从策略组${lists.map((g) => `「${g.name}」`).join('')}里去掉。`}
            {emptied.length > 0 && (
              <span className="mt-2 block text-warning">
                {emptied.map((g) => `「${g.name}」`).join('')}之后就没有节点了。
              </span>
            )}
            {named.length > 0 && (
              <span className="mt-2 block text-warning">
                {named
                  .slice(0, 3)
                  .map((n) => `「${n}」`)
                  .join('')}
                {named.length > 3 ? ` 等 ${named.length} 个节点` : ''}
                在策略组、规则或前置代理里点名用到，去掉后要改掉这些地方才能发布。
              </span>
            )}
          </>
        ),
        confirm: '不再使用',
        destructive: true,
      })
      if (!ok) return
    }
    if (!apply((d) => dropSource(d, p.name), `不再使用 ${p.name}`)) {
      toast.error(SYNTAX)
      return
    }
    toast.success(`这份配置不再用「${p.name}」`, {
      description: '节点库里的它还在，其他配置照常使用',
      action: { label: '撤销', onClick: () => undo() },
    })
  }

  const assign = (p: Provider, s: Source) => {
    if (!apply((d) => assignSource(d, p.name, s.id), `给 ${p.name} 选用 ${s.name}`)) {
      toast.error(SYNTAX)
      return
    }
    toast.success(`「${p.name}」用上了节点库里的「${s.name}」`)
  }

  const remove = async (p: Provider) => {
    const ok = await confirm({
      title: `删除「${p.name}」？`,
      description: '策略组里对它的引用也会去掉。',
      confirm: '删除',
      destructive: true,
    })
    if (!ok) return
    if (!apply((d) => dropSource(d, p.name), `删除 ${p.name}`)) toast.error(SYNTAX)
  }

  const problemsOf = (name: string) =>
    diagnosticsAt(diagnostics, 'proxy-providers', name).filter((d) => !notUsed(d.message))

  const waitingCard = (p: Provider) => (
    <SourceCard
      key={p.name}
      id={p.name}
      title={p.name}
      kind="subscription"
      origin={
        <span className="truncate text-xs text-muted-foreground">
          {p.id === '' ? '分享来的配置，还没有选节点库里的订阅或节点' : '节点库里已经没有它了'}
        </span>
      }
      state={undefined}
      refreshing={false}
      onOpen={() => showInYAML(profileId, p)}
      menu={
        <>
          <DropdownMenuItem onSelect={() => showInYAML(profileId, p)}>
            <SquareCodeIcon />
            在 YAML 中查看
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem destructive onSelect={() => void remove(p)}>
            <Trash2Icon />
            删除
          </DropdownMenuItem>
        </>
      }
      action={
        <AssignSource
          choices={choices}
          onPick={(s) => assign(p, s)}
          onAdd={() =>
            onAdd((saved) => {
              assign(p, saved)
              return undefined
            })
          }
        />
      }
      footer={<GroupsLine name={p.name} groups={groups} />}
      problems={problemsOf(p.name).filter((d) => !noSource(d.message))}
    />
  )

  const card = (src: Source) => {
    const p = usedBy(src)
    const menu = (
      <>
        <DropdownMenuItem onSelect={() => onEdit(src)}>
          <PencilIcon />
          编辑
        </DropdownMenuItem>
        {p && (
          <>
            <DropdownMenuItem onSelect={() => onShowNodes(p.name)}>
              <ListTreeIcon />
              查看节点
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => showInYAML(profileId, p)}>
              <SquareCodeIcon />
              在 YAML 中查看
            </DropdownMenuItem>
          </>
        )}
      </>
    )
    const toggle = (
      <Switch
        checked={Boolean(p)}
        aria-label={p ? `不再用「${src.name}」` : `选用「${src.name}」`}
        onCheckedChange={(on) => {
          if (!on) {
            if (p) void drop(p)
            return
          }
          const said = takeSource(src)
          if (said) toast.success(`已选用「${src.name}」`, { description: said })
        }}
      />
    )
    return (
      <SourceCard
        key={src.id}
        id={p?.name ?? src.id}
        title={p?.name ?? src.name}
        kind={src.kind}
        origin={<SourceOrigin kind={src.kind} source={src} />}
        proxy={Boolean(src.proxy)}
        badge={
          p && p.name !== src.name ? (
            <span className="truncate text-xs text-muted-foreground">节点库里叫「{src.name}」</span>
          ) : undefined
        }
        state={p ? (states?.[p.name] ?? src.state) : src.state}
        refreshing={refreshing(src)}
        onRefresh={src.kind === 'subscription' ? () => refresh.mutate([src.id]) : undefined}
        onOpen={() => onEdit(src)}
        menu={menu}
        toggle={toggle}
        inactive={!p}
        footer={
          p ? (
            <>
              <GroupsLine name={p.name} groups={groups} />
              <span className="ml-auto" />
              <DialerControl provider={p} own={nodesOf(p.name)} />
            </>
          ) : undefined
        }
        problems={p ? problemsOf(p.name) : []}
      />
    )
  }

  const subscriptions = list.filter((s) => s.kind === 'subscription')
  const sets = list.filter((s) => s.kind === 'nodes')
  const used = subscriptions.filter((s) => usedBy(s))

  return (
    <>
      {/* What wants doing comes first: devices get no nodes from these. */}
      {waiting.length > 0 && (
        <Section
          title="待选用"
          count={waiting.length}
          description="分享来的配置只带着名称。给每个选一个你节点库里的订阅或节点，策略组和规则不用改。"
        >
          {waiting.map(waitingCard)}
        </Section>
      )}
      <section className="grid gap-6">
        <SectionHeader
          title="节点"
          description="打开开关就在这份配置里使用。订阅和自己的节点都存在节点库里，筛选、改名在那里设一次，所有配置共用。"
          actions={
            <>
              {used.length > 1 && (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => refresh.mutate(used.map((s) => s.id))}
                  disabled={refresh.isPending}
                >
                  <RefreshCwIcon className={cn(refresh.isPending && 'animate-spin')} />
                  全部更新
                </Button>
              )}
              <Button size="sm" onClick={() => onAdd()}>
                <PlusIcon />
                添加节点
              </Button>
            </>
          }
        />
        {subscriptions.length > 0 && (
          <Section title="订阅" count={subscriptions.length} small>
            {subscriptions.map(card)}
          </Section>
        )}
        {sets.length > 0 && (
          <Section title="自己的节点" count={sets.length} small>
            {sets.map(card)}
          </Section>
        )}
      </section>
    </>
  )
}

function Section({
  title,
  count,
  description,
  small = false,
  children,
}: {
  title: string
  count: number
  description?: string
  small?: boolean
  children: ReactNode[]
}) {
  return (
    <section className={cn('grid', small ? 'gap-3' : 'gap-4')}>
      {small ? (
        <h3 className="flex items-baseline gap-2 text-sm font-medium text-muted-foreground">
          {title}
          <span className="tabular">{count}</span>
        </h3>
      ) : (
        <SectionHeader title={title} count={count} description={description} />
      )}
      <div className="grid gap-3 md:grid-cols-2">{children}</div>
    </section>
  )
}
