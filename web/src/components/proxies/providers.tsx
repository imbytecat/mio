import { useMutation } from '@tanstack/react-query'
import {
  ChevronRightIcon,
  FileIcon,
  GlobeIcon,
  ListIcon,
  ListTreeIcon,
  MoreHorizontalIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  SquareCodeIcon,
  Trash2Icon,
  XIcon,
} from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { isMap, isSeq, type YAMLMap } from 'yaml'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Input, Textarea } from '@/components/ui/input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Segmented,
  Select,
  Switch,
  Tooltip,
} from '@/components/ui/menu'
import { Card, Meter, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { request } from '@/lib/intent'
import { providerUsers, removeProviderUse, renameProxyProvider } from '@/lib/refs'
import type { Diagnostic, SourceState } from '@/lib/types'
import { cn, formatBytes, formatDate, maskURL, timeAgo } from '@/lib/utils'
import {
  bool,
  ensureMap,
  findKeyed,
  keyedItems,
  lineOf,
  mapOf,
  namedItems,
  num,
  outboundNames,
  setValue,
  str,
  uniqueName,
  value,
  type Doc,
} from '@/lib/yaml'
import {
  apply,
  diagnosticsAt,
  docOf,
  setInspection,
  useDiagnostics,
  useDoc,
  useEditor,
} from '@/store/editor'

import { GroupChecklist } from './group-checklist'
import {
  defaultProviderGroups,
  formatHeaders,
  groupInfos,
  nameFromURL,
  parseHeaders,
  setListMember,
  usageView,
  type GroupInfo,
} from './helpers'
import { Problems, SectionHeader } from './section'

type Kind = 'http' | 'file' | 'inline'

interface Provider {
  name: string
  kind: Kind
  url: string
  path: string
  payload: number
  node: YAMLMap
}

function readProvider(name: string, node: YAMLMap): Provider {
  const type = str(node.get('type'))
  const payload = node.get('payload', true)
  return {
    name,
    kind: type === 'file' || type === 'inline' ? type : 'http',
    url: str(node.get('url')),
    path: str(node.get('path')),
    payload: isSeq(payload) ? payload.items.length : 0,
    node,
  }
}

const INTERVALS = [
  { value: '3600', label: '每小时' },
  { value: '21600', label: '每 6 小时' },
  { value: '43200', label: '每 12 小时' },
  { value: '86400', label: '每天' },
  { value: '0', label: '不自动更新' },
]

// ---------------------------------------------------------------------------
// Cards

function StatusDot({ state }: { state: SourceState | undefined }) {
  if (!state || state.status === 'pending' || state.refreshing)
    return <Spinner className="size-3.5" />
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

function StatusText({ provider, state }: { provider: Provider; state: SourceState | undefined }) {
  if (provider.kind === 'file' || state?.status === 'file') {
    return <span className="text-muted-foreground">设备上的本地文件，Mio 看不到里面的节点</span>
  }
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
  onEdit: () => void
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
    provider.kind === 'http'
      ? maskURL(provider.url)
      : provider.kind === 'file'
        ? provider.path
        : `内联 ${provider.payload} 个节点`
  return (
    <Card data-provider={provider.name} className="grid content-start gap-3 p-4">
      <div className="flex items-start gap-2.5">
        <div className="mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground [&_svg]:size-3.5">
          {provider.kind === 'http' ? (
            <GlobeIcon />
          ) : provider.kind === 'file' ? (
            <FileIcon />
          ) : (
            <ListIcon />
          )}
        </div>
        <button type="button" onClick={onEdit} className="grid min-w-0 flex-1 gap-0.5 text-left">
          <span className="flex items-center gap-2">
            <span className="truncate font-medium">{provider.name}</span>
            <StatusDot state={refreshing ? { status: 'pending', count: 0 } : state} />
          </span>
          <Mono
            className="truncate text-xs text-muted-foreground"
            title={provider.kind === 'http' ? undefined : source}
          >
            {source || '未填写地址'}
          </Mono>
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
              <DropdownMenuItem onSelect={onEdit}>
                <PencilIcon />
                编辑
              </DropdownMenuItem>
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
        <StatusText provider={provider} state={state} />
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
            <Button variant="link" size="xs" className="ml-auto h-auto px-0" onClick={onEdit}>
              加入策略组
            </Button>
          </>
        )}
      </div>
      <Problems items={shown} />
    </Card>
  )
}

