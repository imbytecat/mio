import { useQuery } from '@tanstack/react-query'
import {
  ArrowDownIcon,
  CircleHelpIcon,
  CornerDownRightIcon,
  ListTreeIcon,
  PlusIcon,
  ScanSearchIcon,
  SkipForwardIcon,
} from 'lucide-react'
import { useDeferredValue, useMemo, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { create } from 'zustand'

import { isGroupType, memberCount, readGroup, TYPE_INFO } from '@/components/groups/model'
import { conditionOf, guesses, newRule } from '@/components/rules/condition'
import { ConditionLabel } from '@/components/rules/condition-picker'
import { editRules } from '@/components/rules/model'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Segmented } from '@/components/ui/menu'
import { Badge, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { CLIENTS, findNamed } from '@/lib/config'
import { request } from '@/lib/intent'
import { queries } from '@/lib/query'
import { activeRules, newRuleItem, removeEntry, splitRule } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import type { Resolution, RuleSet, Inspection } from '@/lib/types'
import { cn, formatCount } from '@/lib/utils'
import { docOf, type Doc } from '@/lib/yaml/doc'
import { useEditor } from '@/store/editor'

import { BUILTIN_HINT, OutboundPicker } from './outbound-picker'

export const useTester = create<{
  open: boolean
  /** What to test first. */
  destination: string
  show: (destination?: string) => void
  hide: () => void
}>((set) => ({
  open: false,
  destination: '',
  show: (to) => set((s) => ({ open: true, destination: to ?? s.destination })),
  hide: () => set({ open: false }),
}))

/** Where a rule leads, one step after the other. */
function Way({
  way,
  doc,
  groups,
  live,
}: {
  way: string[]
  doc: Doc
  groups: Inspection['groups'] | undefined
  live: boolean
}) {
  const [outbound, ...rest] = way
  if (outbound === undefined) return null
  const found = findNamed(doc, 'proxy-groups', outbound)
  if (!found) {
    const hint = BUILTIN_HINT.get(outbound)
    return (
      <div className="flex items-center gap-2 text-sm">
        <Badge
          variant={
            outbound === 'REJECT' || outbound === 'REJECT-DROP' ? 'destructive' : 'secondary'
          }
        >
          {outbound}
        </Badge>
        {hint && <span className="text-muted-foreground">{hint}</span>}
      </div>
    )
  }
  const { type } = readGroup(found)
  const list = groups?.[outbound]
  const members = list?.members ?? []
  return (
    <div className="grid gap-1.5">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <button
          type="button"
          disabled={live}
          className="font-medium enabled:hover:underline"
          onClick={() => {
            useTester.getState().hide()
            navigate(`/p/${useEditor.getState().profileId}/groups`)
            request({ kind: 'group', name: outbound })
          }}
        >
          {outbound}
        </button>
        <Badge variant="outline">{isGroupType(type) ? TYPE_INFO[type].label : '类型未知'}</Badge>
        {list && (
          <span className="text-xs text-muted-foreground">
            {memberCount(list) > 0
              ? `${formatCount(memberCount(list))} 个成员`
              : list.fallback || list.pending?.length
                ? '没有成员'
                : '没有成员，直接连接'}
            {list.pending?.length ? `，${list.pending.length} 个订阅正在加载` : ''}
          </span>
        )}
      </div>
      {!list?.fallback && members.length > 0 && (
        <div className="flex flex-wrap gap-1">
          {members.slice(0, 12).map((m) => (
            <span key={m} className="rounded bg-muted px-1.5 py-0.5 text-xs">
              {m}
            </span>
          ))}
          {members.length > 12 && (
            <span className="px-1 text-xs text-muted-foreground">
              等 {formatCount(members.length)} 个
            </span>
          )}
        </div>
      )}
      {rest.length > 0 && (
        <div className="flex gap-2 pl-1">
          <CornerDownRightIcon className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
          <div className="grid gap-1">
            <span className="text-xs text-muted-foreground">
              {list?.fallback ? '备用出口' : type === 'select' ? '默认成员' : '唯一成员'}
            </span>
            <Way way={rest} doc={doc} groups={groups} live={live} />
          </div>
        </div>
      )}
    </div>
  )
}

/** A rule the way the rules list reads it, with sets by their library name. */
function RuleText({
  rule,
  sets,
  whole = false,
  className,
}: {
  rule: string
  sets: Map<string, RuleSet>
  /** Says where it goes too, for rules without the chain below them. */
  whole?: boolean
  className?: string
}) {
  const parts = splitRule(rule)
  const condition = conditionOf(parts, sets)
  // The condition says itself what it goes by.
  const params = parts.params.filter((p) => p !== 'src')
  if (!condition && parts.type !== 'MATCH')
    return <Mono className={cn('min-w-0 break-all', className)}>{rule}</Mono>
  return (
    <span
      title={rule}
      className={cn(
        'flex min-w-0 items-center gap-2 text-sm [&_svg]:size-3.5 [&_svg]:shrink-0 [&_svg]:text-muted-foreground',
        className,
      )}
    >
      {condition ? <ConditionLabel value={condition} /> : '其余所有连接'}
      {params.length > 0 && (
        <Mono className="shrink-0 text-xs text-muted-foreground">{params.join(',')}</Mono>
      )}
      {whole && (
        <span className="shrink-0">
          <span className="text-muted-foreground">→ </span>
          {parts.outbound}
        </span>
      )}
    </span>
  )
}

/** Rules before the one that decides, each with what there is to know about it. */
function Passed({
  icon,
  title,
  rules,
  note,
  className,
  sets,
  reveal,
}: {
  icon: ReactNode
  title: string
  rules: Resolution['unknown']
  note: string
  className: string
  sets: Map<string, RuleSet>
  /** Goes to a rule by its number; not there for a version that is not open. */
  reveal: ((index: number) => void) | undefined
}) {
  if (rules.length === 0) return null
  return (
    <div className={cn('grid grid-cols-1 gap-1.5 rounded-lg p-3', className)}>
      <div className="flex items-center gap-1.5 text-sm font-medium [&_svg]:size-4 [&_svg]:shrink-0">
        {icon}
        {title}
      </div>
      <ul className="grid grid-cols-1 gap-1">
        {rules.slice(0, SHOWN).map((r) => (
          <li key={r.index} className="flex gap-2 text-xs">
            <button
              type="button"
              className="shrink-0 tabular-nums text-muted-foreground enabled:hover:underline"
              disabled={!reveal}
              onClick={() => reveal?.(r.index)}
            >
              #{r.index + 1}
            </button>
            <div className="min-w-0 flex-1 sm:flex sm:justify-between sm:gap-4">
              <RuleText rule={r.rule} sets={sets} whole className="text-xs" />
              <p className="shrink-0 text-muted-foreground">{r.reason}</p>
            </div>
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground">
        {rules.length > SHOWN && `另有 ${formatCount(rules.length - SHOWN)} 条。`}
        {note}
      </p>
    </div>
  )
}
const SHOWN = 6

/** What the rules have to say about a connection. */
function Outcome({
  res,
  doc,
  sets,
  groups,
  live,
  reveal,
}: {
  res: Resolution
  doc: Doc
  sets: Map<string, RuleSet>
  groups: Inspection['groups'] | undefined
  live: boolean
  reveal: (index: number) => void
}) {
  const { match, unknown, skipped, addresses } = res
  const passed = { sets, reveal: live ? undefined : reveal }
  return (
    <>
      <div className="text-xs wrap-anywhere text-muted-foreground">
        {res.asked && `${res.asked} → `}
        {res.host || addresses[0]}
        {res.host && addresses.length > 0 && ` (${addresses.join('、')})`} · 端口 {res.port} ·{' '}
        {res.network.toUpperCase()}
        {(res.asked || (res.host && addresses.length > 0)) && ' · 来自 hosts'}
      </div>
      {res.mode && (
        <p className="rounded-lg bg-warning/8 p-3 text-sm">
          {res.mode === 'direct'
            ? '运行模式是「直连」，不看规则，所有连接都直接连接。'
            : '运行模式是「全局」，不看规则，所有连接都使用客户端里为 GLOBAL 选择的出口。'}
          下面是切换到「规则」模式后的结果。
        </p>
      )}
      <Passed
        {...passed}
        icon={<CircleHelpIcon className="text-warning" />}
        title={`${unknown.length} 条更高优先级的规则需由客户端判断`}
        rules={unknown}
        note="客户端将优先使用首条匹配的规则。"
        className="bg-warning/8"
      />
      <Passed
        {...passed}
        icon={<SkipForwardIcon className="text-muted-foreground" />}
        title={`${skipped.length} 条匹配的规则会被跳过`}
        rules={skipped}
        note={['这是 Mihomo 的做法。', ...new Set(skipped.map((r) => r.elsewhere))].join('')}
        className="bg-muted/60"
      />
      {unknown.length + skipped.length > 0 && (
        <ArrowDownIcon className="mx-auto size-4 text-muted-foreground" />
      )}
      {match ? (
        <div className="grid grid-cols-1 gap-3 rounded-lg border p-3">
          <div className="flex items-start gap-2">
            <Badge className="tabular-nums">#{match.index + 1}</Badge>
            <div className="min-w-0 flex-1">
              <RuleText rule={match.rule} sets={sets} />
              {(match.detail || match.group) && (
                <p className="mt-0.5 text-xs wrap-anywhere text-muted-foreground">
                  {[match.detail && `命中 ${match.detail}`, match.group && `分组「${match.group}」`]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
              )}
            </div>
            {!live && (
              <Button variant="ghost" size="xs" onClick={() => reveal(match.index)}>
                <ListTreeIcon />
                定位
              </Button>
            )}
          </div>
          <div className="border-t pt-3">
            <Way way={res.way} doc={doc} groups={groups} live={live} />
          </div>
        </div>
      ) : (
        <div className="rounded-lg border p-3 text-sm">
          {skipped.length > 0 ? (
            '没有其他匹配的规则，直接连接（DIRECT）。'
          ) : (
            <>
              未匹配任何规则，默认直连（DIRECT）。建议在末尾添加 <Mono>MATCH</Mono> 规则。
            </>
          )}
        </div>
      )}
      {res.clients.length > 0 && (
        <p className="text-xs text-muted-foreground">
          {CLIENTS.filter((c) => res.clients.includes(c.id))
            .map((c) => c.name)
            .join('、')}{' '}
          的专属设置另有分流规则，没有计入这里的结果。
        </p>
      )}
    </>
  )
}

function OverrideRule({ res }: { res: Resolution }) {
  const [outbound, setOutbound] = useState('')
  const subject = res.host || res.addresses[0] || ''
  const condition = guesses(subject).find(
    (c) => c.type === 'DOMAIN' || c.type === 'IP-CIDR' || c.type === 'IP-CIDR6',
  )
  if (!condition) return null
  const already = !!outbound && res.match?.outbound === outbound && res.unknown.length === 0
  const add = () => {
    const { ok } = editRules('调整分流 · ' + subject, (entries, d) => {
      const same = activeRules(entries).find((r) => {
        const p = splitRule(r.raw)
        return (
          p.type === condition.type &&
          p.payload === condition.code &&
          p.params.every((x) => x === 'no-resolve')
        )
      })
      const rule = same ?? newRuleItem('')
      if (same) removeEntry(entries, same)
      rule.raw = newRule(d, condition, outbound)
      entries.unshift(rule)
      return rule
    })
    if (ok)
      toast.success('已更新草稿中的分流规则 · ' + subject + ' → ' + outbound, {
        description: '发布后，设备下次更新配置时生效',
      })
  }
  return (
    <div className="grid gap-2 rounded-lg border border-dashed p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm">指定出口</span>
        <div className="min-w-36 flex-1">
          <OutboundPicker rule aria-label="指定出口" value={outbound} onChange={setOutbound} />
        </div>
        <Button size="sm" disabled={!outbound || already} onClick={add}>
          <PlusIcon />
          写入草稿
        </Button>
      </div>
      <p className="break-all text-xs text-muted-foreground">
        {already ? '当前已使用该出口。' : '精确匹配 ' + subject + '，优先级最高。'}
      </p>
    </div>
  )
}

export function Tester() {
  const { open, hide } = useTester()
  return (
    <Dialog open={open} onOpenChange={(next) => !next && hide()}>
      <DialogContent className="top-[12dvh] max-w-2xl translate-y-0 gap-0 p-0">
        <DialogTitle className="sr-only">测试分流</DialogTitle>
        <DialogDescription className="sr-only">
          输入域名、网址或 IP，查看匹配规则和出口
        </DialogDescription>
        <Test />
      </DialogContent>
    </Dialog>
  )
}

function Test() {
  const { destination, hide } = useTester()
  const [input, setInput] = useState(destination)
  const [network, setNetwork] = useState<'tcp' | 'udp'>('tcp')
  const [version, setVersion] = useState<'draft' | 'live'>('draft')
  const published = useEditor((s) => s.published)
  const number = useEditor((s) => s.publishedNumber)
  const live = version === 'live' && number !== null
  const text = useEditor((s) => (live ? published : s.text))
  const current = useEditor((s) => s.inspection)
  const released = useQuery({ ...queries.inspection(published), enabled: live, staleTime: 0 })
  const profileId = useEditor((s) => s.profileId)
  const query = useDeferredValue(input.trim())
  const doc = useMemo(() => docOf(text), [text])
  const library = useQuery(queries.ruleSets)
  const sets = useMemo(() => setsByName(doc, library.data), [doc, library.data])
  const result = useQuery({
    queryKey: ['resolve', text, query, network],
    queryFn: ({ signal }) => api.resolve(text, query, network, signal),
    enabled: query !== '',
    staleTime: 5_000,
  })
  const res = query && query === input.trim() ? result.data : undefined

  const reveal = (index: number) => {
    hide()
    navigate(`/p/${profileId}/rules`)
    request({ kind: 'rule', at: index })
  }

  return (
    <>
      <div className="flex items-center gap-2 border-b px-4 py-3 pr-12">
        <ScanSearchIcon className="size-5 shrink-0 text-muted-foreground" />
        <Input
          autoFocus
          aria-label="域名、网址或 IP"
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder="输入域名、网址或 IP，例如 chat.openai.com"
          className="h-9 border-none bg-transparent px-1 text-[15px] shadow-none focus-visible:ring-0"
        />
        {result.isFetching && <Spinner />}
        <Segmented
          size="sm"
          aria-label="连接类型"
          value={network}
          onChange={setNetwork}
          options={[
            { value: 'tcp', label: 'TCP' },
            { value: 'udp', label: 'UDP' },
          ]}
        />
      </div>
      {number !== null && (
        <div className="flex items-center gap-3 border-b px-4 py-2">
          <Segmented
            size="sm"
            aria-label="测试哪个版本"
            value={version}
            onChange={setVersion}
            options={[
              { value: 'draft', label: '当前草稿' },
              { value: 'live', label: '已发布 · 第 ' + number + ' 版' },
            ]}
          />
          {live && <span className="text-xs text-muted-foreground">只读 · 使用最新共享资源</span>}
        </div>
      )}
      <div className="max-h-[56dvh] overflow-y-auto p-4">
        {!query && (
          <p className="py-6 text-center text-sm text-muted-foreground">
            按所选版本的规则从上到下模拟匹配。
          </p>
        )}
        {query && result.isError && (
          <p className="text-sm text-destructive">{errorMessage(result.error)}</p>
        )}
        {res && (
          <div className="grid grid-cols-1 gap-4">
            <Outcome
              res={res}
              doc={doc}
              sets={sets}
              groups={(live ? released.data : current)?.groups}
              live={live}
              reveal={reveal}
            />
            {!live && <OverrideRule key={query} res={res} />}
          </div>
        )}
      </div>
    </>
  )
}
