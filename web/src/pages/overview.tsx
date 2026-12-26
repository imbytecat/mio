import { useQuery } from '@tanstack/react-query'
import {
  ArrowRightIcon,
  CircleCheckIcon,
  GlobeIcon,
  MonitorSmartphoneIcon,
  PlusIcon,
  RocketIcon,
  ServerIcon,
} from 'lucide-react'
import { useMemo, type ReactNode } from 'react'
import { Link } from 'wouter'
import { navigate } from 'wouter/use-browser-location'

import { DeviceStatus } from '@/components/devices/device-item'
import { iconOf } from '@/components/devices/model'
import { Notice } from '@/components/form/fields'
import { memberCount } from '@/components/groups/model'
import { kindOf, providersOf } from '@/components/library/model'
import { StatusText, UsageBlock } from '@/components/library/source-status'
import { DiagnosticList, goTo, levelOf, messagesOf, useProblems } from '@/components/problems'
import { usePublish } from '@/components/publish-dialog'
import { DraftPreviewButton } from '@/components/targets/output-preview'
import { useTargets } from '@/components/targets/targets'
import { Button } from '@/components/ui/button'
import { Item, Items } from '@/components/ui/item'
import { Card, Dot, Empty, SectionHeader, Spinner, type Tone } from '@/components/ui/misc'
import { Page } from '@/components/ui/page'
import { keyedItems, namedItems, seqOf } from '@/lib/config'
import { request, type Intent } from '@/lib/intent'
import { unavailable } from '@/lib/library'
import { queries } from '@/lib/query'
import { activeRules, readRules, splitRule } from '@/lib/rules'
import { librarySets } from '@/lib/rulesets'
import type { SourceState } from '@/lib/types'
import { cn, firstFew, formatCount, formatTime, timeAgo } from '@/lib/utils'
import { useDiagnostics, useDirty, useDoc, useEditor, useNothingReadable } from '@/store/editor'

/** Goes to another page of the profile, and has it start something. */
function go(page: string, intent?: Intent) {
  navigate(`/p/${useEditor.getState().profileId}/${page}`)
  if (intent) request(intent)
}

const openProvider = (name: string) => goTo({ path: ['proxy-providers', name] })

// Status ----------------------------------------------------------------------

interface Status {
  tone: Tone
  text: string
  /** What to do next; there is not always something. */
  next?: { label: string; icon?: ReactNode; run: () => void }
}

/** Whether nodes are what comes next: a new profile has none and no place to get them. */
const useWantsNodes = () =>
  useEditor(
    ({ inspection, publishedNumber }) =>
      publishedNumber === null &&
      inspection !== null &&
      Object.keys(inspection.providers).length === 0 &&
      inspection.nodes.length === 0,
  )

/** Where the profile is on its way to the devices, and what is in the way. */
function useStatus(): Status | null {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const inspection = useEditor((s) => s.inspection)
  const unchecked = useEditor((s) => s.unchecked !== null)
  const setup = useEditor((s) => s.publishedNumber === null)
  const wantsNodes = useWantsNodes()
  const problem = useDiagnostics().find((d) => d.level === 'error')
  const dirty = useDirty()
  const openPublish = usePublish((s) => s.setOpen)
  const devices = useQuery(queries.devices(profileId)).data
  if (problem)
    return {
      tone: 'red',
      text: dirty ? '需要检查' : '已发布的版本有错误',
      next: { label: '查看问题', run: () => goTo(problem) },
    }
  if (!inspection) return unchecked ? { tone: 'red', text: '检查失败' } : null

  const providers = Object.values(inspection.providers)
  if (setup && providers.some((state) => state.status === 'pending'))
    return { tone: 'gray', text: '正在获取节点' }
  if (wantsNodes)
    return {
      tone: 'gray',
      text: '还没有节点',
      next: {
        label: '添加节点',
        icon: <PlusIcon />,
        run: () => go('proxies', { kind: 'add-nodes' }),
      },
    }
  if (dirty)
    return {
      tone: setup ? 'gray' : 'amber',
      text: setup ? '未发布' : '有未发布的修改',
      next: {
        label: setup ? '首次发布' : '查看并发布',
        icon: <RocketIcon />,
        run: () => openPublish(true),
      },
    }
  if (devices?.length === 0)
    return {
      tone: 'green',
      text: '已发布',
      next: {
        label: '添加设备',
        icon: <PlusIcon />,
        run: () => go('devices', { kind: 'add-device' }),
      },
    }
  if (devices?.every((d) => d.uses === 0))
    return {
      tone: 'green',
      text: '已发布',
      next: { label: '导入客户端', run: () => go('devices') },
    }
  return { tone: 'green', text: '已发布' }
}

