import { useQuery } from '@tanstack/react-query'
import {
  ArrowDownIcon,
  CircleHelpIcon,
  CornerDownRightIcon,
  ListTreeIcon,
  ScanSearchIcon,
  SkipForwardIcon,
} from 'lucide-react'
import { useDeferredValue, useMemo, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { create } from 'zustand'

import { isGroupType, memberCount, readGroup, waitingFor } from '@/components/groups/model'
import { namesOf, providersOf } from '@/components/library/model'
import { guesses, newRule } from '@/components/rules/condition'
import { editRules } from '@/components/rules/model'
import { RuleText } from '@/components/rules/rule-text'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Segmented } from '@/components/ui/menu'
import { Badge, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { findNamed } from '@/lib/config'
import { request } from '@/lib/intent'
import { queries } from '@/lib/query'
import { activeRules, newRuleItem, removeEntry, splitRule } from '@/lib/rules'
import { setsByKey } from '@/lib/rulesets'
import type { Resolution, RuleMatch, RuleSet } from '@/lib/types'
import { cn, formatCount, quotedFew } from '@/lib/utils'
import { docOf, type Doc } from '@/lib/yaml/doc'
import { undoable, useDirty, useEditor, type Found } from '@/store/editor'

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
  found,
  live,
}: {
  way: string[]
  doc: Doc
  found: Found | undefined
  live: boolean
}) {
  const library = useQuery(queries.sources).data
  const nameOf = useMemo(() => namesOf(providersOf(doc, library)), [doc, library])
  const [outbound, ...rest] = way
  if (outbound === undefined) return null
  const group = findNamed(doc, 'proxy-groups', outbound)
  if (!group) {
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
  const { type } = readGroup(group)
  const list = found?.groups[outbound]
  const members = list?.members ?? []
  const { downloading = [], unseen = [] } = waitingFor(doc, list?.pending, found?.providers)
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
        <Badge variant="outline">{isGroupType(type) ? type : '类型未知'}</Badge>
        {list && (
          <span className="text-xs text-muted-foreground">
            {memberCount(list) > 0 ? `${formatCount(memberCount(list))} 个成员` : '没有成员'}
            {downloading.length > 0 &&
              `，正在获取${quotedFew(downloading.map(nameOf), '个来源')}的节点`}
            {unseen.length > 0 && `，${quotedFew(unseen.map(nameOf), '个来源')}的节点无法读取`}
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
            {members.length > 0 && (
              <span className="text-xs text-muted-foreground">
                {list?.fallback ? '备用策略' : type === 'select' ? '默认成员' : '唯一成员'}
              </span>
            )}
            <Way way={rest} doc={doc} found={found} live={live} />
          </div>
        </div>
      )}
    </div>
  )
}

/** What the numbers of a rule go by: its list, for one of the sub-rules. */
const placeOf = ({ list, index }: RuleMatch) => [list, `#${index + 1}`].filter(Boolean).join(' ')

