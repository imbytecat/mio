import { useMutation, useQuery } from '@tanstack/react-query'
import {
  ArrowDownIcon,
  CircleHelpIcon,
  CornerDownRightIcon,
  ListTreeIcon,
  PlusIcon,
  ScanSearchIcon,
} from 'lucide-react'
import { useDeferredValue, useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { create } from 'zustand'

import { conditionOf, newRule } from '@/components/rules/condition'
import { ConditionLabel } from '@/components/rules/condition-picker'
import { entryFor, ruleLines, specOfSet } from '@/components/rulesets/model'
import { ruleSetsChanged } from '@/components/rulesets/sheet'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Segmented } from '@/components/ui/menu'
import { Badge, Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { request } from '@/lib/intent'
import { queryClient } from '@/lib/query'
import { insertRules, readRows, splitRule, writeRows } from '@/lib/rules'
import { ruleSetName, setsByName } from '@/lib/rulesets'
import type { Resolution, RuleSet, RuleSetSpec } from '@/lib/types'
import { cn } from '@/lib/utils'
import { ensureSeq, findNamed, str } from '@/lib/yaml'
import { apply, useDoc, useEditor } from '@/store/editor'

import { builtinHint, OutboundPicker } from './outbound-picker'

export const useTester = create<{
  open: boolean
  target: string
  show: (target?: string) => void
  hide: () => void
}>((set) => ({
  open: false,
  target: '',
  show: (target) => set((s) => ({ open: true, target: target ?? s.target })),
  hide: () => set({ open: false }),
}))

const GROUP_HINT: Record<string, string> = {
  select: '在客户端里手动选择',
  'url-test': '自动选延迟最低的',
  fallback: '按顺序用第一个可用的',
  'load-balance': '在成员间分配连接',
}

/** Follows a target through nested groups, as far as it can be known. */
function Chain({ target, depth = 0 }: { target: string; depth?: number }) {
  const doc = useDoc()
  const members = useEditor((s) => s.inspection?.groups[target])
  const group = findNamed(doc, 'proxy-groups', target)
  const hint = builtinHint(target)
  if (!group) {
    return (
      <div className="flex items-center gap-2 text-sm">
        <Badge
          variant={target === 'REJECT' || target === 'REJECT-DROP' ? 'destructive' : 'secondary'}
        >
          {target}
        </Badge>
        {hint && <span className="text-muted-foreground">{hint}</span>}
      </div>
    )
  }
  const type = str(group.node.get('type'))
  const list = members?.members ?? []
  const first = list[0]
  return (
    <div className="grid gap-1.5">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <button
          type="button"
          className="font-medium hover:underline"
          onClick={() => {
            useTester.getState().hide()
            navigate(`/p/${useEditor.getState().profileId}/groups`)
            request({ kind: 'group', name: target })
          }}
        >
          {target}
        </button>
        <Badge variant="outline">{type || '未设置类型'}</Badge>
        <span className="text-xs text-muted-foreground">
          {GROUP_HINT[type] ?? ''} · {list.length} 个成员
          {members?.pending?.length ? `，${members.pending.length} 个订阅正在加载` : ''}
        </span>
      </div>
      {list.length > 0 && (
        <div className="flex flex-wrap gap-1">
          {list.slice(0, 12).map((m) => (
            <span key={m} className="rounded bg-muted px-1.5 py-0.5 text-xs">
              {m}
            </span>
          ))}
          {list.length > 12 && (
            <span className="px-1 text-xs text-muted-foreground">等 {list.length} 个</span>
          )}
        </div>
      )}
      {type === 'select' && first && depth < 3 && findNamed(doc, 'proxy-groups', first) && (
        <div className="flex gap-2 pl-1">
          <CornerDownRightIcon className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
          <div className="grid gap-1">
            <span className="text-xs text-muted-foreground">默认选中第一个成员：</span>
            <Chain target={first} depth={depth + 1} />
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
  target,
  className,
}: {
  rule: string
  sets: Map<string, RuleSet>
  /** Says where it goes too, for rules without the chain below them. */
  target?: boolean
  className?: string
}) {
  const parts = splitRule(rule)
  const condition = conditionOf(parts, sets)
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
      {parts.params.length > 0 && (
        <Mono className="shrink-0 text-xs text-muted-foreground">{parts.params.join(',')}</Mono>
      )}
      {target && (
        <span className="shrink-0">
          <span className="text-muted-foreground">→ </span>
          {parts.target}
        </span>
      )}
    </span>
  )
}

/**
 * The hand-written set the tester adds hosts sent to a target to: one for
 * each profile and target, so its name says what it does.
 */
function overrideName(profile: string, target: string, ip: boolean): string {
  const name = `${profile} → ${target}${ip ? '（IP）' : ''}`.replaceAll(',', '，')
  return Array.from(name).slice(0, 64).join('')
}

/** Adds an entry to a hand-written set, or makes the set; returns the set. */
async function addEntry(spec: RuleSetSpec & { text: string }): Promise<RuleSet> {
  const library = await queryClient.fetchQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets })
  const set = library.find(
    (s) => s.name === spec.name && s.kind === 'manual' && s.behavior === spec.behavior,
  )
  if (!set) return api.createRuleSet(spec)
  if (ruleLines(set.text ?? '').includes(spec.text)) return set
  return api.updateRuleSet(set.id, { ...specOfSet(set), text: `${set.text ?? ''}\n${spec.text}` })
}

