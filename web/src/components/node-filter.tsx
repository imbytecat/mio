// Which nodes to keep: a source of the library, a source of a profile and a
// policy group all say it the same way.
import { useQuery } from '@tanstack/react-query'
import { useMemo, useState, type ReactNode } from 'react'

import { nodeType, PROTOCOLS, typeLabel } from '@/components/library/node'
import { Chip } from '@/components/ui/chip'
import { CommitInput } from '@/components/ui/commit-input'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { onlyName, partsOf, singledOut, toggle, typedIn, withTyped } from '@/lib/patterns'
import type { Diagnostic, Region } from '@/lib/types'

/** The regions Mio recognizes; they do not change while the panel runs. */
export function useRegions() {
  return useQuery({ queryKey: ['regions'], queryFn: api.regions, staleTime: Infinity })
}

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
  const { data } = useRegions()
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
    said('只保留', names(partsOf(filter))),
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

/** Regions shown before 更多: the ones most subscriptions have. */
const COMMON = 8

const NONE: ReadonlySet<string> = new Set()

/**
 * Keeps nodes by their names, or leaves them out: a chip for each region, and
 * a field for the rest, which are regular expressions.
 */
export function NameFilter({
  label,
  hint,
  error,
  aside,
  value,
  onChange,
  onDraft,
  exclude = false,
  elsewhere = NONE,
}: {
  label: string
  hint?: ReactNode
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
  const { data } = useRegions()
  const [more, setMore] = useState(false)
  const known = useMemo(
    () => new Set([...elsewhere, ...(data?.regions ?? []).map((r) => r.pattern), data?.notices]),
    [elsewhere, data],
  ) as ReadonlySet<string>

  const parts = partsOf(value)
  // To leave out, notices and lines back to China come first.
  const [lead, rest] = useMemo(() => {
    const regions = data?.regions ?? []
    const first = exclude ? regions.filter((r) => r.code === 'CN') : []
    return [first, regions.filter((r) => !first.includes(r))]
  }, [data, exclude])
  const shown = more ? rest : rest.filter((r, i) => i < COMMON || parts.includes(r.pattern))
  const chip = (key: string, text: string, pattern: string, title: string) => (
    <Chip
      key={key}
      on={parts.includes(pattern)}
      exclude={exclude}
      title={title}
      onClick={() => onChange(toggle(value, pattern))}
    >
      {text}
    </Chip>
  )
  const region = (r: Region) =>
    chip(r.code, `${r.flag} ${r.name}`, r.pattern, `${exclude ? '排除' : '保留'}${r.name}的节点`)

  const typed = {
    value: typedIn(value, known),
    placeholder: exclude ? '其他关键词，例如 试用|过期' : '其他关键词，例如 专线|IPLC',
  }
  const written = (text: string) => withTyped(value, text, known)
  return (
    <Field label={label} hint={hint} error={error} aside={aside}>
      {data && (
        <div role="group" aria-label={label} className="flex flex-wrap items-center gap-1.5">
          {exclude &&
            chip('notices', '订阅信息', data.notices, '排除只用来显示流量、到期时间或网址的条目')}
          {lead.map(region)}
          {shown.map(region)}
          {rest.length > shown.length && (
            <button
              type="button"
              onClick={() => setMore(true)}
              className="h-7 rounded-md px-1.5 text-xs text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/40"
            >
              更多地区
            </button>
          )}
        </div>
      )}
      {onDraft ? (
        <CommitInput
          {...typed}
          mono
          onDraft={(text) => onDraft(text === null ? null : written(text.trim()))}
          onCommit={(text) => onChange(written(text))}
        />
      ) : (
        <Input
          {...typed}
          autoComplete="off"
          onChange={(e) => onChange(written(e.target.value))}
          className="font-mono text-[12.5px]"
        />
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
