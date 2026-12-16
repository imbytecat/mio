import { useQuery } from '@tanstack/react-query'
import {
  ArrowUpRightIcon,
  CircleAlertIcon,
  CircleCheckIcon,
  PlusIcon,
  RocketIcon,
  XIcon,
} from 'lucide-react'
import { useMemo, useState, type FormEvent, type ReactNode } from 'react'
import { Link } from 'wouter'
import { navigate } from 'wouter/use-browser-location'

import { kindOf, providersOf } from '@/components/library/model'
import { DiagnosticList, goTo, usePublish } from '@/components/publish-dialog'
import { useTester } from '@/components/tester'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tooltip } from '@/components/ui/menu'
import { Card, Meter, Spinner } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { request } from '@/lib/intent'
import { readRows, splitRule } from '@/lib/rules'
import { librarySets } from '@/lib/rulesets'
import type { Diagnostic, SourceState, Usage } from '@/lib/types'
import { cn, formatBytes, formatDate, formatTime, modKey, timeAgo } from '@/lib/utils'
import { namedItems, seqOf, str } from '@/lib/yaml'
import { useDiagnostics, useDirty, useDoc, useEditor, useSyntaxError } from '@/store/editor'

type Tone = 'green' | 'amber' | 'red' | 'gray'

function Dot({ tone }: { tone: Tone }) {
  return <span className={cn('tone-dot size-1.5 shrink-0 rounded-full', `tone-${tone}`)} />
}

function count(n: number | null): string {
  return n === null ? '—' : n.toLocaleString('zh-CN')
}

function useLinks(profileId: string) {
  return useQuery({ queryKey: ['links', profileId], queryFn: () => api.links(profileId) })
}

/** Opens the 节点 page at a provider, or adding nodes when the library has none to pick. */
function openProxies(profileId: string, provider?: string, add = false) {
  navigate(`/p/${profileId}/proxies`)
  if (provider) request({ kind: 'proxy-provider', name: provider })
  else if (add) request({ kind: 'add-nodes' })
}

// Status ----------------------------------------------------------------------

function StatusCard({ profileId }: { profileId: string }) {
  const number = useEditor((s) => s.publishedNumber)
  const at = useEditor((s) => s.publishedAt)
  const dirty = useDirty()
  const openPublish = usePublish((s) => s.setOpen)
  const links = useLinks(profileId)
  const list = links.data ?? []
  const lastUsed = list.reduce((max, l) => Math.max(max, l.lastUsed), 0)
  const unpublished = number === null

  let linkText = '订阅链接'
  if (links.isSuccess) {
    linkText =
      list.length === 0
        ? '还没有订阅链接，创建一个让设备导入'
        : `${list.length} 个订阅链接 · ${lastUsed ? `设备${timeAgo(lastUsed)}更新过` : '还没有设备用过'}`
  }

  return (
    <Card className="overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-4 p-5">
        <div className="min-w-0">
          <p className="flex items-center gap-2 text-xs text-muted-foreground">
            <Dot tone={unpublished ? 'gray' : dirty ? 'amber' : 'green'} />
            {unpublished ? '未发布' : dirty ? '草稿有未发布的修改' : '已发布最新的修改'}
          </p>
          <p className="mt-2 text-2xl font-semibold tracking-tight tabular">
            {unpublished ? '还没有发布' : `第 ${number} 版`}
          </p>
          <p className="mt-1 text-sm text-muted-foreground">
            {unpublished ? (
              '设备只会拿到发布过的版本，发布第一版后订阅链接才能用。'
            ) : (
              <span title={formatTime(at)}>{timeAgo(at)}发布</span>
            )}
          </p>
        </div>
        <div className="flex items-center gap-2">
          {!unpublished && (
            <Button variant="ghost" asChild>
              <Link href="/history">历史版本</Link>
            </Button>
          )}
          {dirty && (
            <Tooltip content="检查并发布草稿" shortcut={`${modKey} S`}>
              <Button onClick={() => openPublish(true)}>
                <RocketIcon />
                发布
              </Button>
            </Tooltip>
          )}
        </div>
      </div>
      <Link
        href="/links"
        className="flex min-h-11 items-center gap-2 border-t px-5 py-3 text-sm text-muted-foreground transition-colors outline-none hover:bg-accent/40 hover:text-foreground focus-visible:bg-accent/40"
      >
        <span className="min-w-0 flex-1 truncate">{linkText}</span>
        <ArrowUpRightIcon className="size-3.5 shrink-0" />
      </Link>
    </Card>
  )
}