export function Providers({
  onAdd,
  onEdit,
  onShowNodes,
}: {
  onAdd: () => void
  onEdit: (name: string) => void
  onShowNodes: (name: string) => void
}) {
  const doc = useDoc()
  const states = useEditor((s) => s.inspection?.providers)
  const diagnostics = useDiagnostics()
  const providers = useMemo(
    () => keyedItems(doc, 'proxy-providers').map((p) => readProvider(p.name, p.node)),
    [doc],
  )
  const groups = useMemo(() => groupInfos(doc), [doc])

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
      title: `删除订阅「${p.name}」？`,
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
    const done = apply((d) => {
      removeProviderUse(d, p.name)
      mapOf(d, 'proxy-providers')?.delete(p.name)
    }, `删除订阅 ${p.name}`)
    if (!done) toast.error('YAML 有语法错误，请先在 YAML 页修复')
  }

  const http = providers.filter((p) => p.kind === 'http').map((p) => p.name)

  return (
    <section className="grid gap-4">
      <SectionHeader
        title="订阅"
        count={providers.length}
        description="机场给的订阅链接。设备按设定的间隔自己更新，节点会跟着变。"
        actions={
          <>
            {http.length > 1 && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => refresh.mutate(http)}
                disabled={refresh.isPending}
              >
                <RefreshCwIcon className={cn(refresh.isPending && 'animate-spin')} />
                全部更新
              </Button>
            )}
            <Button size="sm" onClick={onAdd}>
              <PlusIcon />
              添加订阅
            </Button>
          </>
        }
      />
      {providers.length === 0 ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-dashed px-4 py-3.5">
          <p className="text-sm text-muted-foreground">
            还没有订阅。粘贴机场给的订阅链接，节点会自动下载并加入策略组。
          </p>
          <Button size="sm" variant="outline" onClick={onAdd}>
            <PlusIcon />
            添加订阅
          </Button>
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
              onEdit={() => onEdit(p.name)}
              onShowNodes={() => onShowNodes(p.name)}
              onDelete={() => void remove(p)}
            />
          ))}
        </div>
      )}
    </section>
  )
}

// ---------------------------------------------------------------------------
// Sheet

interface Form {
  name: string
  kind: Kind
  url: string
  path: string
  interval: string
  proxy: string
  groups: string[]
  filter: string
  excludeFilter: string
  excludeType: string
  prefix: string
  suffix: string
  dialer: string
  hcEnable: boolean
  hcURL: string
  hcInterval: string
  hcLazy: boolean
  hcTimeout: string
  hcExpected: string
  headers: string
}

function numText(v: unknown): string {
  const n = num(v)
  return n === null ? '' : String(n)
}

function readForm(doc: Doc, name: string | null, groups: GroupInfo[], url: string): Form {
  const found = name ? findKeyed(doc, 'proxy-providers', name) : null
  if (!found) {
    const taken = [
      ...keyedItems(doc, 'proxy-providers').map((p) => p.name),
      ...groups.map((g) => g.name),
    ]
    const base = nameFromURL(url)
    return {
      name: base ? uniqueName(base, taken) : '',
      kind: 'http',
      url,
      path: '',
      interval: '86400',
      proxy: '',
      groups: defaultProviderGroups(groups),
      filter: '',
      excludeFilter: '',
      excludeType: '',
      prefix: '',
      suffix: '',
      dialer: '',
      hcEnable: false,
      hcURL: '',
      hcInterval: '',
      hcLazy: true,
      hcTimeout: '',
      hcExpected: '',
      headers: '',
    }
  }
  const n = found.node
  const p = readProvider(found.name, n)
  const override = n.get('override', true)
  const hc = n.get('health-check', true)
  const o = isMap(override) ? override : null
  const h = isMap(hc) ? hc : null
  return {
    name: p.name,
    kind: p.kind,
    url: p.url,
    path: p.path,
    interval: numText(n.get('interval')),
    proxy: str(n.get('proxy')),
    groups: groups.filter((g) => g.use.includes(p.name)).map((g) => g.name),
    filter: str(n.get('filter')),
    excludeFilter: str(n.get('exclude-filter')),
    excludeType: str(n.get('exclude-type')),
    prefix: o ? str(o.get('additional-prefix')) : '',
    suffix: o ? str(o.get('additional-suffix')) : '',
    dialer: str(n.get('dialer-proxy')),
    hcEnable: h ? bool(h.get('enable')) : false,
    hcURL: h ? str(h.get('url')) : '',
    hcInterval: h ? numText(h.get('interval')) : '',
    hcLazy: h && h.has('lazy') ? bool(h.get('lazy')) : true,
    hcTimeout: h ? numText(h.get('timeout')) : '',
    hcExpected: h ? str(h.get('expected-status')) : '',
    headers: formatHeaders(value(n, 'header')),
  }
}

