// Which nodes to keep: a source of the library, a source of a profile and a
// policy group all say it the same way.
import { useQuery } from '@tanstack/react-query'
import { ChevronDownIcon } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'

import { nodeType, PROTOCOLS, typeLabel } from '@/components/library/node'
import { Tick } from '@/components/ui/check'
import { Chip } from '@/components/ui/chip'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  keepHeight,
} from '@/components/ui/command'
import { CommitInput } from '@/components/ui/commit-input'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/menu'
import {
  onlyName,
  partsOf,
  singledOut,
  toggle,
  typedIn,
  withTyped,
  wordsOf,
} from '@/lib/patterns'
import { queries } from '@/lib/query'
import type { Diagnostic, Regions } from '@/lib/types'

/** What a filter keeps and leaves out, in a few words; '' when it keeps everything. */
export function useFilterText({
  filter,
  excludeFilter,
  excludeType,
}: {
  filter: string
  excludeFilter: string
  excludeType: string
}): string {
  const { data } = useQuery(queries.regions)
  const names = (patterns: string[]) =>
    patterns.map((pattern) =>
      pattern === data?.notices
        ? '订阅信息'
        : (data?.regions.find((r) => r.pattern === pattern)?.name ??
          `“${onlyName(pattern) ?? pattern}”`),
    )
  const { single, others } = singledOut(excludeFilter)
  // Between Chinese and what is not there is a space.
  const said = (verb: string, [first, ...more]: string[]) =>
    first && `${verb}${/^[!-~]/.test(first) ? ' ' : ''}${[first, ...more].join('、')}`
  return [
    said('仅保留', names(partsOf(filter))),
    said('排除', [...names(others), ...typesOf(excludeType).map(typeLabel)]),
    single.length > 0 && `停用 ${single.length} 个节点`,
  ]
    .filter(Boolean)
    .join(' · ')
}

/** The key a problem of a source or a group is about, as in override.proxy-name. */
export const keyOfProblem = ({ path }: Diagnostic): string => path.slice(2).join('.')

/** What is wrong with an expression of a source or a group, for the field that has it. */
export const ruleError = (problems: Diagnostic[], key: string): string | undefined =>
  problems.find((d) => keyOfProblem(d) === key)?.message.replace(/^.*?的(?=正则表达式)/, '')

/** Regions that need no search: the ones most subscriptions have. */
const COMMON = 8

const NONE: ReadonlySet<string> = new Set()

/** What there is a chip for: a region, or news of the subscription. */
interface Choice {
  key: string
  name: string
  /** The expression that finds it. */
  pattern: string
  label: string
  title: string
}

/** The regions, the most used first, and what has a chip without anyone looking for it. */
function choicesOf(
  { regions, notices }: Regions,
  exclude: boolean,
): Record<'regions' | 'usual', Choice[]> {
  const all = regions.map(({ code, flag, name, pattern }) => ({
    key: code,
    name,
    pattern,
    label: `${flag} ${name}`,
    title: `${exclude ? '排除' : '保留'}${name}的节点`,
  }))
  const usual = all.slice(0, COMMON)
  if (!exclude) return { regions: all, usual }
  const news = {
    key: 'notices',
    name: '订阅信息',
    pattern: notices,
    label: '订阅信息',
    title: '排除仅用于显示流量、到期时间或网址的条目',
  }
  // Lines back to China are what else most leave out.
  return { regions: all, usual: [news, ...all.filter((c) => c.key === 'CN'), ...usual] }
}