// Getting started -------------------------------------------------------------

interface Step {
  key: string
  title: string
  hint: string
  done: boolean
  action: string
  run: () => void
}

function GettingStarted({ steps, onHide }: { steps: Step[]; onHide: () => void }) {
  const done = steps.filter((s) => s.done).length
  const next = steps.find((s) => !s.done)
  return (
    <Card className="p-5">
      <div className="flex items-start justify-between gap-3">
        <div>
          <h2 className="text-sm font-medium">开始使用</h2>
          <p className="mt-0.5 text-xs text-muted-foreground tabular">
            已完成 {done} / {steps.length}
          </p>
        </div>
        <Tooltip content="不再显示">
          <Button variant="ghost" size="icon-sm" aria-label="不再显示" onClick={onHide}>
            <XIcon />
          </Button>
        </Tooltip>
      </div>
      <ol className="mt-3 grid gap-0.5">
        {steps.map((s, i) => {
          const current = s === next
          return (
            <li
              key={s.key}
              className={cn(
                'flex items-start gap-3 rounded-lg px-2.5 py-2',
                current && 'bg-muted/60',
              )}
            >
              {s.done ? (
                <CircleCheckIcon className="mt-0.5 size-4 shrink-0 text-success" />
              ) : (
                <span className="mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-full border text-[10px] text-muted-foreground tabular">
                  {i + 1}
                </span>
              )}
              <div className="min-w-0 flex-1">
                <p className={cn('text-sm', s.done ? 'text-muted-foreground' : 'font-medium')}>
                  {s.title}
                </p>
                {current && (
                  <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">{s.hint}</p>
                )}
              </div>
              {!s.done && (
                <Button size="sm" variant={current ? 'default' : 'ghost'} onClick={s.run}>
                  {s.action}
                </Button>
              )}
            </li>
          )
        })}
      </ol>
    </Card>
  )
}

// Numbers ---------------------------------------------------------------------

function Stat({
  href,
  label,
  value,
  sub,
  attention,
}: {
  href: string
  label: string
  value: number | null
  sub: ReactNode
  attention?: boolean
}) {
  return (
    <Link
      href={href}
      className="group rounded-xl outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
    >
      <Card className="h-full p-4 transition-colors group-hover:bg-accent/40">
        <div className="flex items-center justify-between text-xs text-muted-foreground">
          {label}
          <ArrowUpRightIcon className="size-3.5 opacity-0 transition-opacity group-hover:opacity-100" />
        </div>
        <p className="mt-3 text-3xl leading-none font-semibold tracking-tight tabular">
          {count(value)}
        </p>
        <p className="mt-3 flex items-center gap-1.5 text-xs text-muted-foreground">
          {attention && <Dot tone="amber" />}
          <span className="truncate">{sub}</span>
        </p>
      </Card>
    </Link>
  )
}

// Problems --------------------------------------------------------------------

const SHOWN = 6

function CardHeader({ title, aside }: { title: string; aside?: ReactNode }) {
  return (
    <div className="flex min-h-8 items-center justify-between gap-2 px-4 pt-4 pb-2">
      <h2 className="text-sm font-medium">{title}</h2>
      {aside}
    </div>
  )
}

