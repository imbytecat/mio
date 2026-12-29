import { GlobeIcon, ListIcon, type LucideIcon } from 'lucide-react'

import { callProblems, fileOf, newID, type Called } from '@/lib/ident'
import { isHTTP, withInterval } from '@/lib/library'
import type { RuleSet, RuleSetKind, RuleSetSpec, RuleSetView, SkipKind } from '@/lib/types'
import { beginning, finds } from '@/lib/utils'

export const SKIP_KIND: Record<SkipKind, { label: string; tone: 'warning' | 'outline' }> = {
  unsupported: { label: '不支持', tone: 'warning' },
  invalid: { label: '无法识别', tone: 'warning' },
  ignored: { label: '已忽略', tone: 'outline' },
}

export const KIND: Record<RuleSetKind, string> = { remote: '远程规则集', manual: '自定义规则集' }

/** The icon of a set: downloaded, or hand-written. */
export const iconOf = ({ kind }: Pick<RuleSet, 'kind'>): LucideIcon =>
  kind === 'manual' ? ListIcon : GlobeIcon

/** How often Mio downloads a remote list; '' is the default, daily. */
export const INTERVALS = [
  { value: '3600', label: '每小时' },
  { value: '43200', label: '每 12 小时' },
  { value: '', label: '每天' },
  { value: '604800', label: '每周' },
]

/** An interval as the options have it. */
const intervalOf = (seconds: number | undefined): string =>
  seconds && seconds !== 86400 ? String(seconds) : ''

export function intervalLabel(seconds: number | undefined): string {
  const value = intervalOf(seconds)
  return withInterval(INTERVALS, value).find((i) => i.value === value)!.label
}

/** A set as the editor holds it. */
export interface RuleSetForm extends Called {
  note: string
  kind: RuleSetKind
  url: string
  /** Seconds; '' for the default. */
  interval: string
  text: string
}

export function formOf(set: RuleSetSpec | null, start: Partial<RuleSetForm> = {}): RuleSetForm {
  return {
    key: set?.key ?? '',
    name: set?.name ?? '',
    note: set?.note ?? '',
    kind: set?.kind ?? 'remote',
    url: set?.url ?? '',
    interval: intervalOf(set?.interval),
    text: set?.text ?? '',
    ...start,
  }
}

/** A name for a list from its address: that of the file, with room for a number behind it. */
export const nameFromURL = (url: string): string => beginning(fileOf(url), 60)

/** The ID that a set gets when it is given none: the server makes the same one. */
export const idFor = ({ name, url }: RuleSetForm, taken: Iterable<string>): string =>
  newID(taken, '', name, fileOf(url), 'rules')

export function specOf(f: RuleSetForm): RuleSetSpec {
  const spec: RuleSetSpec = { key: f.key.trim(), name: f.name.trim(), kind: f.kind }
  if (f.note.trim()) spec.note = f.note.trim()
  if (f.kind === 'remote') {
    spec.url = f.url.trim()
    if (f.interval) spec.interval = Number(f.interval)
  } else {
    spec.text = f.text
  }
  return spec
}

/** Lines that are rules, not blank or comments. */
export function ruleLines(text: string): string[] {
  return text
    .split('\n')
    .map((l) => l.trim())
    .filter((l) => l && !l.startsWith('#'))
}

export type FormErrors = Partial<Record<keyof RuleSetForm, string>>

/** What keeps the form from being saved, beside the other sets of the library. */
export function validateForm(f: RuleSetForm, others: Called[]): FormErrors {
  const errors: FormErrors = callProblems(f, others, '规则集')
  if (f.kind === 'remote' && !isHTTP(f.url)) errors.url = '请填写 http:// 或 https:// 开头的地址'
  if (f.kind === 'manual' && ruleLines(f.text).length === 0) errors.text = '至少添加一条规则'
  return errors
}

/** Total lines skipped, from grouped reasons. */
export function skippedLines(view: Pick<RuleSetView, 'skipped'>): number {
  return view.skipped.reduce((n, g) => n + g.count, 0)
}

/** Whether a search finds a set: by name, ID, note or address. */
export const findsSet = (set: RuleSet, search: string): boolean =>
  finds(search, set.name, set.key, set.note, set.url)

const IPV4 = /^(\d{1,3})(\.\d{1,3}){3}$/

/**
 * A host or address as a line of a hand-written set: a domain with its
 * subdomains, or a single address. Null for anything else.
 */
export function entryFor(subject: string): string | null {
  const s = subject
    .trim()
    .toLowerCase()
    .replace(/^\[|\]$/g, '')
  if (IPV4.test(s)) return `${s}/32`
  if (s.includes(':') && /^[0-9a-f:.]+$/.test(s)) return `${s}/128`
  const host = s.replace(/^www\./, '').replace(/\.$/, '')
  return /^(?:[\p{L}\p{N}_-]+\.)+[\p{L}\p{N}_-]+$/u.test(host) ? `+.${host}` : null
}
