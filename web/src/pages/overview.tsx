import { useQuery } from '@tanstack/react-query'
import { ArrowRightIcon, PlusIcon, QrCodeIcon, RocketIcon } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { Link } from 'wouter'
import { navigate } from 'wouter/use-browser-location'

import { DeviceItem } from '@/components/devices/device-item'
import { DeviceDialogs, type About } from '@/components/devices/dialogs'
import { newDevice } from '@/components/devices/model'
import { Notice } from '@/components/form/fields'
import { memberCount } from '@/components/groups/model'
import { iconOf } from '@/components/library/model'
import { offMark, StatusText, Usage } from '@/components/library/source-status'
import { useProviders } from '@/components/library/use-providers'
import { DraftPreviewButton } from '@/components/output-preview'
import { DiagnosticList, goTo, levelOf, messagesOf, useProblems } from '@/components/problems'
import { usePublish } from '@/components/publish-dialog'
import { Button } from '@/components/ui/button'
import { Item, Items } from '@/components/ui/item'
import { Card, Dot, Empty, SectionHeader, Spinner, type Tone } from '@/components/ui/misc'
import { Page } from '@/components/ui/page'
import { isOff, keyedItems, namedItems, seqOf } from '@/lib/config'
import { request, type Intent } from '@/lib/intent'
import { cacheOf, unavailable } from '@/lib/library'
import { queries } from '@/lib/query'
import { activeRules, readRules, splitRule } from '@/lib/rules'
import { librarySets } from '@/lib/rulesets'
import { cn, firstFew, formatCount, formatTime, timeAgo } from '@/lib/utils'
import {
  useDiagnostics,
  useDirty,
  useDoc,
  useEditor,
  useNothingReadable,
  useOutboundNames,
} from '@/store/editor'

/** Goes to another page of the profile, and has it start something. */
function go(page: string, intent?: Intent) {
  navigate(`/p/${useEditor.getState().profileId}/${page}`)
  if (intent) request(intent)
}

const openProvider = (key: string) => goTo({ path: ['proxy-providers', key] })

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

/** Opens a dialog about a device. */
type Show = (about: About) => void

/** Where the profile is on its way to the devices, and what is in the way. */
function useStatus(show: Show): Status | null {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const inspection = useEditor((s) => s.inspection)
  const unchecked = useEditor((s) => s.unchecked !== null)
  const setup = useEditor((s) => s.publishedNumber === null)
  const wantsNodes = useWantsNodes()
  const errors = useDiagnostics().filter((d) => d.level === 'error')
  const dirty = useDirty()
  const openPublish = usePublish((s) => s.setOpen)
  const devices = useQuery(queries.devices(profileId)).data
  const [error] = errors
  if (error)
    return {
      tone: 'red',
      text: dirty
        ? `有 ${errors.length} 个错误`
        : `已发布的版本有 ${errors.length} 个错误，设备无法更新`,
      next: { label: '查看问题', run: () => goTo(error) },
    }
  if (!inspection) return unchecked ? { tone: 'red', text: '检查失败' } : null

  const providers = Object.values(inspection.providers)
  if (setup && providers.some((state) => state.status === 'pending'))
    return { tone: 'gray', text: '正在获取节点' }
  if (wantsNodes)
    return {
      tone: 'gray',
      text: '暂无节点',
      next: {
        label: '添加节点',
        icon: <PlusIcon />,
        run: () => go('proxies', { kind: 'add-nodes' }),
      },
    }
  // The first device has the profile published.
  if (dirty && (!setup || devices?.length))
    return {
      tone: 'amber',
      text: '有未发布的修改',
      next: { label: '发布', icon: <RocketIcon />, run: () => openPublish(true) },
    }
  const text = setup ? '已就绪' : '已发布'
  if (devices?.length === 0)
    return {
      tone: 'green',
      text,
      next: {
        label: '添加设备',
        icon: <PlusIcon />,
        run: () => show({ what: 'add', start: newDevice(devices, profileId) }),
      },
    }
  const [device] = devices ?? []
  if (device && devices?.every((d) => d.uses === 0))
    return {
      tone: 'green',
      text,
      next: {
        label: `导入到“${device.name}”`,
        icon: <QrCodeIcon />,
        run: () => show({ what: 'import', device }),
      },
    }
  return { tone: 'green', text }
}

function StatusCard({ show }: { show: Show }) {
  const name = useEditor((s) => s.name)
  const number = useEditor((s) => s.publishedNumber)
  const at = useEditor((s) => s.publishedAt)
  const status = useStatus(show)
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
                第 {number} 版 · {timeAgo(at)}
              </Link>
            )}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <DraftPreviewButton size="default" />
          {next && (
            <Button onClick={next.run}>
              {next.icon ?? <ArrowRightIcon />}
              <span className="max-w-48 truncate">{next.label}</span>
            </Button>
          )}
        </div>
      </div>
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
      已发布的第 {number} 版有{failing ? '错误，设备无法更新' : '警告'}：{firstFew(messages, '个')}
      。{fixed && '发布当前修改即可解决。'}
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
  /** Undefined as long as it is not known. */
  value: number | undefined
  /** What the number does not tell, if there is anything. */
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

