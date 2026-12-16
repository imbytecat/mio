import { useQuery } from '@tanstack/react-query'
import {
  ChevronDownIcon,
  GlobeIcon,
  LinkIcon,
  ListIcon,
  ListTreeIcon,
  MoreHorizontalIcon,
  SlidersHorizontalIcon,
  PlusIcon,
  SquareCodeIcon,
  Trash2Icon,
  XIcon,
} from 'lucide-react'
import { useMemo, useState } from 'react'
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
import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
  DialogHeader,
  DialogFooter,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/menu'
import { Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { request } from '@/lib/intent'
import { referencesTo } from '@/lib/refs'
import type { Source } from '@/lib/types'
import { cn } from '@/lib/utils'
import { lineOf } from '@/lib/yaml'
import {
  apply,
  diagnosticsAt,
  docOf,
  undoAction,
  useDiagnostics,
  useDoc,
  useEditor,
} from '@/store/editor'

import { groupInfos, type GroupInfo } from './helpers'
import { RefineSheet } from './refine-sheet'
import { refinement, describe } from './refinement'
import { SectionHeader, Problems } from './section'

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
  if (users.length === 0) return <span className="truncate text-warning">暂未加入策略组</span>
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

export function ProfileSources({
  onAdd,
  onShowNodes,
  picking,
  onPicking,
}: {
  onAdd: (after?: (saved: Source) => string | undefined) => void
  onShowNodes: (name: string) => void
  picking: boolean
  onPicking: (open: boolean) => void
}) {
  const [editing, setEditing] = useState('')
  const [search, setSearch] = useState('')
  const [selected, setSelected] = useState<string[]>([])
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

  const chosen = providers.flatMap((p) => {
    const src = list.find((s) => s.id === p.id)
    return src ? [{ p, src }] : []
  })
  const provider = providers.find((p) => p.name === editing)
  const filtered = choices.filter((s) => s.name.toLowerCase().includes(search.trim().toLowerCase()))
  const picked = choices.filter((s) => selected.includes(s.id))
  const closePicker = () => {
    onPicking(false)
    setSelected([])
    setSearch('')
  }
  const takePicked = () => {
    if (
      !apply(
        (d) => {
          for (const src of picked) addSource(d, src)
        },
        '选用 ' + picked.map((s) => s.name).join('、'),
      )
    ) {
      toast.error(SYNTAX)
      return
    }
    closePicker()
    toast.success('已选用 ' + picked.length + ' 个来源', {
      description: '已写入草稿',
      action: undoAction(),
    })
  }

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
      action: undoAction(),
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
    <div
      key={p.name}
      data-provider={p.name}
      className="grid gap-2 rounded-xl border border-dashed p-4"
    >
      <div className="flex items-center gap-2">
        <div className="grid min-w-0 flex-1 gap-1">
          <strong className="truncate text-sm font-medium">{p.name}</strong>
          <span className="text-xs text-muted-foreground">
            {p.id === '' ? '等待选择来源' : '原来源已移除'}
          </span>
        </div>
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
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon-sm" aria-label={'管理 ' + p.name}>
              <MoreHorizontalIcon />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={() => showInYAML(profileId, p)}>
              <SquareCodeIcon />在 YAML 中查看
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem destructive onSelect={() => void remove(p)}>
              <Trash2Icon />
              从本配置移除
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <div className="flex text-xs">
        <GroupsLine name={p.name} groups={groups} />
      </div>
      <Problems items={problemsOf(p.name).filter((d) => !noSource(d.message))} />
    </div>
  )

  return (
    <>
      {waiting.length > 0 && (
        <section className="grid gap-3">
          <SectionHeader
            title="待关联来源"
            count={waiting.length}
            description="从节点库选择对应来源，沿用原有策略组和规则。"
          />
          {waiting.map(waitingCard)}
        </section>
      )}
      <section className="grid gap-4">
        <SectionHeader
          title="已选用"
          count={chosen.length + ' 个来源'}
          actions={
            <Button size="sm" onClick={() => onPicking(true)}>
              <PlusIcon />
              从节点库添加
            </Button>
          }
        />
        {library.isPending ? (
          <Spinner />
        ) : library.isError ? (
          <p className="text-destructive">{errorMessage(library.error)}</p>
        ) : chosen.length === 0 ? (
          <div className="rounded-xl border border-dashed p-8 text-center text-sm text-muted-foreground">
            还没有选用节点
          </div>
        ) : (
          <div className="grid min-w-0 divide-y rounded-xl border bg-card shadow-xs">
            {chosen.map(({ p, src }) => {
              const state = states?.[p.name] ?? src.state
              const detail = describe(refinement(p))
              const Icon = src.kind === 'subscription' ? GlobeIcon : ListIcon
              return (
                <div key={p.name} data-provider={p.name} className="grid min-w-0 gap-2.5 p-4">
                  <div className="flex min-w-0 items-center gap-2">
                    <button
                      className="flex min-w-0 flex-1 items-center gap-3 text-left"
                      onClick={() => setEditing(p.name)}
                    >
                      <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-brand/10 text-brand">
                        <Icon className="size-4" />
                      </span>
                      <span className="grid min-w-0 gap-0.5">
                        <span className="truncate text-sm font-medium">{p.name}</span>
                        <span className="truncate text-xs text-muted-foreground">
                          {src.name !== p.name ? src.name + ' · ' : ''}
                          {detail || '继承节点库设置'}
                        </span>
                      </span>
                    </button>
                    <Button
                      size="xs"
                      variant="ghost"
                      onClick={() => onShowNodes(p.name)}
                      className="tabular text-brand"
                    >
                      {state.status === 'pending' ? (
                        <Spinner />
                      ) : (
                        state.count + ' / ' + (state.total ?? src.state.count)
                      )}{' '}
                      <span className="hidden sm:inline">个节点</span>
                    </Button>
                    <Button variant="outline" size="sm" onClick={() => setEditing(p.name)}>
                      <SlidersHorizontalIcon />
                      精修
                    </Button>
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button size="icon-sm" variant="ghost" aria-label={'管理 ' + p.name}>
                          <MoreHorizontalIcon />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuItem onSelect={() => onShowNodes(p.name)}>
                          <ListTreeIcon />
                          查看节点
                        </DropdownMenuItem>
                        <DropdownMenuItem onSelect={() => showInYAML(profileId, p)}>
                          <SquareCodeIcon />在 YAML 中查看
                        </DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem destructive onSelect={() => void drop(p)}>
                          <Trash2Icon />
                          从本配置移除
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </div>
                  <div className="flex min-w-0 items-center justify-between gap-2 text-xs">
                    <GroupsLine name={p.name} groups={groups} />
                    <DialerControl provider={p} own={nodesOf(p.name)} />
                  </div>
                  {state.error && <p className="text-xs text-warning">{state.error}</p>}
                  <Problems items={problemsOf(p.name)} />
                </div>
              )
            })}
          </div>
        )}
      </section>
      <Dialog open={!!provider} onOpenChange={(open) => !open && setEditing('')}>
        {provider && (
          <RefineSheet
            key={provider.name}
            source={list.find((s) => s.id === provider.id)}
            provider={provider}
            onDone={() => setEditing('')}
          />
        )}
      </Dialog>
      <Dialog open={picking} onOpenChange={(open) => !open && closePicker()}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>从节点库添加</DialogTitle>
            <DialogDescription>多选要使用的来源。添加后仍会跟随订阅更新。</DialogDescription>
          </DialogHeader>
          {choices.length > 0 && (
            <Input
              placeholder="搜索订阅或自建节点"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          )}
          <div className="max-h-[45dvh] divide-y overflow-auto rounded-lg border">
            {filtered.map((s) => (
              <label
                key={s.id}
                className="flex cursor-pointer items-center gap-3 p-3 text-sm hover:bg-muted"
              >
                <input
                  type="checkbox"
                  className="size-4 accent-brand"
                  checked={selected.includes(s.id)}
                  onChange={(e) =>
                    setSelected(
                      e.target.checked ? [...selected, s.id] : selected.filter((id) => id !== s.id),
                    )
                  }
                />
                <span className="min-w-0 flex-1 truncate">{s.name}</span>
                <span className="text-xs text-muted-foreground">
                  {s.kind === 'subscription' ? '订阅' : '自建'} · {s.state.count} 个节点
                </span>
              </label>
            ))}
            {!filtered.length && (
              <p className="p-5 text-center text-sm text-muted-foreground">
                {library.isPending
                  ? '正在读取…'
                  : library.isError
                    ? errorMessage(library.error)
                    : choices.length
                      ? '没有匹配的来源'
                      : list.length
                        ? '已使用节点库中的全部来源'
                        : '节点库还是空的'}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button
              className="mr-auto"
              variant={choices.length ? 'ghost' : 'default'}
              onClick={() => {
                closePicker()
                onAdd()
              }}
            >
              <PlusIcon />
              新建并选用
            </Button>
            {choices.length > 0 && (
              <Button disabled={!picked.length} onClick={takePicked}>
                添加到本配置{picked.length ? ' · ' + picked.length : ''}
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
