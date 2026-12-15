import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'

import { api } from '@/lib/api'
import type { Region } from '@/lib/types'
import { cn } from '@/lib/utils'

/** The regions Mio recognizes; they do not change while the panel runs. */
export function useRegions() {
  return useQuery({ queryKey: ['regions'], queryFn: api.regions, staleTime: Infinity })
}

/** The expressions of a backtick-separated list, as filter and exclude-filter take them. */
export function patternParts(value: string): string[] {
  return value.trim() ? value.split('`') : []
}

/** Adds the expression to the list, or takes it out when it is there. */
export function togglePattern(value: string, pattern: string): string {
  const parts = patternParts(value)
  const next = parts.includes(pattern) ? parts.filter((p) => p !== pattern) : [...parts, pattern]
  return next.join('`')
}

/** Regions shown before 更多: the ones most subscriptions have. */
const COMMON = 8

/**
 * Chips that put a region's expression in a filter or take it out. Each
 * region is one expression of the list, so a filter keeps their order.
 */
export function RegionChips({
  value,
  onChange,
  exclude = false,
}: {
  value: string
  onChange: (next: string) => void
  /** For exclude-filter: notices and back-to-China nodes come first, chosen chips are struck out. */
  exclude?: boolean
}) {
  const { data } = useRegions()
  const [more, setMore] = useState(false)
  if (!data) return null
  const parts = patternParts(value)
  const lead = exclude ? data.regions.filter((r) => r.code === 'CN') : []
  const rest = data.regions.filter((r) => !lead.includes(r))
  const shown = more ? rest : rest.filter((r, i) => i < COMMON || parts.includes(r.pattern))
  const chip = (key: string, label: string, pattern: string, title: string) => {
    const on = parts.includes(pattern)
    return (
      <button
        key={key}
        type="button"
        aria-pressed={on}
        title={title}
        onClick={() => onChange(togglePattern(value, pattern))}
        className={cn(
          'h-6 rounded-md px-2 text-xs transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring/40',
          on
            ? exclude
              ? 'tone tone-red line-through'
              : 'tone tone-blue'
            : 'text-muted-foreground ring-1 ring-border ring-inset hover:bg-muted hover:text-foreground',
        )}
      >
        {label}
      </button>
    )
  }
  const region = (r: Region) =>
    chip(r.code, `${r.flag} ${r.name}`, r.pattern, `${exclude ? '排除' : '只保留'}${r.name}的节点`)
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {exclude &&
        chip(
          'notices',
          '剩余流量、到期等提示',
          data.notices,
          '排除订阅里用来显示流量、到期时间、官网的假节点',
        )}
      {lead.map(region)}
      {shown.map(region)}
      {rest.length > COMMON && (
        <button
          type="button"
          onClick={() => setMore((m) => !m)}
          className="h-6 rounded-md px-1.5 text-xs text-muted-foreground underline-offset-2 outline-none hover:text-foreground hover:underline focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          {more ? '收起' : `更多地区（${rest.length - COMMON}）`}
        </button>
      )}
    </div>
  )
}
