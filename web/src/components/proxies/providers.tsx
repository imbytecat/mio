import { useMutation, useQuery } from '@tanstack/react-query'
import {
  ArchiveRestoreIcon,
  ChevronDownIcon,
  ClipboardPasteIcon,
  GlobeIcon,
  LibraryBigIcon,
  ListIcon,
  ListTreeIcon,
  PencilIcon,
  PencilLineIcon,
  PlusIcon,
  RefreshCwIcon,
  SquareCodeIcon,
  Trash2Icon,
  UnlinkIcon,
} from 'lucide-react'
import { useMemo, type ReactNode } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import {
  assignSource,
  kindOf,
  moveToLibrary,
  providersOf,
  specFromProvider,
  type Provider,
} from '@/components/library/model'
import { unused } from '@/components/library/picker'
import { SourceCard, SourceOrigin } from '@/components/library/source-card'
import { sourcesChanged, type Start } from '@/components/library/source-sheet'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/menu'
import { Mono } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { request } from '@/lib/intent'
import { providerUsers, removeProviderUse } from '@/lib/refs'
import type { Source, SourceKind } from '@/lib/types'
import { cn, maskURL } from '@/lib/utils'
import { lineOf, mapOf } from '@/lib/yaml'
import {
  apply,
  diagnosticsAt,
  docOf,
  refreshInspection,
  setInspection,
  useDiagnostics,
  useDoc,
  useEditor,
} from '@/store/editor'

import { groupInfos, type GroupInfo } from './helpers'
import { SectionHeader } from './section'

type LibraryProvider = Extract<Provider, { kind: 'library' }>
type RawProvider = Extract<Provider, { kind: 'raw' }>

function showInYAML(profileId: string | null, p: Provider) {
  const line = lineOf(useEditor.getState().text, p.node)
  navigate(`/p/${profileId}/yaml`)
  if (line) request({ kind: 'line', line })
}

/** Which groups use a provider, or a hint that none does. */
function GroupsFooter({
  name,
  groups,
  onJoin,
}: {
  name: string
  groups: GroupInfo[]
  onJoin?: (() => void) | undefined
}) {
  const users = groups.filter((g) => g.allProviders || g.use.includes(name)).map((g) => g.name)
  if (users.length > 0) {
    return (
      <>
        <span className="shrink-0 text-muted-foreground">用于</span>
        <span className="truncate" title={users.join('、')}>
          {users.join('、')}
        </span>
      </>
    )
  }
  return (
    <>
      <span className="text-warning">没有策略组在用它，节点不会出现在客户端里</span>
      {onJoin && (
        <Button variant="link" size="xs" className="ml-auto h-auto px-0" onClick={onJoin}>
          加入策略组
        </Button>
      )}
    </>
  )
}

// The footer already says this.
const notUsed = (message: string) => message.includes('没有被任何策略组使用')
// An unassigned card says this.
const noSource = (message: string) =>
  message.includes('还没有指定订阅') || message.includes('不在订阅库里')