type Errors = Partial<Record<keyof Form, string>>

function validate(f: Form, providers: string[], groups: string[]): Errors {
  const e: Errors = {}
  const name = f.name.trim()
  if (!name) e.name = '请填写名称'
  else if (providers.includes(name)) e.name = '已有同名的订阅'
  else if (groups.includes(name)) e.name = `和策略组「${name}」同名，Mihomo 会报错`
  if (f.kind === 'http' && !/^https?:\/\/[^\s/]+\S*$/.test(f.url.trim()))
    e.url = '请填写 http(s) 开头的订阅链接'
  if (f.kind === 'file' && !f.path.trim()) e.path = '请填写设备上的文件路径'
  const headers = parseHeaders(f.headers)
  if ('error' in headers) e.headers = headers.error
  for (const key of ['hcInterval', 'hcTimeout'] as const) {
    if (f[key].trim() && !/^\d+$/.test(f[key].trim())) e[key] = '请填写整数'
  }
  return e
}

function hasAdvanced(f: Form): boolean {
  return Boolean(
    f.filter ||
    f.excludeFilter ||
    f.excludeType ||
    f.prefix ||
    f.suffix ||
    f.dialer ||
    f.hcEnable ||
    f.headers,
  )
}

function ClearButton({ onClick, label }: { onClick: () => void; label: string }) {
  return (
    <Button
      variant="ghost"
      size="icon-sm"
      onClick={onClick}
      aria-label={label}
      className="shrink-0 text-muted-foreground"
    >
      <XIcon />
    </Button>
  )
}

function Advanced({
  open,
  onToggle,
  children,
}: {
  open: boolean
  onToggle: () => void
  children: ReactNode
}) {
  return (
    <div className="grid gap-4 border-t pt-4">
      <button
        type="button"
        onClick={onToggle}
        className="flex items-center gap-1.5 text-sm font-medium"
        aria-expanded={open}
      >
        <ChevronRightIcon
          className={cn('size-4 text-muted-foreground transition-transform', open && 'rotate-90')}
        />
        高级选项
        <span className="text-xs font-normal text-muted-foreground">
          筛选、改名、前置代理、健康检查、请求头
        </span>
      </button>
      {open && <div className="grid gap-5">{children}</div>}
    </div>
  )
}