/** What devices get of it all, so without what is switched off. */
function Numbers() {
  const doc = useDoc()
  const inspection = useEditor((s) => s.inspection)
  const { groups, proxies } = useOutboundNames()
  const { stopped, rules, final, ruleSets, ownSets } = useMemo(() => {
    const rules = activeRules(readRules(seqOf(doc, 'rules')))
    const last = rules.at(-1)
    const ruleSets = [...librarySets(doc).keys()]
    return {
      stopped: namedItems(doc, 'proxy-groups').filter((g) => isOff(g.node)).length,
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
  const sources = useProviders().filter(
    ({ key, node }) => !isOff(node) && inspection?.providers[key]?.status !== 'disabled',
  )
  const states = ruleSets.map((key) => inspection?.ruleSets[key])
  const failed = states.filter(unavailable).length
  const pending = states.filter((s) => s?.status === 'pending').length
  const sets = ruleSets.length + ownSets

  return (
    <Card className="grid grid-cols-2 gap-px overflow-hidden bg-border max-sm:[&>:last-child:nth-child(odd)]:col-span-2 sm:auto-cols-fr sm:grid-flow-col sm:grid-cols-none">
      <Stat
        href="/proxies"
        label="节点"
        value={inspection ? proxies.length : undefined}
        note={`${sources.length} 个来源`}
      />
      <Stat
        href="/groups"
        label="策略组"
        value={groups.length}
        note={empty > 0 ? `${empty} 个没有成员` : stopped > 0 ? `${stopped} 个已停用` : undefined}
      />
      <Stat
        href="/rules"
        label="规则"
        value={rules}
        note={final?.type === 'MATCH' ? `其余使用“${final.outbound}”` : '其余直连'}
      />
      {sets > 0 && (
        <Stat
          href="/rules"
          label="规则集"
          value={sets}
          note={
            failed > 0
              ? `${failed} 个无法读取`
              : ownSets > 0
                ? `${ownSets} 个直接定义在配置中`
                : pending > 0
                  ? `${pending} 个正在下载`
                  : undefined
          }
          attention={failed > 0 || ownSets > 0}
        />
      )}
    </Card>
  )
}

// Where nodes come from and where they go ------------------------------------

function Sources() {
  const library = useQuery(queries.sources).data
  const states = useEditor((s) => s.inspection?.providers)
  const providers = useProviders()
  return (
    <section className="grid grid-cols-1 content-start gap-3">
      <SectionHeader
        title="节点来源"
        actions={
          <Button
            variant="ghost"
            size="xs"
            aria-label="添加节点"
            onClick={() => go('proxies', { kind: 'add-nodes' })}
          >
            <PlusIcon />
            添加
          </Button>
        }
      />
      {providers.length === 0 ? (
        <Card>
          <Empty className="py-8" title="暂无节点" />
        </Card>
      ) : (
        <Items>
          {providers.map((p) => {
            const source = library?.find((s) => s.id === p.id)
            const state = states?.[p.key] ?? source?.state
            const off = offMark(isOff(p.node), source)
            return (
              <Item
                key={p.key}
                icon={iconOf(source)}
                dot={state && cacheOf({ kind: source?.kind, state })}
                name={p.name}
                off={off}
                detail={
                  p.id === '' ? (
                    '等待选择来源'
                  ) : state ? (
                    <StatusText of={source ?? { kind: 'subscription' }} state={state} />
                  ) : (
                    '正在检查…'
                  )
                }
                onOpen={() => openProvider(p.key)}
              >
                {state && <Usage state={state} className={off ? 'opacity-50' : ''} />}
              </Item>
            )
          })}
        </Items>
      )}
    </section>
  )
}

function Devices({ show }: { show: Show }) {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const devices = useQuery({
    ...queries.devices(profileId),
    refetchInterval: 15_000,
  }).data
  return (
    <section className="grid grid-cols-1 content-start gap-3">
      <SectionHeader
        title="设备"
        actions={
          <Button
            variant="ghost"
            size="xs"
            aria-label="添加设备"
            onClick={() => show({ what: 'add', start: newDevice(devices ?? [], profileId) })}
          >
            <PlusIcon />
            添加
          </Button>
        }
      />
      {devices?.length === 0 ? (
        <Card>
          <Empty className="py-8" title="暂无设备" />
        </Card>
      ) : (
        <Items>
          {devices?.map((device) => (
            <DeviceItem key={device.id} device={device} onOpen={() => go('devices')} />
          ))}
        </Items>
      )}
    </section>
  )
}

export function OverviewPage() {
  const nothing = useNothingReadable()
  const [about, show] = useState<About | null>(null)
  return (
    <Page>
      <StatusCard show={show} />
      <PublishedProblems />
      <Problems />
      {!nothing && <Numbers />}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {!nothing && <Sources />}
        <Devices show={show} />
      </div>
      <DeviceDialogs about={about} show={show} />
    </Page>
  )
}
