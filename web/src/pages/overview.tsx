import { useQuery } from '@tanstack/react-query'
import {
  ArrowUpRightIcon,
  CircleAlertIcon,
  CircleCheckIcon,
  PlusIcon,
  RocketIcon,
  ArrowRightIcon,
  ListPlusIcon,
  SmartphoneIcon,
} from 'lucide-react'
import { useMemo, useState, type FormEvent, type ReactNode } from 'react'
import { Link } from 'wouter'
import { navigate } from 'wouter/use-browser-location'

import { OutputLabel } from '@/components/distribution/format-label'
import { DraftPreviewButton } from '@/components/distribution/output-preview'
import { kindOf, providersOf } from '@/components/library/model'
import { DiagnosticList, goTo, usePublish } from '@/components/publish-dialog'
import { useTester } from '@/components/tester'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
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
  const name = useEditor((s) => s.name)
  const inspection = useEditor((s) => s.inspection)
  const errors = useDiagnostics().filter((d) => d.level === 'error')
  const dirty = useDirty()
  const openPublish = usePublish((s) => s.setOpen)
  const links = useLinks(profileId)
  const list = links.data ?? []
  const used = list.reduce((time, l) => Math.max(time, l.lastUsed), 0)
  const setup = number === null
  const failed = Object.entries(inspection?.providers ?? {}).find(
    ([, state]) => state.status === 'error',
  )
  const noSource =
    setup &&
    inspection &&
    Object.keys(inspection.providers).length === 0 &&
    !inspection.nodes.length
  const waiting =
    setup && Object.values(inspection?.providers ?? {}).some((s) => s.status === 'pending')
  const firstDevice = links.isSuccess && !list.length
  const problem = errors[0]
  const goDevice = () => {
    navigate('/p/' + profileId + '/links')
    if (firstDevice) request({ kind: 'add-link' })
  }
  const action = problem
    ? { label: '查看问题', click: () => goTo(profileId, problem) }
    : failed
      ? { label: '检查节点', click: () => openProxies(profileId, failed[0]) }
      : noSource
        ? { label: '添加节点', click: () => openProxies(profileId, undefined, true) }
        : dirty
          ? { label: setup ? '首次发布' : '查看并发布', click: () => openPublish(true) }
          : { label: firstDevice ? '添加设备' : used ? '管理设备' : '导入客户端', click: goDevice }
  const status =
    problem || failed
      ? '需要检查'
      : waiting
        ? '正在获取节点'
        : setup
          ? '未发布'
          : dirty
            ? '有未发布的修改'
            : '已发布'
  return (
    <Card className="overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-4 bg-gradient-to-br from-brand/[0.06] to-transparent p-5 sm:p-6">
        <div className="grid min-w-0 gap-2">
          <p className="flex items-center gap-2 text-xs text-muted-foreground">
            <Dot tone={problem || failed ? 'red' : setup ? 'gray' : dirty ? 'amber' : 'green'} />
            {status} <OutputLabel />
            {number !== null && (
              <Link className="hover:underline" href="/history" title={formatTime(at)}>
                · 第 {number} 版 · {timeAgo(at)}
              </Link>
            )}
          </p>
          <h1 className="truncate text-2xl font-semibold tracking-tight">{name}</h1>
          {number !== null && (
            <span className="text-sm text-muted-foreground">
              {list.length} 个设备链接{used ? ' · ' + timeAgo(used) + '获取配置' : ''}
            </span>
          )}
        </div>
        <Button onClick={action.click} disabled={!inspection || !!waiting}>
          {waiting ? (
            <Spinner />
          ) : dirty && !noSource && !problem && !failed ? (
            <RocketIcon />
          ) : (
            <ArrowRightIcon />
          )}
          {waiting ? '正在下载' : action.label}
        </Button>
      </div>
      {(setup || !used) && (
        <div className="flex gap-3 border-t px-5 py-3 sm:gap-6">
          {[
            { label: '选用节点', done: !!inspection?.nodes.length },
            { label: '发布配置', done: !setup },
            { label: '导入客户端', done: !!used },
          ].map(({ label, done }, i) => (
            <span
              key={label}
              className={cn(
                'flex items-center gap-1.5 text-xs',
                done ? 'text-success' : 'text-muted-foreground',
              )}
            >
              {done ? (
                <CircleCheckIcon className="size-3.5" />
              ) : (
                <span className="grid size-4 place-items-center rounded-full border text-[10px]">
                  {i + 1}
                </span>
              )}
              {label}
            </span>
          ))}
        </div>
      )}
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

  if (!fatal && !sorted.length) return null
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
            未发现问题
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
      return `更新失败，使用${timeAgo(state.fetched ?? 0)}下载的内容`
    case 'pending':
      return '正在首次下载…'
    case 'error':
      return state.error || '下载失败'
    case 'local':
      return '自建节点'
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

function Subscriptions({ profileId, names }: { profileId: string; names: string[] }) {
  const states = useEditor((s) => s.inspection?.providers)
  return (
    <Card className="overflow-hidden">
      <CardHeader
        title="节点来源"
        aside={
          <Button variant="ghost" size="xs" onClick={() => openProxies(profileId, undefined, true)}>
            <PlusIcon />
            添加
          </Button>
        }
      />
      {names.length === 0 ? (
        <p className="px-4 pt-2 pb-8 text-center text-sm leading-relaxed text-muted-foreground">
          暂无节点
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
          <p className="mt-0.5 hidden text-xs leading-relaxed text-muted-foreground sm:block">
            {modKey} J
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

export function OverviewPage() {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const doc = useDoc()
  const inspection = useEditor((s) => s.inspection)
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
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
      sets && `${sets} 个自建节点来源`,
      slots && `${slots} 个来源待关联`,
      adopt && '存在待导入节点',
    ]
      .filter(Boolean)
      .join(' · ') || '暂无节点'
  const groupSub =
    draft.groups.length === 0
      ? '暂无策略组'
      : emptyGroups > 0
        ? `${emptyGroups} 个策略组无成员`
        : '成员已配置'
  const ruleSub = draft.fallback
    ? `默认出口：${draft.fallback}`
    : draft.rules > 0
      ? '未匹配的连接直连'
      : '暂无规则'
  const setSub =
    failedSets > 0
      ? `${failedSets} 个下载失败`
      : pendingSets > 0
        ? `${pendingSets} 个正在下载`
        : draft.ruleSets > 0
          ? '已就绪'
          : '未使用'

  return (
    <div className="mx-auto grid max-w-4xl grid-cols-1 gap-4 px-4 py-6 md:px-6">
      <StatusCard profileId={profileId} />
      <Problems profileId={profileId} />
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
          href="/rules"
          label="规则集"
          value={draft.ruleSets}
          sub={setSub}
          attention={failedSets > 0}
        />
      </div>
      <div className="flex flex-wrap gap-2">
        <DraftPreviewButton />
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            navigate('/p/' + profileId + '/rules')
            request({ kind: 'add-rule' })
          }}
        >
          <ListPlusIcon />
          添加规则
        </Button>
        <Button variant="outline" size="sm" asChild>
          <Link href="/links">
            <SmartphoneIcon />
            设备与订阅
          </Link>
        </Button>
        <Button variant="ghost" size="sm" asChild>
          <Link href="/history">历史版本</Link>
        </Button>
      </div>
      {draft.sources.length > 0 && (
        <Subscriptions profileId={profileId} names={draft.sources.map((s) => s.name)} />
      )}
      <TestDomain />
    </div>
  )
}