function Problems({ profileId }: { profileId: string }) {
  const diagnostics = useDiagnostics()
  const syntax = useSyntaxError()
  const parseError = useEditor((s) => s.inspection?.error)
  const [all, setAll] = useState(false)
  const sorted = useMemo(
    () =>
      [...diagnostics].sort(
        (a: Diagnostic, b: Diagnostic) => Number(a.level !== 'error') - Number(b.level !== 'error'),
      ),
    [diagnostics],
  )
  const errors = sorted.filter((d) => d.level === 'error').length
  const warnings = sorted.length - errors
  const fatal = syntax ?? parseError ?? null

  const summary = [errors && `${errors} 个错误`, warnings && `${warnings} 个提醒`]
    .filter(Boolean)
    .join(' · ')

  return (
    <Card>
      <CardHeader
        title="问题"
        aside={
          !fatal &&
          summary && <span className="text-xs text-muted-foreground tabular">{summary}</span>
        }
      />
      <div className="px-2 pb-2">
        {fatal ? (
          <button
            type="button"
            onClick={() => navigate(`/p/${profileId}/yaml`)}
            className="flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent/60"
          >
            <CircleAlertIcon className="mt-0.5 size-4 shrink-0 text-destructive" />
            <span className="min-w-0 flex-1">
              配置无法解析：<span className="text-muted-foreground">{fatal}</span>
            </span>
          </button>
        ) : sorted.length === 0 ? (
          <p className="flex items-center justify-center gap-2 px-2 py-8 text-sm text-muted-foreground">
            <CircleCheckIcon className="size-4 text-success" />
            没有发现问题
          </p>
        ) : (
          <>
            <DiagnosticList
              items={all ? sorted : sorted.slice(0, SHOWN)}
              onPick={(d) => goTo(profileId, d)}
            />
            {sorted.length > SHOWN && (
              <Button
                variant="ghost"
                size="sm"
                className="mt-1 text-muted-foreground"
                onClick={() => setAll((v) => !v)}
              >
                {all ? '收起' : `显示全部 ${sorted.length} 个`}
              </Button>
            )}
          </>
        )}
      </div>
    </Card>
  )
}

// Subscriptions ---------------------------------------------------------------

function toneOf(state: SourceState | undefined): Tone {
  switch (state?.status) {
    case 'ok':
      return 'green'
    case 'stale':
      return 'amber'
    case 'error':
      return 'red'
    default:
      return 'gray'
  }
}

function statusText(state: SourceState | undefined): string {
  if (!state) return '正在检查…'
  switch (state.status) {
    case 'ok':
      return state.fetched ? `${timeAgo(state.fetched)}更新` : '已下载'
    case 'stale':
      return `最近一次更新失败，正在用${timeAgo(state.fetched ?? 0)}下载的内容`
    case 'pending':
      return '正在首次下载…'
    case 'error':
      return state.error || '下载失败'
    case 'local':
      return '自己的节点'
  }
}

function UsageLine({ usage }: { usage: Usage }) {
  const used = Math.max(0, usage.upload) + Math.max(0, usage.download)
  const total = Math.max(0, usage.total)
  if (total === 0 && used === 0 && !usage.expire) return null
  const days = usage.expire > 0 ? Math.ceil((usage.expire * 1000 - Date.now()) / 86_400_000) : null
  return (
    <div className="grid gap-1.5">
      {total > 0 && <Meter value={used / total} />}
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 text-xs text-muted-foreground tabular">
        <span>
          已用 {formatBytes(used)}
          {total > 0 ? ` / ${formatBytes(total)}` : ''}
        </span>
        {days !== null && (
          <span className={cn(days < 0 ? 'text-destructive' : days <= 7 && 'text-warning')}>
            {days < 0
              ? `已于 ${formatDate(usage.expire)}到期`
              : days === 0
                ? '今天到期'
                : `${formatDate(usage.expire)}到期${days <= 7 ? ` · 剩 ${days} 天` : ''}`}
          </span>
        )}
      </div>
    </div>
  )
}

