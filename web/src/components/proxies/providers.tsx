import { useQuery } from '@tanstack/react-query'
import {
  ChevronDownIcon,
  GlobeIcon,
  LinkIcon,
  ListIcon,
  ListTreeIcon,
  SlidersHorizontalIcon,
  PlusIcon,
  SquareCodeIcon,
  Trash2Icon,
  XIcon,
} from 'lucide-react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { toast } from 'sonner'

import { ProblemNotice } from '@/components/form/fields'
import { showInYaml } from '@/components/form/model'
import { readGroups, type GroupView } from '@/components/groups/model'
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
import { SearchInput } from '@/components/ui/input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  MoreMenu,
} from '@/components/ui/menu'
import { SectionHeader, Spinner } from '@/components/ui/misc'
import { errorMessage } from '@/lib/api'
import { queries } from '@/lib/query'
import { referencesTo } from '@/lib/refs'
import type { Source } from '@/lib/types'
import { cn, finds, quoted } from '@/lib/utils'
import {
  change,
  diagnosticsAt,
  docOf,
  undoAction,
  useDiagnostics,
  useDoc,
  useEditor,
} from '@/store/editor'

import { RefineSheet } from './refine-sheet'
import { refinement, describe } from './refinement'

/** The names devices get the nodes of a provider under, once they are known. */
const nodesOf = (provider: string): string[] =>
  (useEditor.getState().inspection?.nodes ?? [])
    .filter((n) => n.source === provider)
    .map((n) => n.name)

/** What a source a profile starts using joined, said after the fact. */
function joinedText(joined: string[], groups: GroupView[]): string {
  if (joined.length > 0) return `已加入策略组${quoted(joined)}`
  const all = groups.filter((g) => g.allProviders)
  if (all.length > 0) return `已自动加入 ${all.length} 个策略组`
  return '尚未关联策略组，可在「策略组」中添加该来源'
}

/** Makes the profile use a source; says what that did, or nothing when it could not. */
export function takeSource(src: Source): string | undefined {
  let said: string | undefined
  change(`选用 ${src.name}`, (d) => {
    const { joined } = addSource(d, src)
    said = joinedText(joined, readGroups(d))
  })
  return said
}

function assign({ name }: Provider, src: Source) {
  if (change(`将 ${name} 关联至 ${src.name}`, (d) => assignSource(d, name, src.id)))
    toast.success(`已将「${name}」关联至「${src.name}」`)
}

/** Stops the profile using a provider; asks first when that leaves something without nodes. */
async function drop({ name }: Provider) {
  const doc = docOf(useEditor.getState().text)
  const users = readGroups(doc).filter((g) => g.use.includes(name))
  const emptied = users.filter(
    (g) => !g.allProviders && !g.allProxies && g.proxies.length === 0 && g.use.length === 1,
  )
  // Its nodes that groups, rules and dialers name, which then point nowhere.
  const named = nodesOf(name).filter((n) => referencesTo(doc, n).length > 0)
  if (emptied.length > 0 || named.length > 0) {
    const ok = await confirm({
      title: `从当前配置移除「${name}」？`,
      description: (
        <>
          {users.length > 0 && `将同时从策略组${quoted(users.map((g) => g.name))}中移除该来源。`}
          {emptied.length > 0 && (
            <span className="mt-2 block text-warning">
              {quoted(emptied.map((g) => g.name))}将不再包含任何节点。
            </span>
          )}
          {named.length > 0 && (
            <span className="mt-2 block text-warning">
              {quoted(named.slice(0, 3))}
              {named.length > 3 && ` 等 ${named.length} 个节点`}
              仍被策略组、规则或前置代理引用。发布前请更新相关引用。
            </span>
          )}
        </>
      ),
      confirm: '移除',
      destructive: true,
    })
    if (!ok) return
  }
  if (change(`移除 ${name}`, (d) => dropSource(d, name)))
    toast.success(`已从当前配置移除「${name}」`, {
      description: '节点库和其他配置不受影响',
      action: undoAction(),
    })
}