/** The way from nothing to a device that works. */
function Steps() {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const nodes = useEditor((s) => Boolean(s.inspection?.nodes.length))
  const published = useEditor((s) => s.publishedNumber !== null)
  const devices = useQuery(queries.devices(profileId)).data
  const used = devices?.some((d) => d.uses > 0) ?? false
  if (devices === undefined || (published && used)) return null
  return (
    <ol className="flex flex-wrap gap-x-6 gap-y-2 border-t px-5 py-3 sm:px-6">
      {[
        { label: '添加节点', done: nodes },
        { label: '发布配置', done: published },
        { label: '导入客户端', done: used },
      ].map(({ label, done }, i) => (
        <li
          key={label}
          className={cn(
            'flex items-center gap-1.5 text-xs',
            done ? 'text-success' : 'text-muted-foreground',
          )}
        >
          {done ? (
            <CircleCheckIcon className="size-4" aria-label="已完成" />
          ) : (
            <span className="grid size-4 place-items-center rounded-full border text-[10px]">
              {i + 1}
            </span>
          )}
          {label}
        </li>
      ))}
    </ol>
  )
}

function StatusCard() {
  const name = useEditor((s) => s.name)
  const number = useEditor((s) => s.publishedNumber)
  const at = useEditor((s) => s.publishedAt)
  const status = useStatus()
  const next = status?.next
  return (
    <Card className="overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-4 bg-gradient-to-br from-brand/[0.06] to-transparent p-5 sm:p-6">
        <div className="grid min-w-0 gap-1.5">
          <h2 className="truncate text-2xl font-semibold tracking-tight">{name}</h2>
          <p className="flex flex-wrap items-center gap-x-2 text-[13px] text-muted-foreground">
            {status?.text === '正在获取节点' || !status ? (
              <Spinner className="size-3.5" />
            ) : (
              <Dot tone={status.tone} />
            )}
            {status?.text ?? '正在检查'}
            {number !== null && (
              <Link className="hover:underline" href="/history" title={formatTime(at)}>
                第 {number} 版 · {timeAgo(at)}发布
              </Link>
            )}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <DraftPreviewButton size="default" />
          {next && (
            <Button onClick={next.run}>
              {next.icon ?? <ArrowRightIcon />}
              {next.label}
            </Button>
          )}
        </div>
      </div>
      <Steps />
    </Card>
  )
}

// Problems --------------------------------------------------------------------

/**
 * What is wrong with the version devices get, when the draft is another. Its
 * sources have changed since it was published.
 */
function PublishedProblems() {
  const id = useEditor((s) => s.profileId)
  const number = useEditor((s) => s.publishedNumber)
  const problems = useProblems(id) ?? []
  const drafted = useDiagnostics()
  if (!useDirty() || problems.length === 0) return null
  const messages = messagesOf(problems)
  const failing = levelOf(problems) === 'error'
  const fixed = !drafted.some((d) => d.level === 'error' || messages.includes(d.message))
  return (
    <Notice tone={failing ? 'danger' : 'warning'}>
      已发布的第 {number} 版有{failing ? '错误' : '警告'}：{firstFew(messages, '个')}。
      {fixed && `草稿没有这些问题，发布后${failing ? '设备就能恢复' : '即可解决'}。`}
    </Notice>
  )
}

function Problems() {
  const diagnostics = useDiagnostics()
  const wantsNodes = useWantsNodes()
  const sorted = useMemo(
    () =>
      diagnostics
        // That these are still to come is said above.
        .filter((d) => !(wantsNodes && d.code === 'goes-direct'))
        .sort((a, b) => Number(a.level !== 'error') - Number(b.level !== 'error')),
    [diagnostics, wantsNodes],
  )
  if (sorted.length === 0) return null
  return (
    <section className="grid gap-3">
      <SectionHeader title="问题" count={sorted.length} />
      <Card className="p-2">
        <DiagnosticList items={sorted} limit={6} onPick={goTo} />
      </Card>
    </section>
  )
}

// Numbers ---------------------------------------------------------------------

function Stat({
  href,
  label,
  value,
  note,
  attention = false,
}: {
  href: string
  label: string
  value: number | undefined
  /** Undefined for what is not known yet. */
  note: string | undefined
  attention?: boolean
}) {
  return (
    <Link
      href={href}
      className="grid min-w-0 gap-0.5 bg-card px-4 py-3 transition-colors outline-none hover:bg-accent/40 focus-visible:bg-accent/40"
    >
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className="text-xl font-semibold tracking-tight tabular-nums">
        {value === undefined ? '—' : formatCount(value)}
      </span>
      <span
        className={cn(
          'truncate text-xs text-muted-foreground',
          attention && 'font-medium text-warning',
        )}
        title={note}
      >
        {note ?? '\u00a0'}
      </span>
    </Link>
  )
}

