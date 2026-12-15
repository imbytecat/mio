import { useMutation } from '@tanstack/react-query'
import {
  ClipboardPasteIcon,
  GlobeIcon,
  ListIcon,
  ListTreeIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PencilLineIcon,
  PlusIcon,
  RefreshCwIcon,
  SquareCodeIcon,
  Trash2Icon,
} from 'lucide-react'
import { useMemo } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { isMap, isSeq, type YAMLMap } from 'yaml'

import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Tooltip,
} from '@/components/ui/menu'
import { Card, Meter, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { request } from '@/lib/intent'
import { providerUsers, removeProviderUse } from '@/lib/refs'
import type { Diagnostic, SourceState } from '@/lib/types'
import { cn, formatBytes, formatDate, maskURL, timeAgo } from '@/lib/utils'
import { keyedItems, lineOf, mapOf, namedItems, seqOf, str } from '@/lib/yaml'
import {
  apply,
  diagnosticsAt,
  docOf,
  setInspection,
  useDiagnostics,
  useDoc,
  useEditor,
} from '@/store/editor'

import { groupInfos, usageView, type GroupInfo } from './helpers'
import { Problems, SectionHeader } from './section'
import type { Kind } from './source'
import type { Start } from './source-sheet'

interface Provider {
  name: string
  kind: Kind
  url: string
  /** Names of the nodes a set lists. */
  nodes: string[]
  node: YAMLMap
}

function readProvider(name: string, node: YAMLMap): Provider {
  const payload = node.get('payload', true)
  return {
    name,
    kind: str(node.get('type')) === 'inline' ? 'inline' : 'http',
    url: str(node.get('url')),
    nodes: isSeq(payload) ? payload.items.map((i) => (isMap(i) ? str(i.get('name')) : '')) : [],
    node,
  }
}

// ---------------------------------------------------------------------------
// Cards

function StatusDot({ state }: { state: SourceState | undefined }) {
  if (!state || state.status === 'pending' || state.refreshing)
    return <Spinner className="size-3.5" />
  // Nodes written into the config have nothing to download.
  if (state.status === 'local') return null
  const tone =
    state.status === 'ok'
      ? 'tone-green'
      : state.status === 'stale'
        ? 'tone-amber'
        : state.status === 'error'
          ? 'tone-red'
          : 'tone-gray'
  return <span className={cn('tone-dot size-1.5 shrink-0 rounded-full', tone)} />
}

function StatusText({ state }: { state: SourceState | undefined }) {
  if (!state) return <span className="text-muted-foreground">等待检查…</span>
  if (state.status === 'pending')
    return <span className="text-muted-foreground">正在下载订阅…</span>
  if (state.status === 'error') {
    return <span className="text-destructive">{state.error || '无法读取订阅'}</span>
  }
  const total = state.total ?? state.count
  return (
    <span className="text-muted-foreground">
      <span className="text-foreground tabular">{state.count.toLocaleString('zh-CN')}</span> 个节点
      {total > state.count && `（筛选前 ${total.toLocaleString('zh-CN')} 个）`}
      {state.fetched ? ` · ${timeAgo(state.fetched)}更新` : ''}
      {state.status === 'stale' && (
        <span className="text-warning"> · 最近一次更新失败：{state.error}</span>
      )}
    </span>
  )
}

function UsageBlock({ state }: { state: SourceState | undefined }) {
  const u = usageView(state?.usage)
  if (!u) return null
  const days = u.daysLeft
  return (
    <div className="grid gap-1.5">
      {u.ratio !== null && <Meter value={u.ratio} />}
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
        <span className="tabular">
          已用 {formatBytes(u.used)}
          {u.total > 0 ? ` / ${formatBytes(u.total)}` : ''}
        </span>
        {u.expire > 0 && days !== null && (
          <span
            className={cn(
              'tabular',
              days < 0 ? 'text-destructive' : days <= 7 ? 'text-warning' : '',
            )}
          >
            {days < 0
              ? `已于 ${formatDate(u.expire)}到期`
              : `${formatDate(u.expire)}到期 · ${days === 0 ? '今天' : `剩 ${days} 天`}`}
          </span>
        )}
      </div>
    </div>
  )
}

function ProviderCard({
  provider,
  state,
  groups,
  problems,
  refreshing,
  onRefresh,
  onEdit,
  onShowNodes,
  onDelete,
}: {
  provider: Provider
  state: SourceState | undefined
  groups: GroupInfo[]
  problems: Diagnostic[]
  refreshing: boolean
  onRefresh: () => void
  onEdit: (start?: Start) => void
  onShowNodes: () => void
  onDelete: () => void
}) {
  const profileId = useEditor((s) => s.profileId)
  const users = groups
    .filter((g) => g.allProviders || g.use.includes(provider.name))
    .map((g) => g.name)
  // The card says this itself, no need to repeat the checker.
  const shown = problems.filter((d) => !d.message.includes('没有被任何策略组使用'))
  const source =
    provider.kind === 'http' ? maskURL(provider.url) : provider.nodes.filter(Boolean).join('、')
  return (
    <Card data-provider={provider.name} className="grid content-start gap-3 p-4">
      <div className="flex items-start gap-2.5">
        <div className="mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground [&_svg]:size-3.5">
          {provider.kind === 'http' ? <GlobeIcon /> : <ListIcon />}
        </div>
        <button
          type="button"
          onClick={() => onEdit()}
          className="grid min-w-0 flex-1 gap-0.5 text-left"
        >
          <span className="flex items-center gap-2">
            <span className="truncate font-medium">{provider.name}</span>
            <StatusDot state={refreshing ? { status: 'pending', count: 0 } : state} />
          </span>
          {provider.kind === 'http' ? (
            <Mono className="truncate text-xs text-muted-foreground">{source || '未填写地址'}</Mono>
          ) : (
            <span className="truncate text-xs text-muted-foreground" title={source}>
              {source || '还没有节点'}
            </span>
          )}
        </button>
        <div className="flex shrink-0 items-center">
          {provider.kind === 'http' && (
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
              <DropdownMenuItem onSelect={() => onEdit()}>
                <PencilIcon />
                编辑
              </DropdownMenuItem>
              {provider.kind === 'inline' && (
                <>
                  <DropdownMenuItem onSelect={() => onEdit('paste')}>
                    <ClipboardPasteIcon />
                    粘贴分享链接
                  </DropdownMenuItem>
                  <DropdownMenuItem onSelect={() => onEdit('write')}>
                    <PencilLineIcon />
                    手动填写节点
                  </DropdownMenuItem>
                </>
              )}
              <DropdownMenuItem onSelect={onShowNodes}>
                <ListTreeIcon />
                查看节点
              </DropdownMenuItem>
              <DropdownMenuItem
                onSelect={() => {
                  const line = lineOf(useEditor.getState().text, provider.node)
                  navigate(`/p/${profileId}/yaml`)
                  if (line) request({ kind: 'line', line })
                }}
              >
                <SquareCodeIcon />
                在 YAML 中查看
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem destructive onSelect={onDelete}>
                <Trash2Icon />
                删除
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>

      <div className="text-sm">
        <StatusText state={state} />
      </div>
      <UsageBlock state={state} />

      <div className="flex min-w-0 items-center gap-1.5 border-t pt-3 text-xs">
        {users.length > 0 ? (
          <>
            <span className="shrink-0 text-muted-foreground">用于</span>
            <span className="truncate" title={users.join('、')}>
              {users.join('、')}
            </span>
          </>
        ) : (
          <>
            <span className="text-warning">没有策略组在用它，节点不会出现在客户端里</span>
            <Button
              variant="link"
              size="xs"
              className="ml-auto h-auto px-0"
              onClick={() => onEdit()}
            >
              加入策略组
            </Button>
          </>
        )}
      </div>
      <Problems items={shown} />
    </Card>
  )
}

const SECTION = {
  http: {
    title: '订阅',
    description: '机场给的订阅链接。Mio 定时下载，把节点编译进设备拿到的配置。',
  },
  inline: {
    title: '手动节点',
    description:
      '自建的服务器或单独买的线路，按用途分组写在配置里，不随订阅更新。策略组像使用订阅一样使用整组。',
  },
}

/** The subscriptions, or the sets of nodes written into the config. */
export function Sources({
  kind,
  onAdd,
  onEdit,
  onShowNodes,
}: {
  kind: Kind
  onAdd: (start?: Start) => void
  onEdit: (name: string, start?: Start) => void
  onShowNodes: (name: string) => void
}) {
  const doc = useDoc()
  const states = useEditor((s) => s.inspection?.providers)
  const diagnostics = useDiagnostics()
  const profileId = useEditor((s) => s.profileId)
  const providers = useMemo(
    () =>
      keyedItems(doc, 'proxy-providers')
        .map((p) => readProvider(p.name, p.node))
        .filter((p) => p.kind === kind),
    [doc, kind],
  )
  const groups = useMemo(() => groupInfos(doc), [doc])
  // Nodes listed in `proxies` itself, from a pasted config.
  const loose = kind === 'inline' ? namedItems(doc, 'proxies').length : 0

  const refresh = useMutation({
    mutationFn: (names: string[]) => api.refresh(useEditor.getState().text, { proxies: names }),
    onSuccess: (inspection, names) => {
      setInspection(inspection)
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
  const refreshing = (name: string) => refresh.isPending && (refresh.variables ?? []).includes(name)

  const remove = async (p: Provider) => {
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
      title: p.kind === 'http' ? `删除订阅「${p.name}」？` : `删除「${p.name}」这组节点？`,
      description: (
        <>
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
      confirm: '删除',
      destructive: true,
    })
    if (!ok) return
    const done = apply(
      (d) => {
        removeProviderUse(d, p.name)
        mapOf(d, 'proxy-providers')?.delete(p.name)
      },
      p.kind === 'http' ? `删除订阅 ${p.name}` : `删除节点组 ${p.name}`,
    )
    if (!done) toast.error('YAML 有语法错误，请先在 YAML 页修复')
  }

  const names = providers.map((p) => p.name)
  const { title, description } = SECTION[kind]

  return (
    <section className="grid gap-4">
      <SectionHeader
        title={title}
        count={providers.length}
        description={description}
        actions={
          kind === 'http' ? (
            <>
              {names.length > 1 && (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => refresh.mutate(names)}
                  disabled={refresh.isPending}
                >
                  <RefreshCwIcon className={cn(refresh.isPending && 'animate-spin')} />
                  全部更新
                </Button>
              )}
              <Button size="sm" onClick={() => onAdd()}>
                <PlusIcon />
                添加订阅
              </Button>
            </>
          ) : (
            <Button size="sm" variant="outline" onClick={() => onAdd()}>
              <PlusIcon />
              新建一组
            </Button>
          )
        }
      />
      {providers.length === 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-dashed px-4 py-3.5">
          <p className="text-sm text-muted-foreground">
            {kind === 'http'
              ? '还没有订阅。粘贴机场给的订阅链接，节点会自动下载并加入策略组。'
              : '还没有手动节点。粘贴分享链接或者手动填写，放在一组里。'}
          </p>
          {kind === 'inline' && (
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="outline" onClick={() => onAdd('paste')}>
                <ClipboardPasteIcon />
                粘贴分享链接
              </Button>
              <Button size="sm" variant="outline" onClick={() => onAdd('write')}>
                <PencilLineIcon />
                手动填写
              </Button>
            </div>
          )}
        </div>
      ) : (
        <div className="grid gap-3 md:grid-cols-2">
          {providers.map((p) => (
            <ProviderCard
              key={p.name}
              provider={p}
              state={states?.[p.name]}
              groups={groups}
              problems={diagnosticsAt(diagnostics, 'proxy-providers', p.name)}
              refreshing={refreshing(p.name) || Boolean(states?.[p.name]?.refreshing)}
              onRefresh={() => refresh.mutate([p.name])}
              onEdit={(start) => onEdit(p.name, start)}
              onShowNodes={() => onShowNodes(p.name)}
              onDelete={() => void remove(p)}
            />
          ))}
        </div>
      )}
      {loose > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border px-4 py-3 text-sm text-muted-foreground">
          <span>
            另有 {loose} 个节点直接写在 proxies 里，在下面的「全部节点」里能看到，修改请到 YAML 页。
          </span>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              const text = useEditor.getState().text
              const line = lineOf(text, seqOf(docOf(text), 'proxies'))
              navigate(`/p/${profileId}/yaml`)
              if (line) request({ kind: 'line', line })
            }}
          >
            <SquareCodeIcon />
            在 YAML 中查看
          </Button>
        </div>
      )}
    </section>
  )
}