/** Rules beside the one that decides, each with what there is to know about it. */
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
  rules: RuleMatch[]
  note?: string
  className: string
  sets: Map<string, RuleSet>
  /** Goes to a rule; not there for a version that is not open. */
  reveal: ((rule: RuleMatch) => void) | undefined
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
          <li key={placeOf(r)} className="flex gap-2 text-xs">
            <button
              type="button"
              className="max-w-32 shrink-0 truncate tabular-nums text-muted-foreground enabled:hover:underline"
              disabled={!reveal}
              onClick={() => reveal?.(r)}
            >
              {placeOf(r)}
            </button>
            <div className="min-w-0 flex-1 sm:flex sm:justify-between sm:gap-4">
              <RuleText rule={r.rule} sets={sets} whole className="text-xs" />
              <p className="shrink-0 text-muted-foreground">{r.reason}</p>
            </div>
          </li>
        ))}
      </ul>
      <p className="text-xs text-muted-foreground empty:hidden">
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
  found,
  live,
  reveal,
}: {
  res: Resolution
  doc: Doc
  sets: Map<string, RuleSet>
  found: Found | undefined
  live: boolean
  reveal: (rule: RuleMatch) => void
}) {
  const { match, unknown, skipped, addresses } = res
  const passed = { sets, reveal: live ? undefined : reveal }
  const about = [
    match?.detail && `匹配 ${match.detail}`,
    match?.group && `分组“${match.group}”`,
    match?.list && `子规则“${match.list}”`,
  ].filter(Boolean)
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
            ? '运行模式为“直连”，所有连接均直连。'
            : '运行模式为“全局”，所有连接均使用客户端中 GLOBAL 所选的策略。'}
          以下为“规则”模式的结果。
        </p>
      )}
      <Passed
        {...passed}
        icon={<CircleHelpIcon className="text-warning" />}
        title={`${unknown.length} 条规则需由客户端判断`}
        rules={unknown}
        note="命中时使用该规则的策略，均未命中时结果如下。"
        className="bg-warning/8"
      />
      <Passed
        {...passed}
        icon={<SkipForwardIcon className="text-muted-foreground" />}
        title={`${skipped.length} 条匹配的规则将被跳过`}
        rules={skipped}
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
              {about.length > 0 && (
                <p className="mt-0.5 text-xs wrap-anywhere text-muted-foreground">
                  {about.join(' · ')}
                </p>
              )}
            </div>
            {!live && (
              <Button variant="ghost" size="xs" onClick={() => reveal(match)}>
                <ListTreeIcon />
                <span className="max-sm:sr-only">查看规则</span>
              </Button>
            )}
          </div>
          <div className="border-t pt-3">
            <Way way={res.way} doc={doc} found={found} live={live} />
          </div>
        </div>
      ) : (
        <p className="rounded-lg border p-3 text-sm">
          没有{skipped.length > 0 && '其他'}匹配的规则，将直连。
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
    const { ok } = editRules(`为 ${subject} 指定策略`, (entries, d) => {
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
    if (ok) toast.success(`已为 ${subject} 指定策略“${outbound}”`, undoable())
  }
  return (
    <div className="grid gap-2 rounded-lg border border-dashed p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm">指定策略</span>
        <div className="min-w-36 flex-1">
          <OutboundPicker rule aria-label="指定策略" value={outbound} onChange={setOutbound} />
        </div>
        <Button size="sm" disabled={!outbound || already} onClick={add}>
          添加规则
        </Button>
      </div>
      <p className="break-all text-xs text-muted-foreground">
        {already ? '已使用该策略' : `仅匹配 ${subject}，置于所有规则之前`}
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
  // Without changes, both are the same.
  const both = useDirty() && number !== null
  const live = both && version === 'live'
  const text = useEditor((s) => (live ? published : s.text))
  const current = useEditor((s) => s.inspection)
  const released = useQuery({ ...queries.inspection(published), enabled: live, staleTime: 0 })
  const profileId = useEditor((s) => s.profileId)
  const query = useDeferredValue(input.trim())
  const doc = useMemo(() => docOf(text), [text])
  const library = useQuery(queries.ruleSets)
  const sets = useMemo(() => setsByKey(doc, library.data), [doc, library.data])
  const result = useQuery({
    queryKey: ['resolve', text, query, network],
    queryFn: ({ signal }) => api.resolve(text, query, network, signal),
    enabled: query !== '',
    staleTime: 5_000,
  })
  const res = query && query === input.trim() ? result.data : undefined

  const reveal = ({ list, index, line }: RuleMatch) => {
    hide()
    navigate(`/p/${profileId}/${list ? 'yaml' : 'rules'}`)
    request(list ? { kind: 'line', line } : { kind: 'rule', at: index })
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
          placeholder="输入域名、网址或 IP"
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
      {both && (
        <div className="border-b px-4 py-2">
          <Segmented
            size="sm"
            aria-label="测试版本"
            value={version}
            onChange={setVersion}
            options={[
              { value: 'draft', label: '未发布的修改' },
              { value: 'live', label: `已发布的第 ${number} 版` },
            ]}
          />
        </div>
      )}
      <div className="max-h-[calc(88dvh-8rem)] overflow-y-auto p-4">
        {!query && (
          <p className="py-6 text-center text-sm text-muted-foreground">
            查看命中的规则和使用的策略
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
              found={(live ? released.data : current) ?? undefined}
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