function Subscriptions({
  profileId,
  names,
  empty,
}: {
  profileId: string
  names: string[]
  /** Whether the library has nothing to pick yet. */
  empty: boolean
}) {
  const states = useEditor((s) => s.inspection?.providers)
  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="订阅和自己的节点"
        aside={
          <Button
            variant="ghost"
            size="xs"
            onClick={() => openProxies(profileId, undefined, empty)}
          >
            <PlusIcon />
            添加
          </Button>
        }
      />
      {names.length === 0 ? (
        <p className="px-4 pt-2 pb-8 text-center text-sm leading-relaxed text-muted-foreground">
          还没有用上节点。在「节点」页勾选节点库里的订阅和节点，或者粘贴机场给的订阅地址添加新的。
        </p>
      ) : (
        <ul className="divide-y border-t">
          {names.map((name) => {
            const state = states?.[name]
            const busy = state?.status === 'pending' || state?.refreshing
            const counted =
              state &&
              (state.status === 'ok' || state.status === 'stale' || state.status === 'local')
            return (
              <li key={name}>
                <button
                  type="button"
                  onClick={() => openProxies(profileId, name)}
                  className="grid w-full gap-2 px-4 py-3 text-left transition-colors outline-none hover:bg-accent/40 focus-visible:bg-accent/40"
                >
                  <div className="flex items-center gap-2">
                    <span className="flex size-3 shrink-0 items-center justify-center">
                      {busy ? <Spinner className="size-3" /> : <Dot tone={toneOf(state)} />}
                    </span>
                    <span className="min-w-0 flex-1 truncate text-sm font-medium">{name}</span>
                    {counted && (
                      <span className="text-xs text-muted-foreground tabular">
                        {state.count.toLocaleString('zh-CN')} 个节点
                      </span>
                    )}
                  </div>
                  <p
                    className={cn(
                      'truncate pl-5 text-xs',
                      state?.status === 'error' ? 'text-destructive' : 'text-muted-foreground',
                    )}
                  >
                    {statusText(state)}
                  </p>
                  {state?.usage && (
                    <div className="pl-5">
                      <UsageLine usage={state.usage} />
                    </div>
                  )}
                </button>
              </li>
            )
          })}
        </ul>
      )}
    </Card>
  )
}

// Tester ----------------------------------------------------------------------

function TestDomain() {
  const [value, setValue] = useState('')
  const show = useTester((s) => s.show)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    show(value.trim() || undefined)
  }
  return (
    <Card className="p-4">
      <form onSubmit={submit} className="flex flex-wrap items-center gap-x-6 gap-y-3">
        <div className="min-w-48 flex-1">
          <h2 className="text-sm font-medium">测试分流</h2>
          <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">
            输入域名或 IP，看看会命中哪条规则、最后走哪个节点。随时可以按 {modKey} J 打开。
          </p>
        </div>
        <div className="flex w-full gap-2 sm:w-auto">
          <Input
            value={value}
            onChange={(e) => setValue(e.target.value)}
            placeholder="例如 youtube.com"
            aria-label="域名或 IP"
            className="sm:w-64"
          />
          <Button type="submit" variant="outline">
            测试
          </Button>
        </div>
      </form>
    </Card>
  )
}

// Page ------------------------------------------------------------------------

const GUIDE_KEY = 'mio-guide-hidden:'