function Numbers() {
  const doc = useDoc()
  const inspection = useEditor((s) => s.inspection)
  const { sources, groups, rules, final, ruleSets, ownSets } = useMemo(() => {
    const rules = activeRules(readRules(seqOf(doc, 'rules')))
    const last = rules.at(-1)
    const ruleSets = [...librarySets(doc).keys()]
    return {
      sources: providersOf(doc).length,
      groups: namedItems(doc, 'proxy-groups').map((g) => g.name),
      rules: rules.length,
      final: last ? splitRule(last.raw) : null,
      ruleSets,
      /** How many are written into the config itself. */
      ownSets: keyedItems(doc, 'rule-providers').length - ruleSets.length,
    }
  }, [doc])
  const empty = groups.filter((name) => {
    const group = inspection?.groups[name]
    return group && !group.pending?.length && memberCount(group) === 0
  }).length
  const states = ruleSets.map((name) => inspection?.ruleSets[name])
  const failed = states.filter(unavailable).length
  const pending = states.filter((s) => s?.status === 'pending').length

  return (
    <Card className="grid grid-cols-2 gap-px overflow-hidden bg-border sm:grid-cols-4">
      <Stat
        href="/proxies"
        label="节点"
        value={inspection?.nodes.length}
        note={`${sources} 个来源`}
      />
      <Stat
        href="/groups"
        label="策略组"
        value={groups.length}
        note={inspection ? (empty > 0 ? `${empty} 个没有成员` : '都有成员') : undefined}
      />
      <Stat
        href="/rules"
        label="规则"
        value={rules}
        note={final?.type === 'MATCH' ? `其余走 ${final.outbound}` : '其余直连'}
      />
      <Stat
        href="/rules"
        label="规则集"
        value={ruleSets.length + ownSets}
        note={
          failed > 0
            ? `${failed} 个无法读取`
            : ownSets > 0
              ? `${ownSets} 个直接写在配置里`
              : pending > 0
                ? `${pending} 个正在下载`
                : ruleSets.length === 0
                  ? '未使用'
                  : inspection
                    ? '已就绪'
                    : undefined
        }
        attention={failed > 0 || ownSets > 0}
      />
    </Card>
  )
}

// Where nodes come from and where they go ------------------------------------

function Sources() {
  const doc = useDoc()
  const library = useQuery(queries.sources).data
  const states = useEditor((s) => s.inspection?.providers)
  const providers = providersOf(doc)
  return (
    <section className="grid grid-cols-1 content-start gap-3">
      <SectionHeader
        title="节点来源"
        actions={
          <Button variant="ghost" size="xs" onClick={() => go('proxies', { kind: 'add-nodes' })}>
            <PlusIcon />
            添加
          </Button>
        }
      />
      {providers.length === 0 ? (
        <Card>
          <Empty className="py-8" title="还没有节点来源">
            添加订阅或自己的节点。
          </Empty>
        </Card>
      ) : (
        <Items>
          {providers.map((p) => {
            const state: SourceState | undefined =
              states?.[p.name] ?? library?.find((s) => s.id === p.id)?.state
            return (
              <Item
                key={p.name}
                icon={kindOf(p, library) === 'nodes' ? ServerIcon : GlobeIcon}
                name={p.name}
                detail={
                  p.id === '' ? '等待选择来源' : state ? <StatusText state={state} /> : '正在检查…'
                }
                onOpen={() => openProvider(p.name)}
              >
                {state?.usage && (
                  <div className="px-3 pb-3 sm:px-4">
                    <UsageBlock state={state} />
                  </div>
                )}
              </Item>
            )
          })}
        </Items>
      )}
    </section>
  )
}

function Devices() {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const targets = useTargets().data
  const devices = useQuery({
    ...queries.devices(profileId),
    refetchInterval: 15_000,
  }).data
  return (
    <section className="grid grid-cols-1 content-start gap-3">
      <SectionHeader
        title="设备"
        actions={
          <Button variant="ghost" size="xs" onClick={() => go('devices', { kind: 'add-device' })}>
            <PlusIcon />
            添加
          </Button>
        }
      />
      {devices?.length === 0 ? (
        <Card>
          <Empty className="py-8" title="还没有设备">
            发布后，为每台设备生成一个配置链接。
          </Empty>
        </Card>
      ) : (
        <Items>
          {devices?.map((device) => (
            <Item
              key={device.id}
              icon={
                targets
                  ? iconOf(
                      device,
                      targets.find((t) => t.id === device.target),
                    )
                  : MonitorSmartphoneIcon
              }
              name={device.name}
              detail={<DeviceStatus device={device} />}
              onOpen={() => go('devices')}
            />
          ))}
        </Items>
      )}
    </section>
  )
}

export function OverviewPage() {
  const nothing = useNothingReadable()
  return (
    <Page>
      <StatusCard />
      <PublishedProblems />
      <Problems />
      {!nothing && <Numbers />}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {!nothing && <Sources />}
        <Devices />
      </div>
    </Page>
  )
}
