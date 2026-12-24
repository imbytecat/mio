import { useQuery } from '@tanstack/react-query'
import { AlertTriangleIcon } from 'lucide-react'
import { useId, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import {
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/menu'
import { Mono } from '@/components/ui/misc'
import { queries } from '@/lib/query'
import { findEntry, splitRule, type RuleItem } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import { useDoc } from '@/store/editor'

import { conditionOf, hasNoResolve, resolves, ruleFor, type Condition } from './condition'
import { ConditionPicker } from './condition-picker'
import { editRules, GONE } from './model'

/** Edits a rule: what it matches on, where matches go, and its note. */
export function RuleDialog({
  rule,
  onDone,
  onCloseAutoFocus,
}: {
  rule: RuleItem
  /** With the id the rule has once saved. */
  onDone: (id?: string) => void
  onCloseAutoFocus: (e: Event) => void
}) {
  const doc = useDoc()
  const library = useQuery(queries.ruleSets)
  const parts = useMemo(() => splitRule(rule.raw), [rule.raw])
  const match = parts.type === 'MATCH'
  const sets = useMemo(() => setsByName(doc, library.data), [doc, library.data])
  const [picked, setPicked] = useState<Condition | null>(null)
  const condition = picked ?? conditionOf(parts, sets)
  const [target, setTarget] = useState(parts.target)
  const [noResolve, setNoResolve] = useState(() => hasNoResolve(parts))
  const [note, setNote] = useState(rule.note)
  const [touched, setTouched] = useState(false)
  const noteId = useId()

  const pick = (next: Condition) => {
    // A rule that starts matching by IP gets what a new rule gets.
    if (!(condition && resolves(condition)) && resolves(next)) setNoResolve(true)
    setPicked(next)
  }

  // Why what the rule matches on cannot be kept.
  const was =
    condition || match || (parts.type === 'RULE-SET' && !library.data)
      ? null
      : parts.type === 'RULE-SET'
        ? `规则集 ${parts.payload} 不在规则库中`
        : '无法识别匹配条件，请重新选择'
  const errors = {
    condition: !match && !condition ? '请选择匹配条件' : undefined,
    target: !target ? '请选择出口' : undefined,
  }
  const valid = !errors.condition && !errors.target

  const save = () => {
    setTouched(true)
    if (!valid) return
    const same = !picked && target === parts.target && noResolve === hasNoResolve(parts)
    const { ok, entry } = editRules('编辑规则', (entries, d) => {
      const edited = findEntry(entries, rule.id)
      if (edited?.kind !== 'rule') return
      // What was not changed here stays as it is written, or was changed to meanwhile.
      if (!same) {
        edited.raw = condition
          ? ruleFor(d, condition, target, noResolve, parts.params)
          : `MATCH,${target}`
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
      onCloseAutoFocus={onCloseAutoFocus}
      onKeyDown={(e) => {
        // Enter in a field of its own saves; pickers open from it are portals.
        const own = e.target instanceof HTMLInputElement && e.currentTarget.contains(e.target)
        if (e.key === 'Enter' && own && !e.defaultPrevented && !e.nativeEvent.isComposing) {
          e.preventDefault()
          save()
        }
      }}
    >
      <DialogHeader>
        <DialogTitle>{match ? '编辑默认规则' : '编辑规则'}</DialogTitle>
        <DialogDescription>
          {match
            ? '默认规则位于列表末尾，处理未匹配的连接。'
            : '更改仅保存至当前草稿，发布后生效。'}
        </DialogDescription>
      </DialogHeader>

      <div className="grid gap-4">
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

        <Field label="匹配出口" error={touched ? errors.target : undefined}>
          <OutboundPicker value={target} onChange={setTarget} />
        </Field>

        {condition && resolves(condition) && (
          <label className="flex items-start justify-between gap-3 text-sm">
            <span className="grid gap-0.5">
              <span>跳过域名解析（no-resolve）</span>
              <span className="text-xs leading-relaxed text-muted-foreground">
                仅使用已有的目标 IP 进行匹配，不触发额外的 DNS 查询。
              </span>
            </span>
            <Switch checked={noResolve} onCheckedChange={setNoResolve} className="mt-0.5" />
          </label>
        )}

        <Field label="备注" htmlFor={noteId}>
          <Input
            id={noteId}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="可选"
          />
        </Field>
      </div>

      <DialogFooter>
        <Button variant="outline" onClick={() => onDone()}>
          取消
        </Button>
        <Button onClick={save} disabled={touched && !valid}>
          保存
        </Button>
      </DialogFooter>
    </DialogContent>
  )
}
