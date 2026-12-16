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
import { useMemo, useState, type ReactNode } from 'react'

import { BEHAVIOR, entryFor, findsSet, type RuleSetForm } from '@/components/rulesets/model'
import { RuleSetSheet } from '@/components/rulesets/sheet'
import {
  Command,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import { Dialog } from '@/components/ui/dialog'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/menu'
import { Spinner } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { ruleType } from '@/lib/rules'
import type { RuleSet } from '@/lib/types'
import { cn } from '@/lib/utils'
import { mapOf, str } from '@/lib/yaml'
import { useDoc } from '@/store/editor'

import {
  localConditions,
  conditionKey,
  GEOIP_HINTS,
  GEOSITE_HINTS,
  geoHint,
  type Condition,
} from './condition'

const GEOSITE_SHOWN = 50

/** The geosite categories the database devices get has, by the config's geox-url. */
function useGeosite(enabled: boolean) {
  const doc = useDoc()
  const url = str(mapOf(doc, 'geox-url')?.get('geosite'))
  return useQuery({
    queryKey: ['geosite', url],
    queryFn: () => api.geosite(url),
    enabled,
    staleTime: 10 * 60_000,
    // Mio downloads the database on first use.
    refetchInterval: (q) => (q.state.data?.error?.includes('正在下载') ? 2000 : false),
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
  if (entry) return { kind: 'manual', behavior: entry.behavior, text: entry.entry }
  return { name: q.replaceAll(',', ' ') }
}

/** A condition in a line: what it is, and what it holds. */
export function ConditionLabel({ value }: { value: Condition }) {
  if (value.type === 'RULE-SET') {
    const { set } = value
    return (
      <span className="flex min-w-0 items-center gap-2">
        {set.kind === 'remote' ? <GlobeIcon /> : <ListIcon />}
        <span className="truncate">{set.name}</span>
        <span className="shrink-0 text-xs text-muted-foreground">
          {BEHAVIOR[set.behavior].label}
        </span>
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
      </span>
    )
  const hint = geoHint(value.type, value.code)
  return (
    <span className="flex min-w-0 items-center gap-2">
      {value.type === 'GEOSITE' ? <TagIcon /> : <MapPinIcon />}
      <span className="shrink-0 font-mono text-[12.5px]">
        {value.type}:{value.code}
      </span>
      {hint && <span className="truncate text-xs text-muted-foreground">{hint}</span>}
    </span>
  )
}

/**
 * Picks what a rule matches on: a set of the rule library, a category of
 * the Geo databases, or a set made on the spot.
 */
export function ConditionPicker({
  value,
  onChange,
  open: openProp,
  onOpenChange,
  placeholder = '输入域名、IP 或选择规则集',
  className,
  align = 'start',
  trigger,
}: {
  value: Condition | null
  onChange: (c: Condition) => void
  open?: boolean
  onOpenChange?: (open: boolean) => void
  placeholder?: string
  className?: string
  align?: 'start' | 'end' | 'center'
  trigger?: ReactNode
}) {
  const [openState, setOpenState] = useState(false)
  const open = openProp ?? openState
  const setOpen = (o: boolean) => {
    if (o && value && value.type !== 'RULE-SET') setQuery(value.code)
    setOpenState(o)
    onOpenChange?.(o)
    if (!o) setQuery('')
  }
  const [query, setQuery] = useState('')
  const [creating, setCreating] = useState<Partial<RuleSetForm> | null>(null)
  const library = useQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets })
  const geosite = useGeosite(open)
  const q = query.trim()

  const direct = localConditions(q)
  const sets = useMemo(() => (library.data ?? []).filter((s) => findsSet(s, q)), [library.data, q])
  const codes = geosite.data?.codes
  const sites = useMemo(() => {
    if (q)
      return codes?.length ? findCodes(codes, q) : /^[\w!@.-]+$/.test(q) ? [q.toLowerCase()] : []
    const common = Object.keys(GEOSITE_HINTS)
    return codes?.length ? common.filter((c) => codes.includes(c)) : common
  }, [codes, q])
  const ips = useMemo(() => {
    const common = Object.keys(GEOIP_HINTS)
    if (!q) return common
    const found = common.filter(
      (c) => c.toLowerCase().includes(q.toLowerCase()) || GEOIP_HINTS[c]!.includes(q),
    )
    const typed = /^[a-z]{2}$/i.test(q)
      ? q.toUpperCase()
      : /^[\w-]{3,}$/.test(q)
        ? q.toLowerCase()
        : ''
    return typed && !found.includes(typed) ? [...found, typed] : found
  }, [q])

  const current = value ? conditionKey(value) : ''
  const pick = (c: Condition) => {
    onChange(c)
    setOpen(false)
  }
  const check = (c: Condition) =>
    conditionKey(c) === current && <CheckIcon className="ml-auto !text-primary" />

  return (
    <>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          {trigger ?? (
            <button
              type="button"
              className={cn(
                'flex h-9 w-full min-w-0 items-center justify-between gap-2 rounded-md border border-input bg-card px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25 [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted-foreground',
                className,
              )}
            >
              {value ? (
                <ConditionLabel value={value} />
              ) : (
                <span className="truncate text-muted-foreground">{placeholder}</span>
              )}
              <ChevronsUpDownIcon className="opacity-50" />
            </button>
          )}
        </PopoverTrigger>
        <PopoverContent className="w-[22rem] max-w-[calc(100vw-2rem)] p-0" align={align}>
          <Command shouldFilter={false}>
            <CommandInput
              value={query}
              onValueChange={setQuery}
              placeholder="域名、IP、应用、端口、规则集或 Geo 分类"
            />
            <CommandList>
              {direct.length > 0 && (
                <CommandGroup heading="添加到当前配置">
                  {direct.map((c) => (
                    <CommandItem key={c.type} value={conditionKey(c)} onSelect={() => pick(c)}>
                      <TagIcon />
                      <span className="min-w-0 flex-1 truncate">{c.code}</span>
                      <span className="shrink-0 text-xs text-muted-foreground">
                        {c.type === 'DOMAIN-SUFFIX'
                          ? '含子域名'
                          : c.type === 'DOMAIN'
                            ? '仅此域名'
                            : ruleType(c.type)?.label}
                      </span>
                      {check(c)}
                    </CommandItem>
                  ))}
                </CommandGroup>
              )}
              {!q && (
                <p className="border-b px-3 py-2 text-xs text-muted-foreground">
                  输入 example.com、IP 段或应用名，直接添加到本配置。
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
                    {library.data.length === 0 ? '规则库还是空的。' : '没有匹配的规则集合。'}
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
                        <span className="truncate text-xs text-muted-foreground">{set.note}</span>
                      )}
                    </span>
                    <span className="shrink-0 text-xs text-muted-foreground">
                      {BEHAVIOR[set.behavior].label}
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
                    {q ? `新建共享规则集，从「${q}」开始` : '新建共享规则集…'}
                  </span>
                </CommandItem>
              </CommandGroup>

              {sites.length > 0 && (
                <CommandGroup heading={q ? 'geosite 域名分类' : '常用的 geosite 域名分类'}>
                  {sites.map((code) => {
                    const c: Condition = { type: 'GEOSITE', code }
                    return (
                      <CommandItem key={code} value={`geosite:${code}`} onSelect={() => pick(c)}>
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
                <CommandGroup heading="geoip IP 归属地">
                  {ips.map((code) => {
                    const c: Condition = { type: 'GEOIP', code }
                    return (
                      <CommandItem key={code} value={`geoip:${code}`} onSelect={() => pick(c)}>
                        <MapPinIcon />
                        <span className="shrink-0 font-mono text-[12.5px]">{code}</span>
                        <span className="truncate text-xs text-muted-foreground">
                          {GEOIP_HINTS[code] ?? (code.length === 2 ? '这个国家或地区的 IP' : '')}
                        </span>
                        {check(c)}
                      </CommandItem>
                    )
                  })}
                </CommandGroup>
              )}
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>

      <Dialog open={creating !== null} onOpenChange={(o) => !o && setCreating(null)}>
        {creating && (
          <RuleSetSheet
            target={{ set: null, start: creating }}
            onDone={() => setCreating(null)}
            onSaved={(set: RuleSet) => onChange({ type: 'RULE-SET', set })}
          />
        )}
      </Dialog>
    </>
  )
}