/** Gives a provider a source: one of the library, or a new one. */
function AssignSource({
  choices,
  onPick,
  onFill,
}: {
  /** Sources of the library the profile does not use yet. */
  choices: Source[]
  onPick: (source: Source) => void
  onFill: (kind: SourceKind) => void
}) {
  return (
    // Not modal: a modal menu takes back the focus the sheet an item opens
    // gives its first field.
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger asChild>
        <Button size="sm" className="justify-self-start">
          指定订阅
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
            <DropdownMenuLabel>订阅库里的</DropdownMenuLabel>
            {choices.map((s) => (
              <DropdownMenuItem key={s.id} onSelect={() => onPick(s)}>
                {s.kind === 'subscription' ? <GlobeIcon /> : <ListIcon />}
                <span className="truncate">{s.name}</span>
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
          </>
        )}
        <DropdownMenuItem onSelect={() => onFill('subscription')}>
          <PlusIcon />
          添加订阅
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onFill('nodes')}>
          <PencilLineIcon />
          新建一组手动节点
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/**
 * The subscriptions and sets of nodes a profile uses from the library, the
 * providers a shared profile left for them, and the providers an imported
 * config wrote into itself.
 */
export function ProfileSources({
  onAdd,
  onEdit,
  onFill,
  onShowNodes,
  onPick,
}: {
  onAdd: (kind: SourceKind, start?: Start) => void
  onEdit: (provider: string, source: Source, start?: Start) => void
  /** Adds a source for a provider that has none. */
  onFill: (provider: string, kind: SourceKind) => void
  onShowNodes: (name: string) => void
  /** Opens the library to add what the profile does not use yet; null when it uses everything. */
  onPick: (() => void) | null
}) {
  const doc = useDoc()
  const profileId = useEditor((s) => s.profileId)
  const states = useEditor((s) => s.inspection?.providers)
  const diagnostics = useDiagnostics()
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  const providers = useMemo(() => providersOf(doc), [doc])
  const groups = useMemo(() => groupInfos(doc), [doc])
  const sourceOf = (p: LibraryProvider) => library.data?.find((s) => s.id === p.id)

  const refs = providers.filter((p): p is LibraryProvider => p.kind === 'library')
  // Slots of a shared profile, and sources the library no longer has.
  const assigned = (p: LibraryProvider) =>
    p.id !== '' && (!library.isSuccess || Boolean(sourceOf(p)))
  const unassigned = refs.filter((p) => !assigned(p))
  const subscriptions = refs.filter(
    (p) => assigned(p) && kindOf(p, library.data) === 'subscription',
  )
  const sets = refs.filter((p) => assigned(p) && kindOf(p, library.data) === 'nodes')
  const raw = providers.filter((p): p is RawProvider => p.kind === 'raw')
  const choices = unused(library.data, new Set(refs.map((p) => p.id)))

  const refresh = useMutation({
    mutationFn: (names: string[]) => api.refresh(useEditor.getState().text, { proxies: names }),
    onSuccess: (inspection, names) => {
      setInspection(inspection)
      void library.refetch()
      const failed = names.filter((n) => {
        const s = inspection.providers[n]?.status
        return s === 'error' || s === 'stale'
      })
      if (failed.length > 0) {
        toast.error(`更新失败：${failed.join('、')}`, {
          description: inspection.providers[failed[0]!]?.error,
        })
      } else {
        toast.success(names.length === 1 ? '订阅已更新' : `${names.length} 个订阅都已更新`)
      }
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  const refreshing = (name: string) =>
    (refresh.isPending && (refresh.variables ?? []).includes(name)) ||
    Boolean(states?.[name]?.refreshing)

  const remove = async (p: Provider) => {
    const inLibrary = p.kind === 'library' && Boolean(sourceOf(p))
    const current = docOf(useEditor.getState().text)
    const users = providerUsers(current, p.name)
    // Groups left with nothing to choose from once this provider is gone.
    const emptied = groupInfos(current).filter(
      (g) =>
        !g.allProviders &&
        !g.allProxies &&
        g.proxies.length === 0 &&
        g.use.length === 1 &&
        g.use[0] === p.name,
    )
    const ok = await confirm({
      title: inLibrary ? `从这份配置移除「${p.name}」？` : `删除「${p.name}」？`,
      description: (
        <>
          {inLibrary && '订阅库里的它还在，其他配置照常使用。'}
          {users.length > 0
            ? `它会从策略组 ${users.map((u) => `「${u}」`).join('、')} 中移除。`
            : '没有策略组在用它。'}
          {emptied.length > 0 && (
            <span className="mt-2 block text-warning">
              {emptied.map((g) => `「${g.name}」`).join('、')}{' '}
              之后就没有节点了，需要再给它加别的订阅或节点。
            </span>
          )}
        </>
      ),
      confirm: inLibrary ? '移除' : '删除',
      destructive: true,
    })
    if (!ok) return
    const done = apply((d) => {
      removeProviderUse(d, p.name)
      mapOf(d, 'proxy-providers')?.delete(p.name)
    }, `移除 ${p.name}`)
    if (!done) toast.error('YAML 有语法错误，请先在 YAML 页修复')
  }

  // One by one, so a failure leaves the ones before it moved.
  const move = useMutation({
    mutationFn: async (list: RawProvider[]) => {
      const taken = (await api.sources()).map((s) => s.name)
      const moved: string[] = []
      for (const p of list) {
        const spec = specFromProvider(p, taken)
        if (!spec) continue
        const created = await api.createSource(spec)
        taken.push(created.name)
        if (!apply((d) => moveToLibrary(d, p.name, created.id), `把 ${p.name} 移入订阅库`)) {
          throw new Error('YAML 有语法错误，请先在 YAML 页修复')
        }
        moved.push(p.name)
      }
      return moved
    },
    onSuccess: (moved) => {
      toast.success(
        moved.length === 1 ? `「${moved[0]}」已移入订阅库` : `${moved.length} 项已移入订阅库`,
      )
    },
    onError: (err) => toast.error(errorMessage(err)),
    onSettled: () => sourcesChanged(),
  })
  const movable = raw.filter((p) => p.type === 'http' || p.type === 'inline')

  const problemsOf = (name: string) =>
    diagnosticsAt(diagnostics, 'proxy-providers', name).filter((d) => !notUsed(d.message))

  const assign = (p: LibraryProvider, s: Source) => {
    if (!apply((d) => assignSource(d, p.name, s.id), `给 ${p.name} 指定 ${s.name}`)) {
      toast.error('YAML 有语法错误，请先在 YAML 页修复')
      return
    }
    void refreshInspection()
    toast.success(`已为「${p.name}」指定订阅库里的「${s.name}」`)
  }

  const unassignedCard = (p: LibraryProvider) => (
    <SourceCard
      key={p.name}
      id={p.name}
      title={p.name}
      kind="subscription"
      origin={<SourceOrigin kind="subscription" source={undefined} slot={p.id === ''} />}
      state={states?.[p.name]}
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
          onFill={(kind) => onFill(p.name, kind)}
        />
      }
      footer={<GroupsFooter name={p.name} groups={groups} />}
      problems={problemsOf(p.name).filter((d) => !noSource(d.message))}
    />
  )

  const libraryCard = (p: LibraryProvider) => {
    const src = sourceOf(p)
    const kind = kindOf(p, library.data)
    return (
      <SourceCard
        key={p.name}
        id={p.name}
        title={p.name}
        kind={kind}
        origin={
          library.isPending ? (
            <span className="text-xs text-muted-foreground">正在读取订阅库…</span>
          ) : (
            <SourceOrigin kind={kind} source={src} />
          )
        }
        proxy={src ? Boolean(src.proxy) : undefined}
        badge={
          src && src.name !== p.name ? (
            <span className="truncate text-xs text-muted-foreground">订阅库里叫「{src.name}」</span>
          ) : undefined
        }
        state={states?.[p.name]}
        refreshing={refreshing(p.name)}
        onRefresh={kind === 'subscription' ? () => refresh.mutate([p.name]) : undefined}
        onOpen={() => (src ? onEdit(p.name, src) : showInYAML(profileId, p))}
        menu={
          <>
            {src && (
              <DropdownMenuItem onSelect={() => onEdit(p.name, src)}>
                <PencilIcon />
                编辑
              </DropdownMenuItem>
            )}
            {src && kind === 'nodes' && (
              <>
                <DropdownMenuItem onSelect={() => onEdit(p.name, src, 'paste')}>
                  <ClipboardPasteIcon />
                  粘贴分享链接
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => onEdit(p.name, src, 'write')}>
                  <PencilLineIcon />
                  手动填写节点
                </DropdownMenuItem>
              </>
            )}
            <DropdownMenuItem onSelect={() => onShowNodes(p.name)}>
              <ListTreeIcon />
              查看节点
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => showInYAML(profileId, p)}>
              <SquareCodeIcon />
              在 YAML 中查看
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem destructive onSelect={() => void remove(p)}>
              <UnlinkIcon />
              从这份配置移除
            </DropdownMenuItem>
          </>
        }
        footer={
          <GroupsFooter
            name={p.name}
            groups={groups}
            onJoin={src ? () => onEdit(p.name, src) : undefined}
          />
        }
        problems={problemsOf(p.name)}
      />
    )
  }

  const rawCard = (p: RawProvider) => {
    const canMove = p.type === 'http' || p.type === 'inline'
    return (
      <SourceCard
        key={p.name}
        id={p.name}
        title={p.name}
        kind={p.type === 'inline' ? 'nodes' : 'subscription'}
        origin={
          p.type === 'http' ? (
            <Mono className="truncate text-xs text-muted-foreground">{maskURL(p.url)}</Mono>
          ) : (
            <span className="truncate text-xs text-muted-foreground">
              {p.type === 'inline' ? p.nodes.join('、') || '还没有节点' : `type: ${p.type}`}
            </span>
          )
        }
        state={states?.[p.name]}
        refreshing={refreshing(p.name)}
        onRefresh={p.type === 'http' ? () => refresh.mutate([p.name]) : undefined}
        onOpen={() => showInYAML(profileId, p)}
        menu={
          <>
            {canMove && (
              <DropdownMenuItem onSelect={() => move.mutate([p])}>
                <ArchiveRestoreIcon />
                移入订阅库
              </DropdownMenuItem>
            )}
            <DropdownMenuItem onSelect={() => onShowNodes(p.name)}>
              <ListTreeIcon />
              查看节点
            </DropdownMenuItem>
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
        footer={<GroupsFooter name={p.name} groups={groups} />}
        problems={problemsOf(p.name)}
      />
    )
  }

  const downloads = [
    ...subscriptions.map((p) => p.name),
    ...raw.filter((p) => p.type === 'http').map((p) => p.name),
  ]

  return (
    <>
      {/* What wants doing comes first: devices get no nodes from these. */}
      {unassigned.length > 0 && (
        <Section
          title="待指定的订阅"
          count={unassigned.length}
          description="这些代理集合还没有对应的订阅，设备拿不到它们的节点。分享来的配置只带着名称，给每个选一个你自己的订阅或手动节点，策略组和规则不用改。"
        >
          {unassigned.map(unassignedCard)}
        </Section>
      )}
      {/* Then what an imported config brought: it wants moving. */}
      {raw.length > 0 && (
        <Section
          title="写在配置里的代理集合"
          count={raw.length}
          description="导入的配置自带的 proxy-providers。移入订阅库后能在面板里编辑，也能给其他配置用。"
          actions={
            movable.length > 1 && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => move.mutate(movable)}
                disabled={move.isPending}
              >
                <ArchiveRestoreIcon />
                全部移入订阅库
              </Button>
            )
          }
        >
          {raw.map(rawCard)}
        </Section>
      )}
      <Section
        title="订阅"
        count={subscriptions.length}
        description="机场给的订阅链接，存在订阅库里所有配置共用。Mio 定时下载，把节点编译进设备拿到的配置。"
        actions={
          <>
            {downloads.length > 1 && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => refresh.mutate(downloads)}
                disabled={refresh.isPending}
              >
                <RefreshCwIcon className={cn(refresh.isPending && 'animate-spin')} />
                全部更新
              </Button>
            )}
            {onPick && (
              <Button variant="outline" size="sm" onClick={onPick}>
                <LibraryBigIcon />
                从订阅库添加
              </Button>
            )}
            <Button size="sm" onClick={() => onAdd('subscription')}>
              <PlusIcon />
              添加订阅
            </Button>
          </>
        }
        empty={
          <p className="text-sm text-muted-foreground">
            还没有订阅。粘贴机场给的订阅链接，节点会自动下载并加入策略组。
          </p>
        }
      >
        {subscriptions.map(libraryCard)}
      </Section>

      <Section
        title="手动节点"
        count={sets.length}
        description="自建的服务器或单独买的线路，按用途分组存在订阅库里，不随订阅更新。策略组像使用订阅一样使用整组。"
        actions={
          <Button size="sm" variant="outline" onClick={() => onAdd('nodes')}>
            <PlusIcon />
            新建一组
          </Button>
        }
        empty={
          <>
            <p className="text-sm text-muted-foreground">
              还没有手动节点。粘贴分享链接或者手动填写，放在一组里。
            </p>
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="outline" onClick={() => onAdd('nodes', 'paste')}>
                <ClipboardPasteIcon />
                粘贴分享链接
              </Button>
              <Button size="sm" variant="outline" onClick={() => onAdd('nodes', 'write')}>
                <PencilLineIcon />
                手动填写
              </Button>
            </div>
          </>
        }
      >
        {sets.map(libraryCard)}
      </Section>
    </>
  )
}

function Section({
  title,
  count,
  description,
  actions,
  empty,
  children,
}: {
  title: string
  count: number
  description: string
  actions?: ReactNode
  empty?: ReactNode
  children: ReactNode[]
}) {
  return (
    <section className="grid gap-4">
      <SectionHeader title={title} count={count} description={description} actions={actions} />
      {children.length === 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-dashed px-4 py-3.5">
          {empty}
        </div>
      ) : (
        <div className="grid gap-3 md:grid-cols-2">{children}</div>
      )}
    </section>
  )
}