/** The groups a provider's nodes end up in. */
function GroupsLine({ name, groups }: { name: string; groups: GroupView[] }) {
  const inspection = useEditor((s) => s.inspection)
  const users = useMemo(() => {
    const own = new Set(nodesOf(name))
    return groups
      .filter((g) => {
        // Until its nodes are known, the groups that draw on it; then where
        // they are, past filters and the groups they connect through.
        const members = own.size > 0 && inspection?.groups[g.name]?.members
        return members ? members.some((m) => own.has(m)) : g.allProviders || g.use.includes(name)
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

/** What the nodes of a provider connect through. */
function DialerControl({ provider: { name, dialer } }: { provider: Provider }) {
  const set = (to: string) =>
    change(to ? `${name} 的前置代理设为 ${to}` : `${name} 移除前置代理`, (d) =>
      setDialer(d, name, to),
    )
  return (
    <span className="flex shrink-0 items-center">
      <OutboundPicker
        value={dialer}
        onChange={set}
        include={['groups', 'proxies']}
        exclude={nodesOf(name)}
        align="end"
        trigger={
          <Button
            variant="ghost"
            size="xs"
            className={cn('max-w-48', !dialer && 'text-muted-foreground')}
          >
            <LinkIcon />
            <span className="truncate">{dialer ? `经「${dialer}」` : '前置代理'}</span>
          </Button>
        }
      />
      {dialer && (
        <Button
          variant="ghost"
          size="icon-xs"
          className="text-muted-foreground"
          aria-label="移除前置代理"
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
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="sm" className="justify-self-start">
          选择来源
          <ChevronDownIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-80 overflow-y-auto">
        {choices.length > 0 && (
          <>
            <DropdownMenuLabel>节点库</DropdownMenuLabel>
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

function ProviderMenu({ provider, children }: { provider: Provider; children?: ReactNode }) {
  return (
    <MoreMenu label={'管理 ' + provider.name}>
      {children}
      <DropdownMenuItem onSelect={() => showInYaml(provider.node)}>
        <SquareCodeIcon />在 YAML 中查看
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuItem destructive onSelect={() => void drop(provider)}>
        <Trash2Icon />
        从当前配置移除
      </DropdownMenuItem>
    </MoreMenu>
  )
}

/** Problems of a provider, besides those `shown` in another way. */
function ProviderProblems({ name, shown }: { name: string; shown: string[] }) {
  const problems = diagnosticsAt(useDiagnostics(), 'proxy-providers', name).filter(
    ({ code }) => !code || !shown.includes(code),
  )
  return problems.length > 0 && <ProblemNotice problems={problems} />
}

/** Lists the sources of the library to pick some for the profile. */
function SourcePicker({
  choices,
  onNew,
  onDone,
}: {
  /** Sources of the library the profile does not use yet. */
  choices: Source[]
  onNew: () => void
  onDone: () => void
}) {
  const library = useQuery(queries.sources)
  const [search, setSearch] = useState('')
  const [selected, setSelected] = useState<string[]>([])
  const found = choices.filter((s) => finds(search, s.name))
  const picked = choices.filter((s) => selected.includes(s.id))

  const take = () => {
    const taken = change('选用 ' + picked.map((s) => s.name).join('、'), (d) => {
      for (const src of picked) addSource(d, src)
    })
    if (!taken) return
    onDone()
    toast.success('已选用 ' + picked.length + ' 个来源', {
      description: '已写入草稿',
      action: undoAction(),
    })
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>从节点库添加</DialogTitle>
        <DialogDescription>可选择多个来源，订阅将自动更新。</DialogDescription>
      </DialogHeader>
      {choices.length > 0 && (
        <SearchInput
          placeholder="搜索订阅或自建节点"
          aria-label="搜索节点库"
          value={search}
          onChange={setSearch}
        />
      )}
      <div className="max-h-[45dvh] divide-y overflow-auto rounded-lg border">
        {found.map((s) => (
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
        {found.length === 0 && (
          <p className="p-5 text-center text-sm text-muted-foreground">
            {library.isPending
              ? '正在读取…'
              : library.isError
                ? errorMessage(library.error)
                : choices.length > 0
                  ? '未找到匹配的来源'
                  : library.data.length > 0
                    ? '已使用节点库中的全部来源'
                    : '节点库暂无可用来源'}
          </p>
        )}
      </div>
      <DialogFooter>
        <Button
          className="mr-auto"
          variant={choices.length > 0 ? 'ghost' : 'default'}
          onClick={onNew}
        >
          <PlusIcon />
          新建并添加
        </Button>
        {choices.length > 0 && (
          <Button disabled={picked.length === 0} onClick={take}>
            添加到当前配置{picked.length > 0 && ' · ' + picked.length}
          </Button>
        )}
      </DialogFooter>
    </>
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
  const doc = useDoc()
  const states = useEditor((s) => s.inspection?.providers)
  const library = useQuery(queries.sources)
  const providers = useMemo(() => providersOf(doc), [doc])
  const groups = useMemo(() => readGroups(doc), [doc])
  const list = library.data ?? []
  // Slots of a shared profile, and sources the library no longer has.
  const waiting = providers.filter(
    (p) => p.id === '' || (p.id && library.isSuccess && !list.some((s) => s.id === p.id)),
  )
  const chosen = providers.flatMap((p) => {
    const src = list.find((s) => s.id === p.id)
    return src ? [{ p, src }] : []
  })
  const choices = list.filter((s) => !providers.some((p) => p.id === s.id))

  const provider = providers.find((p) => p.name === editing)
  const gone = editing !== '' && !provider
  useEffect(() => {
    if (!gone) return
    toast.error(`「${editing}」已在其他地方移除或重命名，未写入草稿的设置已放弃`)
    setEditing('')
  }, [gone, editing])

  return (
    <>
      {waiting.length > 0 && (
        <section className="grid gap-3">
          <SectionHeader
            title="待关联来源"
            count={waiting.length}
            description="关联节点来源后将保留原有策略组和规则。"
          />
          {waiting.map((p) => (
            <div
              key={p.name}
              data-provider={p.name}
              className="grid gap-2 rounded-xl border border-dashed p-4"
            >
              <div className="flex items-center gap-2">
                <div className="grid min-w-0 flex-1 gap-1">
                  <strong className="truncate text-sm font-medium">{p.name}</strong>
                  <span className="text-xs text-muted-foreground">
                    {p.id === '' ? '待关联' : '原来源已移除'}
                  </span>
                </div>
                <AssignSource
                  choices={choices}
                  onPick={(src) => assign(p, src)}
                  onAdd={() =>
                    onAdd((saved) => {
                      assign(p, saved)
                      return undefined
                    })
                  }
                />
                <ProviderMenu provider={p} />
              </div>
              <div className="flex text-xs">
                <GroupsLine name={p.name} groups={groups} />
              </div>
              <ProviderProblems name={p.name} shown={['unused-source', 'missing-source']} />
            </div>
          ))}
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
            尚未添加节点
          </div>
        ) : (
          <div className="grid min-w-0 divide-y rounded-xl border bg-card shadow-xs">
            {chosen.map(({ p, src }) => {
              const state = states?.[p.name] ?? src.state
              const Icon = src.kind === 'subscription' ? GlobeIcon : ListIcon
              return (
                <div key={p.name} data-provider={p.name} className="grid min-w-0 gap-2.5 p-4">
                  <div className="flex min-w-0 items-center gap-2">
                    <button
                      type="button"
                      className="flex min-w-0 flex-1 items-center gap-3 text-left"
                      onClick={() => setEditing(p.name)}
                    >
                      <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-brand/10 text-brand">
                        <Icon className="size-4" />
                      </span>
                      <span className="grid min-w-0 gap-0.5">
                        <span className="truncate text-sm font-medium">{p.name}</span>
                        <span className="truncate text-xs text-muted-foreground">
                          {src.name !== p.name && src.name + ' · '}
                          {describe(refinement(p)) || '继承节点库设置'}
                        </span>
                      </span>
                    </button>
                    <Button
                      size="xs"
                      variant="ghost"
                      onClick={() => onShowNodes(p.name)}
                      className="tabular-nums text-brand"
                    >
                      {state.status === 'pending' ? (
                        <Spinner />
                      ) : (
                        `${state.count} / ${state.total ?? src.state.count}`
                      )}{' '}
                      <span className="hidden sm:inline">个节点</span>
                    </Button>
                    <Button variant="outline" size="sm" onClick={() => setEditing(p.name)}>
                      <SlidersHorizontalIcon />
                      节点设置
                    </Button>
                    <ProviderMenu provider={p}>
                      <DropdownMenuItem onSelect={() => onShowNodes(p.name)}>
                        <ListTreeIcon />
                        查看节点
                      </DropdownMenuItem>
                    </ProviderMenu>
                  </div>
                  <div className="flex min-w-0 items-center justify-between gap-2 text-xs">
                    <GroupsLine name={p.name} groups={groups} />
                    <DialerControl provider={p} />
                  </div>
                  {state.error && <p className="text-xs text-warning">{state.error}</p>}
                  <ProviderProblems name={p.name} shown={['unused-source']} />
                </div>
              )
            })}
          </div>
        )}
      </section>
      <Dialog open={!!provider} onOpenChange={(open) => !open && setEditing('')}>
        {provider && (
          <RefineSheet key={provider.name} provider={provider} onDone={() => setEditing('')} />
        )}
      </Dialog>
      <Dialog open={picking} onOpenChange={onPicking}>
        <DialogContent>
          <SourcePicker
            choices={choices}
            onNew={() => {
              onPicking(false)
              onAdd()
            }}
            onDone={() => onPicking(false)}
          />
        </DialogContent>
      </Dialog>
    </>
  )
}
