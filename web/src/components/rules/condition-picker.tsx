import { useQuery } from '@tanstack/react-query'
import {
  CheckIcon,
  ChevronsUpDownIcon,
  GlobeIcon,
  ListIcon,
  MapPinIcon,
  PlusIcon,
  TagIcon,
} from 'lucide-react'
import { useMemo, useRef, useState, type KeyboardEvent } from 'react'

import { LinesLeftOut } from '@/components/lines-left-out'
import { entryFor, findsSet, type RuleSetForm } from '@/components/rulesets/model'
import { RuleSetSheet } from '@/components/rulesets/sheet'
import {
  Command,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import { DialogFor } from '@/components/ui/dialog'
import { useField } from '@/components/ui/field'
import { fieldLook } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/menu'
import { Mono, Spinner } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { takeLines } from '@/lib/pasted'
import { queries, queryClient } from '@/lib/query'
import { ruleType } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import type { RuleSet } from '@/lib/types'
import { cn, finds, formatCount } from '@/lib/utils'
import { useDoc, useKnownOutbounds } from '@/store/editor'

import {
  conditionKey,
  GEOIP_HINTS,
  GEOSITE_HINTS,
  geoHint,
  guesses,
  isLine,
  queryFor,
  readingOf,
  type Condition,
  type CopiedRules,
  type Names,
  type Reading,
  type TypedCondition,
} from './condition'
import { Off } from './rule-row'

const GEOSITE_SHOWN = 50

/** The categories of the GeoSite database. */
function useGeosite(enabled: boolean) {
  return useQuery({
    queryKey: ['geosite'],
    queryFn: api.geosite,
    enabled,
    staleTime: 10 * 60_000,
    // Mio downloads the database on first use.
    refetchInterval: (q) => (q.state.data?.pending ? 2000 : false),
  })
}

/** Codes that contain the query, those starting with it first. */
function findCodes(codes: string[], query: string): string[] {
  const q = query.toLowerCase()
  const found = codes.filter((c) => c.includes(q))
  found.sort((a, b) => Number(!a.startsWith(q)) - Number(!b.startsWith(q)) || a.length - b.length)
  return found.slice(0, GEOSITE_SHOWN)
}

/** A new set from what was searched: an address, a domain or IP, or a name. */
function startFrom(query: string): Partial<RuleSetForm> {
  const q = query.trim()
  if (!q) return {}
  if (/^https?:\/\//i.test(q)) return { kind: 'remote', url: q }
  const entry = entryFor(q)
  if (entry) return { kind: 'manual', text: entry }
  return { name: q.replaceAll(',', ' ') }
}

/** Said of a condition on where a connection comes from. */
const Source = ({ value }: { value: Condition }) =>
  value.src && <span className="shrink-0 text-xs text-muted-foreground">按来源地址</span>

/** A condition in a line: what it is, and what it holds. */
export function ConditionLabel({ value }: { value: Condition }) {
  if ('set' in value) {
    const { set } = value
    return (
      <span className="flex min-w-0 items-center gap-2">
        {set.kind === 'remote' ? <GlobeIcon /> : <ListIcon />}
        <span className="truncate">{set.name}</span>
        <Source value={value} />
        {set.note && <span className="truncate text-xs text-muted-foreground">{set.note}</span>}
      </span>
    )
  }
  if (value.type !== 'GEOIP' && value.type !== 'GEOSITE')
    return (
      <span className="flex min-w-0 items-center gap-2">
        <span className="shrink-0 text-xs text-muted-foreground">
          {ruleType(value.type)?.label}
        </span>
        <span className="truncate">{value.code}</span>
        <Source value={value} />
      </span>
    )
  const hint = geoHint(value.type, value.code)
  return (
    <span className="flex min-w-0 items-center gap-2">
      {value.type === 'GEOSITE' ? <TagIcon /> : <MapPinIcon />}
      <span className="shrink-0 font-mono text-[12.5px]">
        {value.type}:{value.code}
      </span>
      <Source value={value} />
      {hint && <span className="truncate text-xs text-muted-foreground">{hint}</span>}
    </span>
  )
}

/** A condition to pick, and what else a line says of its rule. */
function Choice({
  value,
  rule,
  known,
  chosen,
  onSelect,
}: {
  value: string
  rule: TypedCondition
  known: ReadonlySet<string>
  chosen: boolean
  onSelect: () => void
}) {
  return (
    <CommandItem value={value} onSelect={onSelect}>
      <TagIcon />
      <span className="min-w-0 flex-1 truncate">{'set' in rule ? rule.set.name : rule.code}</span>
      <Source value={rule} />
      {rule.disabled && <Off />}
      {rule.outbound && <To name={rule.outbound} known={known} />}
      <span className="shrink-0 text-xs text-muted-foreground">
        {rule.type === 'DOMAIN-SUFFIX'
          ? '含子域名'
          : rule.type === 'DOMAIN'
            ? '仅此域名'
            : ruleType(rule.type)?.label}
      </span>
      {chosen && <CheckIcon className="ml-auto !text-primary" />}
    </CommandItem>
  )
}

/** Where a copied rule goes, in a colour of its own when there is no such outbound here. */
function To({ name = '', known }: { name: string | undefined; known: ReadonlySet<string> }) {
  const isHere = known.has(name)
  return (
    <span
      className={cn('max-w-32 shrink-0 truncate', !isHere && 'text-warning')}
      title={name && !isHere ? `「${name}」不存在` : name}
    >
      → {name || '未指定'}
    </span>
  )
}

/** How many of the lines that were pasted to show. */
const LINES_SHOWN = 8

/** The rules that are added together. */
function RulesFound({ parts, known }: { parts: CopiedRules[]; known: ReadonlySet<string> }) {
  const lines = parts.flatMap(({ group, rules }, i) => [
    ...(group
      ? [
          <li key={i} className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
            <span className="truncate">分组「{group.name}」</span>
            {group.disabled && <Off />}
          </li>,
        ]
      : []),
    ...rules.map((rule, j) => (
      <li
        key={`${i}.${j}`}
        className={cn('flex min-w-0 items-center gap-2 [&_svg]:size-3.5', group && 'pl-3')}
      >
        <ConditionLabel value={rule} />
        {rule.disabled && <Off />}
        <span className="ml-auto" />
        <To name={rule.outbound} known={known} />
      </li>
    )),
  ])
  const rules = parts.flatMap((part) => part.rules)
  const open = rules.filter((rule) => !known.has(rule.outbound ?? '')).length
  return (
    <>
      <ul aria-label="识别到的规则" className="grid grid-cols-1 gap-1 px-2 py-1 text-[13px]">
        {lines.slice(0, LINES_SHOWN)}
        {lines.length > LINES_SHOWN && (
          <li className="text-xs text-muted-foreground">
            另有 {formatCount(lines.length - LINES_SHOWN)} 行
          </li>
        )}
      </ul>
      {open > 0 && (
        <p className="px-2 py-1 text-xs text-muted-foreground">
          {open < rules.length && `其中 ${formatCount(open)} 条`}
          未指定出口或出口不存在，将使用所选出口。
        </p>
      )}
    </>
  )
}

/** Enter presses the button it is on rather than choosing the option that is marked. */
const forButtons = (e: KeyboardEvent) => e.key === 'Enter' && e.stopPropagation()

/** Lines that no rule can be made of, by why that is. */
function SkippedLines({ skipped }: Pick<Reading, 'skipped'>) {
  const all = skipped.reduce((n, { count }) => n + count, 0)
  if (all === 0) return null
  return (
    <div className="grid grid-cols-1 gap-2 px-2 py-1 text-xs" onKeyDown={forButtons}>
      <p className="text-warning">无法添加 {formatCount(all)} 行，将跳过：</p>
      <ul className="grid grid-cols-1 gap-2">
        {skipped.map(({ kind, reason, count, lines }) => (
          <li key={`${kind}:${reason}`} className="grid grid-cols-1 gap-0.5">
            <span>
              {reason}
              {count > 1 && `（${formatCount(count)} 行）`}
            </span>
            <LinesLeftOut lines={lines} count={count} />
          </li>
        ))}
      </ul>
    </div>
  )
}

/**
 * What the server reads in a line that was typed, or in several that were pasted. The first option
 * is there from the start, as people press Enter before it has a name.
 */
function WrittenRules({
  text,
  reading,
  error,
  together,
  current,
  onSelect,
}: {
  text: string
  /** Null until it is there. */
  reading: Reading | null
  error: Error | null
  /** Whether several rules can be added at once, instead of one of them. */
  together: boolean
  /** The key of the condition there is now. */
  current: string
  onSelect: (index: number) => void
}) {
  const known = useKnownOutbounds()
  const { parts = [], skipped = [] } = reading ?? {}
  const rules = parts.flatMap((part) => part.rules)
  const all = together && (rules.length > 1 || parts.some((part) => part.group))
  // A line on its own has its reason beside it.
  const alone = rules.length === 0 && skipped.length === 1 && skipped[0]!.count === 1
  const problem = error
    ? errorMessage(error)
    : reading && rules.length === 0 && (alone ? skipped[0]!.reason : '没有可以添加的规则')
  return (
    <CommandGroup heading="仅用于当前配置">
      {rules.length > 0 && !all ? (
        rules
          .slice(0, LINES_SHOWN)
          .map((rule, i) => (
            <Choice
              key={i}
              value={i === 0 ? 'written' : `written:${i}`}
              rule={rule}
              known={known}
              chosen={conditionKey(rule) === current}
              onSelect={() => onSelect(i)}
            />
          ))
      ) : (
        <CommandItem value="written" onSelect={() => onSelect(0)}>
          {all ? <PlusIcon /> : reading || error ? <TagIcon /> : <Spinner />}
          <span className="grid min-w-0 flex-1 grid-cols-1">
            <span className="truncate">
              {all ? `添加 ${formatCount(rules.length)} 条规则` : text}
            </span>
            {problem && <span className="text-xs text-warning">{problem}</span>}
          </span>
        </CommandItem>
      )}
      {all && <RulesFound parts={parts} known={known} />}
      {!alone && <SkippedLines skipped={skipped} />}
    </CommandGroup>
  )
}

/**
 * Picks what a rule matches on: a set of the rule library, a category of
 * the Geo databases, or a set made on the spot.
 */
export function ConditionPicker({
  value,
  onChange,
  several = 0,
  onRules,
  open: openProp,
  onOpenChange,
  placeholder = '输入域名、IP 或选择规则集',
  className,
  'aria-label': label,
}: {
  value: Condition | null
  onChange: (c: TypedCondition) => void
  /** Takes several rules at once, and groups of them, where there is use for them. */
  onRules?: (parts: CopiedRules[]) => void
  /** How many of those there are instead of one value. */
  several?: number
  open?: boolean
  onOpenChange?: (open: boolean) => void
  placeholder?: string
  className?: string
  /** Unless a field around it says what it is for. */
  'aria-label'?: string
}) {
  const field = useField()
  const [openState, setOpenState] = useState(false)
  const open = openProp ?? openState
  const setOpen = (o: boolean) => {
    if (o && value) setQuery(queryFor(value))
    setOpenState(o)
    onOpenChange?.(o)
    if (!o) search('')
  }
  const [query, setQuery] = useState('')
  /** Several lines, which are more than the field can show. */
  const [pasted, setPasted] = useState<string | null>(null)
  /** The text someone chose, which may have to be read first. */
  const chosen = useRef<string | null>(null)
  const search = (text: string, lines: string | null = null) => {
    setQuery(text)
    setPasted(lines)
    chosen.current = null
  }
  const [creating, setCreating] = useState<Partial<RuleSetForm> | null>(null)
  const library = useQuery(queries.ruleSets)
  const geosite = useGeosite(open)
  const q = pasted === null ? query.trim() : ''
  const written = pasted ?? (isLine(q) ? q : null)
  const converted = useQuery({
    ...queries.convertedRules(written ?? ''),
    enabled: written !== null,
    // What one types goes on from what there was.
    placeholderData: (before) => (pasted === null ? before : undefined),
  })

  const doc = useDoc()
  const known = useKnownOutbounds()
  const names = useMemo<Names>(() => {
    const list = library.data ?? []
    return {
      outbounds: known,
      // By the names of this config first, then by those in the library, or by where a set is from.
      sets: new Map([
        ...list.flatMap((set) => (set.url ? [[set.url, set] as const] : [])),
        ...list.map((set) => [set.name, set] as const),
        ...setsByName(doc, list),
      ]),
    }
  }, [doc, known, library.data])
  const reading = useMemo(
    () => (converted.data ? readingOf(converted.data, names) : null),
    [converted.data, names],
  )
  const direct = useMemo(() => (written === null ? guesses(q) : []), [written, q])
  const sets = useMemo(() => (library.data ?? []).filter((s) => findsSet(s, q)), [library.data, q])
  const codes = geosite.data?.codes
  const sites = useMemo(() => {
    if (q)
      return codes?.length
        ? findCodes(codes, q)
        : /^[\w!@.-]*[a-z][\w!@.-]*$/i.test(q)
          ? [q.toLowerCase()]
          : []
    const common = Object.keys(GEOSITE_HINTS)
    return codes?.length ? common.filter((c) => codes.includes(c)) : common
  }, [codes, q])
  const ips = useMemo(() => {
    const common = Object.keys(GEOIP_HINTS)
    if (!q) return common
    const found = common.filter((c) => finds(q, c, GEOIP_HINTS[c]))
    const typed = /^[a-z]{2}$/i.test(q)
      ? q.toUpperCase()
      : /^[a-z][\w-]{2,}$/i.test(q)
        ? q.toLowerCase()
        : ''
    return typed && !found.includes(typed) ? [...found, typed] : found
  }, [q])

  const current = value ? conditionKey(value) : ''
  const pick = (c: TypedCondition) => {
    onChange(c)
    setOpen(false)
  }
  /** Takes one of the rules in what is written, or all of them, unless the text changes meanwhile. */
  const pickWritten = async (index: number) => {
    if (written === null) return
    chosen.current = written
    const reply = await queryClient.fetchQuery(queries.convertedRules(written)).catch(() => null)
    if (!reply || chosen.current !== written) return
    const { parts } = readingOf(reply, names)
    const rules = parts.flatMap((part) => part.rules)
    if (onRules && (rules.length > 1 || parts.some((part) => part.group))) {
      onRules(parts)
      setOpen(false)
    } else if (rules[index]) pick(rules[index])
  }
  /** Shows as much of several lines as there is to see. That it changes has the first option marked. */
  const searchLines = (text: string) =>
    search(text.trim().slice(0, 200).replaceAll(/\s+/g, ' '), text)
  const check = (c: Condition) =>
    conditionKey(c) === current && <CheckIcon className="ml-auto !text-primary" />

  return (
    <>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <button
            {...field}
            type="button"
            role="combobox"
            aria-label={label}
            className={cn(
              fieldLook,
              'flex h-9 items-center justify-between gap-2 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground',
              className,
            )}
          >
            {value ? (
              <ConditionLabel value={value} />
            ) : (
              <span className={cn('truncate', !several && 'text-muted-foreground')}>
                {several ? `已粘贴的 ${formatCount(several)} 条规则` : placeholder}
              </span>
            )}
            <ChevronsUpDownIcon className="opacity-50" />
          </button>
        </PopoverTrigger>
        <PopoverContent aria-label={placeholder} className="w-[22rem] max-w-[calc(100vw-2rem)] p-0">
          <Command label="搜索匹配条件" shouldFilter={false}>
            <CommandInput
              value={query}
              onValueChange={(text) => search(text)}
              onPaste={(e) => takeLines(e, searchLines)}
              placeholder="域名、IP、应用、端口、规则集或 Geo 分类"
            />
            <CommandList>
              {written !== null && (
                <WrittenRules
                  text={written}
                  reading={reading}
                  error={converted.error}
                  together={!!onRules}
                  current={current}
                  onSelect={pickWritten}
                />
              )}
              {pasted === null && (
                <>
                  {direct.length > 0 && (
                    <CommandGroup heading="仅用于当前配置">
                      {direct.map((c) => (
                        <Choice
                          key={c.type}
                          value={conditionKey(c)}
                          rule={c}
                          known={known}
                          chosen={conditionKey(c) === current}
                          onSelect={() => pick(c)}
                        />
                      ))}
                    </CommandGroup>
                  )}
                  {!q && (
                    <p className="border-b px-3 py-2 text-xs text-muted-foreground">
                      输入 example.com、IP 段或应用名，直接添加到本配置。也可以写完整的条件，例如{' '}
                      <Mono>DOMAIN-REGEX,^ads?\.</Mono>
                      {onRules && '，或一次粘贴多条规则'}。
                    </p>
                  )}
                  <CommandGroup heading="共享规则库">
                    {library.isPending && (
                      <p className="flex items-center gap-2 px-2 py-1.5 text-sm text-muted-foreground">
                        <Spinner className="size-3.5" />
                        正在读取…
                      </p>
                    )}
                    {library.data && sets.length === 0 && (
                      <p className="px-2 py-1.5 text-sm text-muted-foreground">
                        {library.data.length === 0 ? '暂无规则集。' : '未找到匹配的规则集。'}
                      </p>
                    )}
                    {sets.map((set) => (
                      <CommandItem
                        key={set.id}
                        value={`set:${set.id}`}
                        onSelect={() => pick({ type: 'RULE-SET', set })}
                      >
                        {set.kind === 'remote' ? <GlobeIcon /> : <ListIcon />}
                        <span className="grid min-w-0 flex-1">
                          <span className="truncate">{set.name}</span>
                          {set.note && (
                            <span className="truncate text-xs text-muted-foreground">
                              {set.note}
                            </span>
                          )}
                        </span>
                        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                          {formatCount(set.state.count)} 条
                        </span>
                        {check({ type: 'RULE-SET', set })}
                      </CommandItem>
                    ))}
                    <CommandItem
                      value="create"
                      onSelect={() => {
                        setCreating(startFrom(q))
                        setOpen(false)
                      }}
                    >
                      <PlusIcon />
                      <span className="truncate">
                        {q ? `使用「${q}」新建共享规则集` : '新建共享规则集…'}
                      </span>
                    </CommandItem>
                  </CommandGroup>

                  {sites.length > 0 && (
                    <CommandGroup heading={q ? 'GEOSITE 域名分类' : '常用的 GEOSITE 域名分类'}>
                      {sites.map((code) => {
                        const c: Condition = { type: 'GEOSITE', code }
                        return (
                          <CommandItem
                            key={code}
                            value={`geosite:${code}`}
                            onSelect={() => pick(c)}
                          >
                            <TagIcon />
                            <span className="shrink-0 font-mono text-[12.5px]">{code}</span>
                            <span className="truncate text-xs text-muted-foreground">
                              {GEOSITE_HINTS[code]}
                            </span>
                            {check(c)}
                          </CommandItem>
                        )
                      })}
                    </CommandGroup>
                  )}
                  {q && geosite.data?.error && (
                    <p className="px-3 pb-2 text-xs text-muted-foreground">{geosite.data.error}</p>
                  )}

                  {ips.length > 0 && (
                    <CommandGroup heading="GEOIP 地址归属地">
                      {ips.map((code) => {
                        const c: Condition = { type: 'GEOIP', code }
                        return (
                          <CommandItem key={code} value={`geoip:${code}`} onSelect={() => pick(c)}>
                            <MapPinIcon />
                            <span className="shrink-0 font-mono text-[12.5px]">{code}</span>
                            <span className="truncate text-xs text-muted-foreground">
                              {GEOIP_HINTS[code] ?? (code.length === 2 ? '该国家或地区的 IP' : '')}
                            </span>
                            {check(c)}
                          </CommandItem>
                        )
                      })}
                    </CommandGroup>
                  )}
                </>
              )}
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>

      <DialogFor value={creating} onClose={() => setCreating(null)}>
        {(start) => (
          <RuleSetSheet
            target={{ set: null, start }}
            onDone={() => setCreating(null)}
            onSaved={(set: RuleSet) => onChange({ type: 'RULE-SET', set })}
          />
        )}
      </DialogFor>
    </>
  )
}
