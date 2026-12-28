import { useQuery } from '@tanstack/react-query'
import { AlertTriangleIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { ProblemNotice } from '@/components/form/fields'
import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { guarded } from '@/components/ui/confirm'
import {
  Cancel,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, useRefusal } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/menu'
import { Mono } from '@/components/ui/misc'
import { composing } from '@/lib/keys'
import { queries } from '@/lib/query'
import { findEntry, NOT_FOR_MATCH, splitRule, type RuleItem } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import type { Diagnostic } from '@/lib/types'
import { useDoc, useKnownOutbounds } from '@/store/editor'

import {
  conditionOf,
  hasNoResolve,
  resolves,
  ruleFor,
  type Condition,
  type TypedCondition,
} from './condition'
import { ConditionPicker } from './condition-picker'
import { editRules, GONE } from './model'

/** Edits a rule: what it matches on, where matches go, and its note. */
export function RuleDialog({
  rule,
  problems,
  onDone,
  onCloseAutoFocus,
}: {
  rule: RuleItem
  problems: Diagnostic[]
  /** With the id the rule has once saved. */
  onDone: (id?: string) => void
  onCloseAutoFocus: (e: Event) => void
}) {
  const doc = useDoc()
  const library = useQuery(queries.ruleSets)
  const parts = useMemo(() => splitRule(rule.raw), [rule.raw])
  const match = parts.type === 'MATCH'
  const sets = useMemo(() => setsByName(doc, library.data), [doc, library.data])
  const known = useKnownOutbounds()
  const [picked, setPicked] = useState<Condition | null>(null)
  const condition = picked ?? conditionOf(parts, sets)
  const [outbound, setOutbound] = useState(parts.outbound)
  const [noResolve, setNoResolve] = useState(() => hasNoResolve(parts))
  const [note, setNote] = useState(rule.note)
  const [touched, setTouched] = useState(false)
  const { around, refuse } = useRefusal<HTMLDivElement>()
  // What a rule already says is there to see, whether it does anything or not.
  const asksResolve =
    condition !== null && (resolves(condition) || (!picked && hasNoResolve(parts)))

  const pick = (next: TypedCondition) => {
    // A rule that starts matching by IP gets what a new rule gets, and a whole one has its own say.
    if (next.params) setNoResolve(hasNoResolve({ params: next.params }))
    else if (!(condition && resolves(condition)) && resolves(next)) setNoResolve(true)
    setPicked(next)
    if (next.outbound) setOutbound(known.has(next.outbound) ? next.outbound : '')
    if (next.note) setNote(next.note)
  }

  // Why what the rule matches on cannot be kept.
  const was =
    condition || match || (parts.type === 'RULE-SET' && !library.data)
      ? null
      : parts.type === 'RULE-SET'
        ? `规则集“${parts.payload}”不在规则库中`
        : '无法识别匹配条件，请重新选择'
  const errors = {
    condition: !match && !condition ? '请选择匹配条件' : undefined,
    outbound: !outbound ? '请选择出口' : undefined,
  }
  const valid = !errors.condition && !errors.outbound
  const changed =
    picked !== null || outbound !== parts.outbound || noResolve !== hasNoResolve(parts)
  // What the server says does nothing goes with the next save.
  const idle = parts.params.some((p) => p !== 'no-resolve' && p !== 'src')

  const save = () => {
    setTouched(true)
    if (!valid) {
      refuse()
      return
    }
    const { ok, entry } = editRules('编辑规则', (entries, d) => {
      const edited = findEntry(entries, rule.id)
      if (edited?.kind !== 'rule') return
      // What was not changed here stays as it is written, or was changed to meanwhile.
      if (changed || idle) {
        edited.raw = condition
          ? ruleFor(d, condition, outbound, asksResolve && noResolve, parts.params)
          : `MATCH,${outbound}`
      }
      if (note.trim() !== rule.note) edited.note = note.trim()
      return edited
    })
    if (entry) onDone(entry.id)
    else if (ok) toast.error(`这条规则${GONE}`)
  }

  return (
    <DialogContent
      className="max-w-md"
      {...guarded(() => changed || note !== rule.note, onDone)}
      onCloseAutoFocus={onCloseAutoFocus}
      onKeyDown={(e) => {
        // Enter in a field of its own saves; pickers open from it are portals.
        const own = e.target instanceof HTMLInputElement && e.currentTarget.contains(e.target)
        if (e.key === 'Enter' && own && !e.defaultPrevented && !composing(e)) {
          e.preventDefault()
          save()
        }
      }}
    >
      <DialogHeader>
        <DialogTitle>{match ? '编辑默认规则' : '编辑规则'}</DialogTitle>
        {match && <DialogDescription>没有匹配其他规则的连接都使用它。</DialogDescription>}
      </DialogHeader>

      <div ref={around} className="grid gap-4">
        {!was && problems.length > 0 && <ProblemNotice problems={problems} />}
        {!match && (
          <Field label="匹配" error={touched ? errors.condition : undefined}>
            {was && (
              <p className="flex items-start gap-1.5 text-xs text-warning">
                <AlertTriangleIcon className="mt-px size-3.5 shrink-0" />
                <span className="min-w-0">
                  {rule.raw && <Mono className="break-all">{rule.raw}：</Mono>}
                  {was}
                </span>
              </p>
            )}
            <ConditionPicker value={condition} onChange={pick} />
          </Field>
        )}

        <Field label="出口" error={touched ? errors.outbound : undefined}>
          <OutboundPicker
            rule
            exclude={match ? NOT_FOR_MATCH : []}
            value={outbound}
            onChange={setOutbound}
          />
        </Field>

        {asksResolve && (
          <label className="flex items-start justify-between gap-3 text-sm">
            <span className="grid gap-0.5">
              <span>跳过域名解析（no-resolve）</span>
              <span className="text-xs leading-relaxed text-muted-foreground">
                用域名访问的连接不查询 IP，直接跳过这条规则
              </span>
            </span>
            <Switch checked={noResolve} onCheckedChange={setNoResolve} className="mt-0.5" />
          </label>
        )}

        <Field label="备注">
          <Input value={note} onChange={(e) => setNote(e.target.value)} placeholder="可选" />
        </Field>
      </div>

      <DialogFooter>
        <Cancel />
        <Button onClick={save} disabled={touched && !valid}>
          保存
        </Button>
      </DialogFooter>
    </DialogContent>
  )
}
