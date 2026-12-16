import { useQuery } from '@tanstack/react-query'
import { PlusIcon } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type SyntheticEvent } from 'react'
import { toast } from 'sonner'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger, Tooltip } from '@/components/ui/menu'
import { api } from '@/lib/api'
import { request } from '@/lib/intent'
import { insertRules, splitRule } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import type { RuleSet } from '@/lib/types'
import { cn } from '@/lib/utils'
import { BUILTINS } from '@/lib/yaml'
import { docOf, useEditor, useOutboundNames } from '@/store/editor'

import { conditionKey, conditionOf, newRule, type Condition } from './condition'
import { ConditionPicker } from './condition-picker'
import { mutateRows, rowsNow } from './rows'

const targetKey = (profile: string | null) => `mio-rule-target:${profile ?? ''}`

/** Where the rule using a condition and target is, when the list has one. */
function existing(c: Condition, target: string, library: RuleSet[] | undefined): number | null {
  const sets = setsByName(docOf(useEditor.getState().text), library)
  for (const row of rowsNow()) {
    if (row.kind !== 'rule' || row.disabled) continue
    const parts = splitRule(row.raw)
    const found = conditionOf(parts, sets)
    if (found && parts.target === target && conditionKey(found) === conditionKey(c))
      return row.index
  }
  return null
}

/**
 * Adds a rule that matches on a set of the rule library or a Geo category:
 * at the top of the list, where it matches first, or first in a section.
 */
export function AddRule({
  section,
  openNonce = 0,
  onAdded,
}: {
  section?: { id: string; title: string }
  /** Opens the picker when it changes. */
  openNonce?: number
  onAdded?: () => void
}) {
  const profileId = useEditor((s) => s.profileId)
  const library = useQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets })
  const [condition, setCondition] = useState<Condition | null>(null)
  const [chosen, setTarget] = useState(() => localStorage.getItem(targetKey(profileId)) ?? '')
  // An exit remembered from before that has since been renamed or removed is no choice.
  const { groups, proxies } = useOutboundNames()
  const target = useMemo(
    () => ([...groups, ...proxies, ...BUILTINS].includes(chosen) ? chosen : ''),
    [groups, proxies, chosen],
  )
  const [picking, setPicking] = useState(false)
  const [choosingTarget, setChoosingTarget] = useState(false)
  const addButton = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (openNonce > 0) setPicking(true)
  }, [openNonce])

  const add = () => {
    if (!condition) {
      setPicking(true)
      return
    }
    if (!target) {
      setChoosingTarget(true)
      return
    }
    const found = existing(condition, target, library.data)
    if (found !== null) {
      request({ kind: 'rule', index: found })
      toast.info('该规则已存在')
      return
    }
    let raw = ''
    const res = mutateRows('添加规则', (rows, d) => {
      raw = newRule(d, condition, target)
      return insertRules(rows, [raw], section?.id)
    })
    if (!res.ok) return
    localStorage.setItem(targetKey(profileId), target)
    setCondition(null)
    onAdded?.()
    const added = rowsNow().find((r) => r.id === res.id)
    if (added?.kind === 'rule') request({ kind: 'rule', index: added.index })
    toast.success('已添加规则', { description: raw })
  }

  const focusAdd = () => requestAnimationFrame(() => addButton.current?.focus())

  // Picking a condition goes on to the exit when there is none yet, then to
  // the button, where Enter adds the rule.
  const pick = (c: Condition) => {
    setCondition(c)
    if (target) focusAdd()
    else requestAnimationFrame(() => setChoosingTarget(true))
  }

  const pickTarget = (name: string) => {
    setTarget(name)
    if (condition) focusAdd()
  }

  const picker = (
    <ConditionPicker
      value={condition}
      onChange={pick}
      open={picking}
      onOpenChange={setPicking}
      placeholder={section ? '输入域名、IP 或选择规则集' : '输入域名、IP、应用，或选择规则集'}
      className={cn(!section && 'min-w-60 flex-1')}
    />
  )
  const controls = (
    <div className={cn('flex items-center gap-2', !section && 'w-full sm:w-auto')}>
      <span className="shrink-0 text-sm text-muted-foreground" aria-hidden="true">
        →
      </span>
      <OutboundPicker
        value={target}
        onChange={pickTarget}
        open={choosingTarget}
        onOpenChange={setChoosingTarget}
        className={cn('min-w-0 flex-1', !section && 'sm:w-44 sm:flex-none')}
      />
      <Button ref={addButton} onClick={add} className="max-sm:px-2.5">
        <PlusIcon />
        <span className="max-sm:sr-only">添加</span>
      </Button>
    </div>
  )

  if (section) {
    return (
      <div className="grid gap-2">
        <p className="truncate text-[13px] font-medium">
          添加到「{section.title || '无标题'}」
          <span className="ml-1.5 font-normal text-muted-foreground">插入分组首位</span>
        </p>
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

/** The "+" on a section header: adds a rule into that section, right where it is. */
export function SectionAdd({ section, title }: { section: string; title: string }) {
  const [open, setOpen] = useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Tooltip content="在当前分组中添加规则">
        <PopoverTrigger asChild>
          <button
            type="button"
            onClick={stop}
            onDoubleClick={stop}
            aria-label={`在「${title}」中添加规则`}
            className="flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground/80 hover:bg-background/60 hover:text-foreground data-[state=open]:bg-background/60 data-[state=open]:text-foreground"
          >
            <PlusIcon className="size-4" />
          </button>
        </PopoverTrigger>
      </Tooltip>
      {/* Events from the portal still bubble through the header row in React. */}
      <PopoverContent
        align="end"
        className="w-[24rem] max-w-[calc(100vw-2rem)] p-3"
        onClick={stop}
        onDoubleClick={stop}
      >
        <AddRule section={{ id: section, title }} onAdded={() => setOpen(false)} />
      </PopoverContent>
    </Popover>
  )
}