function OverrideRule({ res }: { res: Resolution }) {
  const [target, setTarget] = useState('')
  const profile = useEditor((s) => s.name)
  const subject = res.host || res.ip || ''
  const entry = subject ? entryFor(subject) : null
  const name = entry && target ? overrideName(profile, target, entry.behavior === 'ipcidr') : ''
  const already = Boolean(target) && res.match?.target === target && res.unknown.length === 0

  const add = useMutation({
    mutationFn: () =>
      addEntry({
        name,
        kind: 'manual',
        behavior: entry!.behavior,
        note: `在「${profile}」里测试时改走「${target}」的${entry!.behavior === 'ipcidr' ? ' IP' : '网站'}`,
        text: entry!.entry,
      }),
    onSuccess: (set) => {
      // The set's rule goes on top unless it is there already, before the rule that matched.
      const ok = apply((d) => {
        const key = ruleSetName(d, set)
        const seq = ensureSeq(d, 'rules')
        const rows = readRows(seq)
        const at = rows.findIndex((r) => {
          if (r.kind !== 'rule' || r.disabled) return false
          const p = splitRule(r.raw)
          return p.type === 'RULE-SET' && p.payload === key && p.target === target
        })
        const row = rows[at]
        const before = row?.kind === 'rule' && (!res.match || row.index < res.match.index)
        if (before) return
        const raw = row?.kind === 'rule' ? row.raw : newRule(d, { type: 'RULE-SET', set }, target)
        if (at >= 0) rows.splice(at, 1)
        insertRules(rows, [raw])
        writeRows(seq, rows)
      }, `改走 ${target}：${subject}`)
      ruleSetsChanged()
      void queryClient.invalidateQueries({ queryKey: ['resolve'] })
      if (ok) toast.success(`已把 ${entry!.entry} 加进「${set.name}」`)
      else toast.error('已加进规则库，但 YAML 有语法错误，没能加上规则')
    },
    onError: (err) => toast.error(errorMessage(err)),
  })

  return (
    <div className="grid gap-2 rounded-lg border border-dashed p-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm text-muted-foreground">改为走</span>
        <div className="w-48">
          <OutboundPicker value={target} onChange={setTarget} placeholder="选择出口" />
        </div>
        <Button
          size="sm"
          className="ml-auto"
          disabled={!name || already || add.isPending}
          onClick={() => add.mutate()}
        >
          <PlusIcon />
          添加
        </Button>
      </div>
      {!entry ? (
        <p className="text-xs text-muted-foreground">它不是域名或 IP，没法加进规则集合。</p>
      ) : already ? (
        <p className="text-xs text-muted-foreground">现在就走「{target}」，不用改。</p>
      ) : (
        name && (
          <p className="text-xs text-muted-foreground">
            把 <Mono>{entry.entry}</Mono> 加进规则库里的「{name}」，这个规则集合的规则排在最前面。
          </p>
        )
      )}
    </div>
  )
}

