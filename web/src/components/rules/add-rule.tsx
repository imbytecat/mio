import { useQuery } from '@tanstack/react-query'
import { PlusIcon } from 'lucide-react'
import { useRef, useState, type SyntheticEvent } from 'react'
import { toast } from 'sonner'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger, Tooltip } from '@/components/ui/menu'
import { request, useIntentOf } from '@/lib/intent'
import { queries } from '@/lib/query'
import { newRuleGroup, newRuleItem, type RuleEntry, type RuleGroup } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import { cn, formatCount } from '@/lib/utils'
import { docOf } from '@/lib/yaml/doc'
import { undoable, useEditor, useKnownOutbounds } from '@/store/editor'

import { newRule, type CopiedRules, type TypedCondition } from './condition'
import { ConditionPicker } from './condition-picker'
import { editRules, freshRules, insertEntries, rulesNow, usualOutbound } from './model'

const outboundKey = (profile: string | null) => `mio-rule-outbound:${profile ?? ''}`

const rulesIn = (parts: CopiedRules[]) => parts.flatMap((part) => part.rules)

/** Adds a rule at the top of the list, where it matches first, or of a group. */
export function AddRule({ group, onAdded }: { group?: RuleGroup; onAdded?: () => void }) {
  const profileId = useEditor((s) => s.profileId)
  const library = useQuery(queries.ruleSets)
  /** One condition, or rules that were pasted. */
  const [picked, setPicked] = useState<CopiedRules[]>([])
  const several = rulesIn(picked).length > 1 || picked.some((part) => part.group)
  const [chosen, setOutbound] = useState(
    () => (group && usualOutbound(group)) || (localStorage.getItem(outboundKey(profileId)) ?? ''),
  )
  // One remembered from before that has since been renamed or removed is no choice.
  const known = useKnownOutbounds()
  const outbound = known.has(chosen) ? chosen : ''
  const [picking, setPicking] = useState(false)
  const [choosingOutbound, setChoosingOutbound] = useState(false)
  const addButton = useRef<HTMLButtonElement>(null)

  useIntentOf(
    'add-rule',
    ({ set: id }) => {
      if (group) return
      const set = library.data?.find((s) => s.id === id)
      if (set) pick({ type: 'RULE-SET', set })
      else setPicking(true)
    },
    !library.isPending,
  )

  // A pasted rule keeps its outbound when there is one of that name here.
  const outboundOf = (c: TypedCondition) =>
    c.outbound && known.has(c.outbound) ? c.outbound : outbound

  const add = (parts = picked) => {
    const rules = rulesIn(parts)
    if (rules.length === 0) {
      setPicking(true)
      return
    }
    if (!rules.every(outboundOf)) {
      setChoosingOutbound(true)
      return
    }
    const sets = setsByName(docOf(useEditor.getState().text), library.data)
    const { fresh, there } = freshRules(rulesNow(), parts, sets, outboundOf)
    const count = rulesIn(fresh).length
    if (count === 0) {
      if (there !== undefined) request({ kind: 'rule', at: there })
      toast.info(rules.length > 1 ? '这些规则都已存在' : '该规则已存在')
      return
    }
    const label = count > 1 ? `添加 ${formatCount(count)} 条规则` : '添加规则'
    const { entry } = editRules(label, (entries, d) => {
      const written = (rule: TypedCondition) => ({
        ...newRuleItem(newRule(d, rule, outboundOf(rule))),
        note: rule.note ?? '',
        disabled: rule.disabled ?? false,
      })
      const added = fresh.flatMap(({ group, rules }): RuleEntry[] =>
        group
          ? [
              {
                ...newRuleGroup(group.name, group.note, rules.map(written)),
                disabled: group.disabled,
              },
            ]
          : rules.map(written),
      )
      return insertEntries(entries, added, group?.id)
    })
    if (!entry) return
    if (!group) localStorage.setItem(outboundKey(profileId), outbound)
    setPicked([])
    onAdded?.()
    request({ kind: 'rule', at: entry.path })
    if (rules.length === 1 && entry.kind === 'rule')
      toast.success('已添加规则', { description: entry.raw })
    else
      toast.success(`已${label}`, {
        description: count < rules.length && `其余 ${formatCount(rules.length - count)} 条已存在`,
        ...undoable(),
      })
  }

  // Picking a condition goes on to the outbound when there is none yet, then to
  // the button, where Enter adds the rule.
  const next = (ready: boolean) =>
    requestAnimationFrame(() => (ready ? addButton.current?.focus() : setChoosingOutbound(true)))

  const pick = ({ outbound: to = outbound, ...condition }: TypedCondition) => {
    setPicked([{ rules: [condition] }])
    setOutbound(to)
    next(known.has(to))
  }

  const pickSeveral = (parts: CopiedRules[]) => {
    if (rulesIn(parts).every((rule) => known.has(rule.outbound ?? ''))) return add(parts)
    setPicked(parts)
    next(!!outbound)
  }

  const pickOutbound = (name: string) => {
    setOutbound(name)
    if (picked.length > 0) next(true)
  }

  const picker = (
    <ConditionPicker
      aria-label="匹配"
      value={several ? null : (picked[0]?.rules[0] ?? null)}
      onChange={pick}
      onRules={pickSeveral}
      several={several ? rulesIn(picked).length : 0}
      open={picking}
      onOpenChange={setPicking}
      placeholder={group ? '输入域名、IP 或选择规则集' : '输入域名、IP、应用，或选择规则集'}
      className={cn(!group && 'min-w-60 flex-1')}
    />
  )
  const controls = (
    <div className={cn('flex items-center gap-2', !group && 'w-full sm:w-auto')}>
      <span className="shrink-0 text-sm text-muted-foreground" aria-hidden="true">
        →
      </span>
      <OutboundPicker
        rule
        aria-label="出口"
        value={outbound}
        onChange={pickOutbound}
        open={choosingOutbound}
        onOpenChange={setChoosingOutbound}
        className={cn('min-w-0 flex-1', !group && 'sm:w-44 sm:flex-none')}
      />
      <Button ref={addButton} onClick={() => add()} className="max-sm:px-2.5">
        <PlusIcon />
        <span className="max-sm:sr-only">添加</span>
      </Button>
    </div>
  )

  if (group) {
    return (
      <div className="grid gap-2">
        <p className="truncate text-[13px] font-medium">添加到“{group.name}”</p>
        {picker}
        {controls}
      </div>
    )
  }
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-xl border bg-card p-2 shadow-xs">
      {picker}
      {controls}
    </div>
  )
}

const stop = (e: SyntheticEvent) => e.stopPropagation()

/** The "+" on the head of a group: adds a rule to it, right where it is. */
export function GroupAdd({ group, tabIndex }: { group: RuleGroup; tabIndex: number }) {
  const [open, setOpen] = useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Tooltip content="添加规则">
        <PopoverTrigger asChild>
          <button
            type="button"
            tabIndex={tabIndex}
            onClick={stop}
            aria-label={`在“${group.name}”中添加规则`}
            className="flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-background/60 hover:text-foreground data-[state=open]:bg-background/60 data-[state=open]:text-foreground"
          >
            <PlusIcon className="size-4" />
          </button>
        </PopoverTrigger>
      </Tooltip>
      {/* Events from the portal still bubble through the row in React. */}
      <PopoverContent
        align="end"
        aria-label="添加规则"
        className="w-[24rem] max-w-[calc(100vw-2rem)] p-3"
        onClick={stop}
      >
        <AddRule group={group} onAdded={() => setOpen(false)} />
      </PopoverContent>
    </Popover>
  )
}