/** Every region, to be found by its name, code and cities; those without a chip come first. */
function MoreRegions({
  regions,
  isOn,
  onPick,
  open,
  onOpenChange,
}: {
  regions: Choice[]
  isOn: (choice: Choice) => boolean
  onPick: (choice: Choice) => void
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="flex h-7 items-center gap-1 rounded-md px-1.5 text-xs text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          更多地区
          <ChevronDownIcon className="size-3.5" />
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-60 p-0" aria-label="更多地区">
        <Command label="搜索地区">
          <CommandInput placeholder="搜索地区" />
          <CommandList ref={keepHeight}>
            <CommandEmpty>没有匹配的地区</CommandEmpty>
            <CommandGroup>
              {[...regions.slice(COMMON), ...regions.slice(0, COMMON)].map((c) => (
                <CommandItem
                  key={c.key}
                  value={c.key}
                  keywords={[c.name, c.key, ...wordsOf(c.pattern)]}
                  aria-checked={isOn(c)}
                  onSelect={() => onPick(c)}
                >
                  <Tick on={isOn(c)} />
                  {c.label}
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  )
}

/**
 * Keeps nodes by their names, or leaves them out: a chip for each region, and
 * a field for the rest, which are regular expressions.
 */
export function NameFilter({
  error,
  aside,
  value,
  onChange,
  onDraft,
  exclude = false,
  elsewhere = NONE,
}: {
  error?: string | undefined
  aside?: ReactNode
  value: string
  onChange: (next: string) => void
  /**
   * Hears of what is typed, and of null when that is over; `onChange` then
   * waits until it is done. Without it every keystroke counts.
   */
  onDraft?: ((next: string | null) => void) | undefined
  /** Leaves the nodes out. */
  exclude?: boolean
  /** Expressions of the filter that are shown in another way. */
  elsewhere?: ReadonlySet<string> | undefined
}) {
  const { data, isPending } = useQuery(queries.regions)
  const { regions, usual } = useMemo(
    () => (data ? choicesOf(data, exclude) : { regions: [], usual: [] }),
    [data, exclude],
  )
  const choices = useMemo(
    () => new Map([...usual, ...regions].map((c) => [c.pattern, c])),
    [usual, regions],
  )
  const known = useMemo(() => new Set([...elsewhere, ...choices.keys()]), [elsewhere, choices])

  const parts = partsOf(value)
  const isOn = (c: Choice) => parts.includes(c.pattern)
  // Nodes come in the order of the filter, which the chips that are on show.
  const on = parts.flatMap((part) => choices.get(part) ?? [])
  // What was just taken out stays within reach.
  const [out, setOut] = useState<Choice[]>([])
  const chips = [...new Set([...on, ...usual, ...out])]
  // While the list is open, nothing moves under it.
  const [held, setHeld] = useState<Choice[] | null>(null)

  const pick = (c: Choice) => onChange(toggle(value, c.pattern))
  const press = (c: Choice) => {
    if (isOn(c)) setOut([...out, c])
    pick(c)
  }

  const label = exclude ? '排除节点' : '保留节点'
  const typed = {
    value: typedIn(value, known),
    placeholder: exclude ? '例如 试用|过期' : '例如 专线|IPLC',
    'aria-label': `${label}：正则表达式`,
  }
  const written = (text: string) => withTyped(value, text, known)
  return (
    <Field
      label={label}
      hint={!exclude && (parts.length > 1 ? '节点按所选顺序排列' : '未选择时保留全部')}
      error={error}
      aside={aside}
    >
      {data && (
        <div role="group" aria-label={label} className="flex flex-wrap items-center gap-1.5">
          {(held ?? chips).map((c) => (
            <Chip
              key={c.key}
              on={isOn(c)}
              exclude={exclude}
              title={c.title}
              onClick={() => press(c)}
            >
              {c.label}
            </Chip>
          ))}
          <MoreRegions
            regions={regions}
            isOn={isOn}
            onPick={pick}
            open={held !== null}
            onOpenChange={(open) => setHeld(open ? chips : null)}
          />
        </div>
      )}
      {!isPending && (
        <div className="relative">
          {onDraft ? (
            <CommitInput
              {...typed}
              mono
              onDraft={(text) => onDraft(text === null ? null : written(text.trim()))}
              onCommit={(text) => onChange(written(text))}
              className="pl-22"
            />
          ) : (
            <Input
              {...typed}
              autoComplete="off"
              onChange={(e) => onChange(written(e.target.value))}
              className="pl-22 font-mono text-[12.5px]"
            />
          )}
          <span
            aria-hidden
            className="pointer-events-none absolute inset-y-0 left-2.5 flex items-center text-[13px] text-muted-foreground"
          >
            正则表达式
          </span>
        </div>
      )}
    </Field>
  )
}

/** Protocols, the usual ones first. */
const inOrder = (types: string[]) => {
  const at = (type: string) => (PROTOCOLS.includes(type) ? PROTOCOLS.indexOf(type) : Infinity)
  return [...new Set(types)].sort((a, b) => at(a) - at(b) || a.localeCompare(b))
}

/** The protocols that a filter leaves out, separated by "|". */
const typesOf = (excludeType: string) => excludeType.split('|').map(nodeType).filter(Boolean)

/** Leaves nodes out by their protocol. */
export function TypeFilter({
  error,
  value,
  onChange,
  types,
}: {
  error?: string | undefined
  value: string
  onChange: (next: string) => void
  /** The protocols of the nodes there are; the usual ones while there are none. */
  types: string[]
}) {
  const out = typesOf(value)
  const all = inOrder([...(types.length > 0 ? types.map(nodeType) : PROTOCOLS), ...out])
  return (
    <Field label="排除协议" error={error} group>
      <div className="flex flex-wrap items-center gap-1.5">
        {all.map((type) => {
          const on = out.includes(type)
          return (
            <Chip
              key={type}
              on={on}
              exclude
              onClick={() =>
                onChange((on ? out.filter((t) => t !== type) : [...out, type]).join('|'))
              }
            >
              {typeLabel(type)}
            </Chip>
          )
        })}
      </div>
    </Field>
  )
}