export function ProviderSheet({
  name,
  url = '',
  onDone,
}: {
  name: string | null
  /** Prefills the link of a new subscription. */
  url?: string | undefined
  onDone: () => void
}) {
  const doc = useDoc()
  const groups = useMemo(() => groupInfos(doc), [doc])
  const [initial] = useState<Form>(() => readForm(doc, name, groups, url))
  const [form, setForm] = useState<Form>(initial)
  const [nameTouched, setNameTouched] = useState(Boolean(name))
  const [touched, setTouched] = useState(false)
  const [advanced, setAdvanced] = useState(() => hasAdvanced(initial))
  const providers = useMemo(
    () =>
      keyedItems(doc, 'proxy-providers')
        .map((p) => p.name)
        .filter((n) => n !== name),
    [doc, name],
  )
  const groupNames = useMemo(() => outboundNames(doc).groups, [doc])
  const errors = validate(form, providers, groupNames)
  const valid = Object.keys(errors).length === 0
  const set = <K extends keyof Form>(key: K, v: Form[K]) => setForm((f) => ({ ...f, [key]: v }))
  const show = (key: keyof Form) => (touched ? errors[key] : undefined)

  const setURL = (url: string) => {
    setForm((f) => {
      const next = { ...f, url }
      if (!nameTouched) {
        const base = nameFromURL(url)
        next.name = base ? uniqueName(base, [...providers, ...groupNames]) : ''
      }
      return next
    })
  }

  const save = () => {
    setTouched(true)
    if (!valid) {
      if (errors.headers || errors.hcInterval || errors.hcTimeout) setAdvanced(true)
      return
    }
    const finalName = form.name.trim()
    const parsed = parseHeaders(form.headers)
    const headers = 'headers' in parsed ? parsed.headers : {}
    const ok = apply(
      (d) => {
        const map = ensureMap(d, 'proxy-providers')
        if (name && name !== finalName) renameProxyProvider(d, name, finalName)
        let node = findKeyed(d, 'proxy-providers', finalName)?.node
        const wasFile = node ? str(node.get('type')) === 'file' : false
        if (!node) {
          const flow =
            map.items.length > 0 && map.items.every((p) => isMap(p.value) && p.value.flow)
          node = d.createNode({}, { flow }) as YAMLMap
          map.set(finalName, node)
        }
        if (form.kind === 'http') {
          setValue(d, node, 'type', 'http')
          setValue(d, node, 'url', form.url.trim())
          if (wasFile) node.delete('path')
          setValue(d, node, 'interval', form.interval === '' ? undefined : Number(form.interval))
          setValue(d, node, 'proxy', form.proxy || undefined)
          // Rewriting an unchanged header map would drop its comments.
          if (form.headers !== initial.headers) {
            setValue(d, node, 'header', Object.keys(headers).length > 0 ? headers : undefined)
          }
        } else if (form.kind === 'file') {
          setValue(d, node, 'type', 'file')
          setValue(d, node, 'path', form.path.trim())
          for (const key of ['url', 'proxy', 'header']) node.delete(key)
        }
        setValue(d, node, 'filter', form.filter.trim() || undefined)
        setValue(d, node, 'exclude-filter', form.excludeFilter.trim() || undefined)
        setValue(d, node, 'exclude-type', form.excludeType.trim() || undefined)
        setValue(d, node, 'dialer-proxy', form.dialer || undefined)

        // Only the name affixes are edited here; other override keys stay.
        const override = node.get('override', true)
        let o: YAMLMap | null = isMap(override) ? override : null
        if (!o && (form.prefix || form.suffix)) {
          o = d.createNode({}, { flow: node.flow ?? false }) as YAMLMap
          node.set('override', o)
        }
        if (o) {
          setValue(d, o, 'additional-prefix', form.prefix || undefined)
          setValue(d, o, 'additional-suffix', form.suffix || undefined)
          if (o.items.length === 0) node.delete('override')
        }

        const hc = node.get('health-check', true)
        let h: YAMLMap | null = isMap(hc) ? hc : null
        if (!h && form.hcEnable) {
          h = d.createNode({}, { flow: node.flow ?? false }) as YAMLMap
          node.set('health-check', h)
        }
        if (h) {
          setValue(d, h, 'enable', form.hcEnable)
          setValue(d, h, 'url', form.hcURL.trim() || undefined)
          setValue(d, h, 'interval', form.hcInterval.trim() ? Number(form.hcInterval) : undefined)
          if (!form.hcLazy || h.has('lazy')) setValue(d, h, 'lazy', form.hcLazy)
          setValue(d, h, 'timeout', form.hcTimeout.trim() ? Number(form.hcTimeout) : undefined)
          setValue(d, h, 'expected-status', form.hcExpected.trim() || undefined)
          // A switched-off check with nothing else set is just noise.
          if (!form.hcEnable && h.items.length === 1) node.delete('health-check')
        }

        for (const g of namedItems(d, 'proxy-groups')) {
          const info = groups.find((x) => x.name === g.name)
          if (info?.allProviders) continue
          setListMember(d, g.node, 'use', finalName, form.groups.includes(g.name))
        }
      },
      name ? `编辑订阅 ${finalName}` : `添加订阅 ${finalName}`,
    )
    if (!ok) {
      toast.error('YAML 有语法错误，请先在 YAML 页修复')
      return
    }
    toast.success(
      name ? '已保存' : form.kind === 'http' ? '已添加订阅，正在下载节点…' : '已添加订阅',
    )
    onDone()
  }

  const intervalOptions =
    form.interval === '' || INTERVALS.some((i) => i.value === form.interval)
      ? INTERVALS
      : [...INTERVALS, { value: form.interval, label: `每 ${form.interval} 秒` }]

  return (
    <SheetContent>
      <SheetLayout
        title={name ? `编辑订阅「${name}」` : '添加订阅'}
        description={
          name
            ? '改名会同步更新策略组里的引用。'
            : '机场一般会提供 Clash / Mihomo 订阅链接，粘贴到下面即可。'
        }
        footer={
          <>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button onClick={save} disabled={touched && !valid}>
              {name ? '保存' : '添加'}
            </Button>
          </>
        }
      >
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            save()
          }}
        >
          {form.kind === 'inline' ? (
            <p className="rounded-lg bg-muted px-3 py-2 text-sm text-muted-foreground">
              这是写在配置里的内联节点集合，节点本身请在 YAML
              页编辑；这里可以改名称、所在策略组和筛选。
            </p>
          ) : (
            <Field label="来源">
              <Segmented
                value={form.kind}
                onChange={(v) => set('kind', v)}
                options={[
                  { value: 'http', label: '订阅链接' },
                  { value: 'file', label: '设备上的文件' },
                ]}
              />
            </Field>
          )}

          {form.kind === 'http' && (
            <Field
              label="订阅链接"
              htmlFor="provider-url"
              error={show('url')}
              hint="链接里通常带着账号令牌，不要外传。Mio 会先下载一次，用来显示节点数和流量。"
            >
              <Input
                id="provider-url"
                value={form.url}
                onChange={(e) => setURL(e.target.value)}
                placeholder="https://…"
                autoFocus={!name}
                autoComplete="off"
              />
            </Field>
          )}
          {form.kind === 'file' && (
            <Field
              label="文件路径"
              htmlFor="provider-path"
              error={show('path')}
              hint="相对 Mihomo 的工作目录。"
            >
              <Input
                id="provider-path"
                value={form.path}
                onChange={(e) => set('path', e.target.value)}
                placeholder="./proxies/my.yaml"
              />
            </Field>
          )}

          <Field
            label="名称"
            htmlFor="provider-name"
            error={show('name')}
            hint="策略组用这个名称引用它。"
          >
            <Input
              id="provider-name"
              value={form.name}
              onChange={(e) => {
                setNameTouched(true)
                set('name', e.target.value)
              }}
              placeholder="例如 机场A"
            />
          </Field>

          {form.kind === 'http' && (
            <div className="grid gap-5 sm:grid-cols-2">
              <Field label="自动更新">
                <Select
                  value={form.interval}
                  onChange={(v) => set('interval', v)}
                  options={intervalOptions}
                  placeholder="不自动更新"
                />
              </Field>
              <Field label="通过哪个出口下载" hint="留空即直连，下载被墙时再改。">
                <div className="flex items-center gap-1">
                  <OutboundPicker
                    value={form.proxy}
                    onChange={(v) => set('proxy', v)}
                    include={['groups', 'builtins']}
                    placeholder="直连"
                  />
                  {form.proxy && <ClearButton onClick={() => set('proxy', '')} label="改为直连" />}
                </div>
              </Field>
            </div>
          )}

          <Field label="加入策略组" hint="勾选的策略组会通过 use 引用这个订阅里的全部节点。">
            <GroupChecklist
              groups={groups}
              value={form.groups}
              onChange={(v) => set('groups', v)}
              mode="use"
            />
          </Field>

          <Advanced open={advanced} onToggle={() => setAdvanced((a) => !a)}>
            <div className="grid gap-5 sm:grid-cols-2">
              <Field label="只保留名称匹配的节点" hint="正则，多个用 ` 分隔，例如 (?i)港|hk">
                <Input
                  value={form.filter}
                  onChange={(e) => set('filter', e.target.value)}
                  className="font-mono"
                />
              </Field>
              <Field label="排除名称匹配的节点" hint="正则，例如 到期|剩余|官网">
                <Input
                  value={form.excludeFilter}
                  onChange={(e) => set('excludeFilter', e.target.value)}
                  className="font-mono"
                />
              </Field>
              <Field label="排除协议" hint="用 | 分隔，例如 ss|http">
                <Input
                  value={form.excludeType}
                  onChange={(e) => set('excludeType', e.target.value)}
                  className="font-mono"
                />
              </Field>
              <Field label="所有节点的前置代理" hint="dialer-proxy：先连到它，再连节点。">
                <div className="flex items-center gap-1">
                  <OutboundPicker
                    value={form.dialer}
                    onChange={(v) => set('dialer', v)}
                    include={['groups', 'proxies']}
                    placeholder="不使用"
                  />
                  {form.dialer && (
                    <ClearButton onClick={() => set('dialer', '')} label="不使用前置代理" />
                  )}
                </div>
              </Field>
              <Field label="名称前缀" hint="加在每个节点名前面，用来区分多个机场。">
                <Input
                  value={form.prefix}
                  onChange={(e) => set('prefix', e.target.value)}
                  placeholder="例如 A | "
                />
              </Field>
              <Field label="名称后缀">
                <Input value={form.suffix} onChange={(e) => set('suffix', e.target.value)} />
              </Field>
            </div>

            <div className="grid gap-4 rounded-lg border p-3">
              <label className="flex items-center justify-between gap-3">
                <span className="grid gap-0.5">
                  <span className="text-sm font-medium">健康检查</span>
                  <span className="text-xs text-muted-foreground">
                    定期测试节点是否可用，客户端里能看到延迟。
                  </span>
                </span>
                <Switch checked={form.hcEnable} onCheckedChange={(v) => set('hcEnable', v)} />
              </label>
              {form.hcEnable && (
                <div className="grid gap-4 sm:grid-cols-2">
                  <Field label="测试地址" className="sm:col-span-2">
                    <Input
                      value={form.hcURL}
                      onChange={(e) => set('hcURL', e.target.value)}
                      placeholder="https://www.gstatic.com/generate_204"
                    />
                  </Field>
                  <Field label="间隔（秒）" error={show('hcInterval')}>
                    <Input
                      value={form.hcInterval}
                      onChange={(e) => set('hcInterval', e.target.value)}
                      placeholder="300"
                      inputMode="numeric"
                    />
                  </Field>
                  <Field label="超时（毫秒）" error={show('hcTimeout')}>
                    <Input
                      value={form.hcTimeout}
                      onChange={(e) => set('hcTimeout', e.target.value)}
                      placeholder="5000"
                      inputMode="numeric"
                    />
                  </Field>
                  <Field label="期望的状态码" hint="例如 204 或 200/204">
                    <Input
                      value={form.hcExpected}
                      onChange={(e) => set('hcExpected', e.target.value)}
                      placeholder="任意"
                    />
                  </Field>
                  <label className="flex items-center justify-between gap-3 self-end pb-2">
                    <span className="text-sm">只在使用时检查</span>
                    <Switch checked={form.hcLazy} onCheckedChange={(v) => set('hcLazy', v)} />
                  </label>
                </div>
              )}
            </div>

            {form.kind === 'http' && (
              <Field
                label="请求头"
                error={show('headers')}
                hint="每行一个「名称: 值」。有些机场按 User-Agent 返回不同格式，可以写 User-Agent: clash.meta"
              >
                <Textarea
                  value={form.headers}
                  onChange={(e) => set('headers', e.target.value)}
                  className="min-h-16 font-mono text-[12.5px]"
                  placeholder="User-Agent: clash.meta"
                />
              </Field>
            )}
          </Advanced>
          <button type="submit" hidden />
        </form>
      </SheetLayout>
    </SheetContent>
  )
}
