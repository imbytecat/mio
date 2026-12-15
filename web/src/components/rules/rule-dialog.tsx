import { useQuery } from '@tanstack/react-query'
import { AlertTriangleIcon } from 'lucide-react'
import { useId, useMemo, useState } from 'react'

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
import { api } from '@/lib/api'
import { splitRule } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import { useDoc } from '@/store/editor'

import { conditionOf, hasNoResolve, resolves, ruleFor, type Condition } from './condition'
import { ConditionPicker } from './condition-picker'
import { mutateRows } from './rows'

export interface EditedRule {
  id: string
  raw: string
  note: string
}

/** Edits a rule: what it matches on, where matches go, and its note. */
export function RuleDialog({
  rule,
  onDone,
}: {
  rule: EditedRule
  /** With the id the rule has once saved. */
  onDone: (id?: string) => void
}) {
  const doc = useDoc()
  const library = useQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets })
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

  // What the rule used before it is replaced: a set the library lacks, or a
  // rule that belongs in a set.
  const was =
    picked || condition || match
      ? null
      : parts.type === 'RULE-SET'
        ? library.data
          ? `规则集合 ${parts.payload} 不在规则库里`
          : null
        : `${parts.type} 规则要放进规则集合才能使用，选一个规则集合或分类代替它`
  const errors = {
    condition: !match && !condition ? '请选择规则集合或分类' : undefined,
    target: !target ? '请选择出口' : undefined,
  }
  const valid = !errors.condition && !errors.target

  const save = () => {
    setTouched(true)
    if (!valid) return
    const res = mutateRows('编辑规则', (rows, d) => {
      const i = rows.findIndex((r) => r.id === rule.id)
      const row = rows[i]
      if (row?.kind !== 'rule') return
      const raw = condition
        ? ruleFor(d, condition, target, noResolve, parts.params)
        : `MATCH,${target}`
      rows[i] = { ...row, raw, note: note.trim() }
      return i
    })
    onDone(res.id)
  }

  return (
    <DialogContent
      className="max-w-md"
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
        <DialogTitle>{match ? '编辑兜底规则' : '编辑规则'}</DialogTitle>
        <DialogDescription>
          {match
            ? '没有命中任何规则的连接走这里。它总在最后。'
            : '规则集合的内容在规则库里改，这里选用哪一个。'}
        </DialogDescription>
      </DialogHeader>

      <div className="grid gap-4">
        {!match && (
          <Field label="匹配" error={touched ? errors.condition : undefined}>
            {was && (
              <p className="flex items-start gap-1.5 text-xs text-warning">
                <AlertTriangleIcon className="mt-px size-3.5 shrink-0" />
                <span className="min-w-0">
                  <Mono className="break-all">{rule.raw}</Mono>：{was}
                </span>
              </p>
            )}
            <ConditionPicker value={condition} onChange={pick} />
          </Field>
        )}

        <Field label="命中后走" error={touched ? errors.target : undefined}>
          <OutboundPicker value={target} onChange={setTarget} />
        </Field>

        {condition && resolves(condition) && (
          <label className="flex items-start justify-between gap-3 text-sm">
            <span className="grid gap-0.5">
              <span>不为它解析域名（no-resolve）</span>
              <span className="text-xs leading-relaxed text-muted-foreground">
                它按 IP 匹配。打开后，访问域名的连接不会为了这条规则去查 DNS，只有直接访问 IP
                的连接会命中；规则排在前面时建议打开。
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
            placeholder="可以不填"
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