export function Tester() {
  const { open, target, hide } = useTester()
  const [input, setInput] = useState(target)
  const [network, setNetwork] = useState<'tcp' | 'udp'>('tcp')
  const text = useEditor((s) => s.text)
  const profileId = useEditor((s) => s.profileId)
  const query = useDeferredValue(input.trim())
  const draft = useDeferredValue(text)
  const doc = useDoc()
  const library = useQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets, enabled: open })
  const sets = useMemo(() => setsByName(doc, library.data), [doc, library.data])

  useEffect(() => {
    if (open) setInput(target)
  }, [open, target])

  const result = useQuery({
    queryKey: ['resolve', draft, query, network],
    queryFn: () => api.resolve(draft, query, network),
    enabled: open && query !== '',
    placeholderData: (prev) => prev,
    staleTime: 5_000,
  })
  const res = query ? result.data : undefined

  const reveal = (index: number) => {
    hide()
    navigate(`/p/${profileId}/rules`)
    request({ kind: 'rule', index })
  }

  return (
    <Dialog open={open} onOpenChange={(o) => !o && hide()}>
      <DialogContent className="top-[12dvh] max-w-2xl translate-y-0 gap-0 p-0">
        <DialogTitle className="sr-only">测试域名</DialogTitle>
        <DialogDescription className="sr-only">
          输入域名、网址或 IP，查看它会命中哪条规则
        </DialogDescription>
        <div className="flex items-center gap-2 border-b px-4 py-3 pr-12">
          <ScanSearchIcon className="size-5 shrink-0 text-muted-foreground" />
          <Input
            autoFocus
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder="输入域名、网址或 IP，例如 chat.openai.com"
            className="h-9 border-none bg-transparent px-1 text-[15px] shadow-none focus-visible:ring-0"
          />
          {result.isFetching && <Spinner />}
          <Segmented
            size="sm"
            value={network}
            onChange={setNetwork}
            options={[
              { value: 'tcp', label: 'TCP' },
              { value: 'udp', label: 'UDP' },
            ]}
          />
        </div>
        <div className="max-h-[60dvh] overflow-y-auto p-4">
          {!query && (
            <p className="py-6 text-center text-sm text-muted-foreground">
              按当前草稿的规则从上到下匹配，就像 Mihomo 在设备上做的那样。
            </p>
          )}
          {query && result.isError && (
            <p className="text-sm text-destructive">{errorMessage(result.error)}</p>
          )}
          {res && (
            <div className="grid gap-4">
              <div className="text-xs text-muted-foreground">
                {res.host || res.ip}
                {res.ip && res.host ? ` (${res.ip})` : ''} · 端口 {res.port} ·{' '}
                {res.network.toUpperCase()}
              </div>
              {res.unknown.length > 0 && (
                <div className="grid gap-1.5 rounded-lg bg-warning/8 p-3">
                  <div className="flex items-center gap-1.5 text-sm font-medium">
                    <CircleHelpIcon className="size-4 text-warning" />
                    {res.unknown.length} 条更靠前的规则要在设备上才能确定
                  </div>
                  <ul className="grid gap-1">
                    {res.unknown.slice(0, 6).map((u) => (
                      <li
                        key={`${u.index}-${u.rule}`}
                        className="flex items-baseline gap-2 text-xs"
                      >
                        <button
                          type="button"
                          className="shrink-0 tabular text-muted-foreground hover:underline"
                          onClick={() => reveal(u.index)}
                        >
                          #{u.index + 1}
                        </button>
                        <RuleText rule={u.rule} sets={sets} target className="text-xs" />
                        <span className="ml-auto shrink-0 text-muted-foreground">{u.reason}</span>
                      </li>
                    ))}
                  </ul>
                  <p className="text-xs text-muted-foreground">
                    如果其中一条在设备上命中，连接会走那条规则，而不是下面这条。
                  </p>
                </div>
              )}
              {res.unknown.length > 0 && res.match && (
                <ArrowDownIcon className="mx-auto size-4 text-muted-foreground" />
              )}
              {res.match ? (
                <div className="grid gap-3 rounded-lg border p-3">
                  <div className="flex items-start gap-2">
                    <Badge variant="default" className="tabular">
                      #{res.match.index + 1}
                    </Badge>
                    <div className="min-w-0 flex-1">
                      <RuleText rule={res.match.rule} sets={sets} />
                      {res.match.detail && (
                        <p className="mt-0.5 text-xs text-muted-foreground">
                          命中 {res.match.detail}
                        </p>
                      )}
                    </div>
                    <Button variant="ghost" size="xs" onClick={() => reveal(res.match!.index)}>
                      <ListTreeIcon />
                      定位
                    </Button>
                  </div>
                  <div className="border-t pt-3">
                    <Chain target={res.match.target} />
                  </div>
                </div>
              ) : (
                <div className={cn('rounded-lg border p-3 text-sm')}>
                  没有命中任何规则：Mihomo 会直接连接（DIRECT）。建议在最后加一条 <Mono>MATCH</Mono>{' '}
                  规则。
                </div>
              )}
              <OverrideRule res={res} />
            </div>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