export function OverviewPage() {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const doc = useDoc()
  const inspection = useEditor((s) => s.inspection)
  const publishedNumber = useEditor((s) => s.publishedNumber)
  const diagnostics = useDiagnostics()
  const openPublish = usePublish((s) => s.setOpen)
  const links = useLinks(profileId)
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  const [guideHidden, setGuideHidden] = useState(
    () => localStorage.getItem(GUIDE_KEY + profileId) === '1',
  )

  const draft = useMemo(() => {
    const rules = readRows(seqOf(doc, 'rules')).flatMap((r) =>
      r.kind === 'rule' && !r.disabled ? [r] : [],
    )
    const last = rules[rules.length - 1]
    const final = last ? splitRule(last.raw) : null
    return {
      sources: providersOf(doc).map((p) => ({
        name: p.name,
        id: p.id,
        set: kindOf(p, library.data) === 'nodes',
      })),
      loose: namedItems(doc, 'proxies').length,
      groups: namedItems(doc, 'proxy-groups').map((g) => ({
        name: g.name,
        // Mihomo hands an empty group this outbound instead.
        fallback: str(g.node.get('empty-fallback')) || 'COMPATIBLE',
      })),
      rules: rules.length,
      fallback: final?.type === 'MATCH' ? final.target : null,
      ruleSets: librarySets(doc).size,
    }
  }, [doc, library.data])

  const members = (name: string) => inspection?.groups[name]
  const emptyGroups = draft.groups.filter(({ name, fallback }) => {
    const g = members(name)
    if (!g || g.pending?.length) return false
    return g.members.length === 0 || (g.members.length === 1 && g.members[0] === fallback)
  }).length
  const setStates = Object.values(inspection?.ruleSets ?? {})
  const failedSets = setStates.filter((s) => s.status === 'error').length
  const pendingSets = setStates.filter((s) => s.status === 'pending').length

  // Ticked sources of the library; '' is a slot left to pick, null one to move into it.
  const picked = draft.sources.filter((s) => s.id)
  const subscriptions = picked.filter((s) => !s.set).length
  const sets = picked.length - subscriptions
  const slots = draft.sources.filter((s) => s.id === '').length
  const adopt = draft.loose > 0 || draft.sources.some((s) => s.id === null)
  const nodeSub =
    [
      subscriptions && `${subscriptions} 个订阅`,
      sets && `${sets} 组自己的节点`,
      slots && `${slots} 个待选用`,
      adopt && '有节点待移入节点库',
    ]
      .filter(Boolean)
      .join(' · ') || '还没有节点'
  const groupSub =
    draft.groups.length === 0
      ? '还没有策略组'
      : emptyGroups > 0
        ? `${emptyGroups} 个没有节点`
        : '都有可用的节点'
  const ruleSub = draft.fallback
    ? `兜底：${draft.fallback}`
    : draft.rules > 0
      ? '未匹配的连接直连'
      : '还没有规则'
  const setSub =
    failedSets > 0
      ? `${failedSets} 个下载失败`
      : pendingSets > 0
        ? `${pendingSets} 个正在下载`
        : draft.ruleSets > 0
          ? '都已下载'
          : '没有使用'

  const list = links.data ?? []
  const steps: Step[] = [
    {
      key: 'nodes',
      title: '选用节点',
      hint: '在「节点」页勾选节点库里的订阅和节点；节点库是空的就先粘贴机场给的订阅地址添加。',
      done: picked.length > 0,
      action: '选用节点',
      run: () => openProxies(profileId, undefined, library.data?.length === 0),
    },
    {
      key: 'groups',
      title: '检查策略组',
      hint: '确认每个策略组里都有节点。在客户端里切换节点，就是在策略组里选。',
      done:
        draft.groups.length > 0 &&
        emptyGroups === 0 &&
        !diagnostics.some((d) => d.level === 'error' && d.path[0] === 'proxy-groups'),
      action: '查看策略组',
      run: () => navigate(`/p/${profileId}/groups`),
    },
    {
      key: 'publish',
      title: '发布',
      hint: '设备只会拿到发布过的版本，以后的修改也要发布后才会生效。',
      done: publishedNumber !== null,
      action: '发布',
      run: () => openPublish(true),
    },
    {
      key: 'link',
      title: '创建订阅链接',
      hint: '每台设备或每个人用一个链接，以后可以单独停用。',
      done: list.length > 0,
      action: '创建链接',
      run: () => {
        navigate(`/p/${profileId}/links`)
        request({ kind: 'add-link' })
      },
    },
    {
      key: 'import',
      title: '导入到客户端',
      hint: '在 Clash Verge Rev、Mihomo Party 等客户端里添加订阅链接，或用手机扫码导入。',
      done: list.some((l) => l.uses > 0),
      action: '查看链接',
      run: () => navigate(`/p/${profileId}/links`),
    },
  ]
  const showGuide =
    !guideHidden && inspection !== null && links.isSuccess && steps.some((s) => !s.done)

  const hideGuide = () => {
    localStorage.setItem(GUIDE_KEY + profileId, '1')
    setGuideHidden(true)
  }

  return (
    <div className="mx-auto grid max-w-5xl gap-5 px-4 py-6 md:px-6">
      <StatusCard profileId={profileId} />
      {showGuide && <GettingStarted steps={steps} onHide={hideGuide} />}
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat
          href="/proxies"
          label="节点"
          value={inspection ? inspection.nodes.length : null}
          sub={nodeSub}
        />
        <Stat
          href="/groups"
          label="策略组"
          value={draft.groups.length}
          sub={groupSub}
          attention={emptyGroups > 0}
        />
        <Stat href="/rules" label="规则" value={draft.rules} sub={ruleSub} />
        <Stat
          href="~/rulesets"
          label="规则集合"
          value={draft.ruleSets}
          sub={setSub}
          attention={failedSets > 0}
        />
      </div>
      <div className="grid items-start gap-5 lg:grid-cols-2">
        <Problems profileId={profileId} />
        <Subscriptions
          profileId={profileId}
          names={draft.sources.map((s) => s.name)}
          empty={library.data?.length === 0}
        />
      </div>
      <TestDomain />
    </div>
  )
}
