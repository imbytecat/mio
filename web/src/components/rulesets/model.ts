import { GlobeIcon, ListIcon, type LucideIcon } from 'lucide-react'

import { isHTTP, withInterval } from '@/lib/library'
import type { RuleSet, RuleSetKind, RuleSetSpec, RuleSetView, SkipKind } from '@/lib/types'
import { beginning, finds, NAME_LENGTH } from '@/lib/utils'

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
export interface RuleSetForm {
  name: string
  note: string
  kind: RuleSetKind
  url: string
  /** Seconds; '' for the default. */
  interval: string
  text: string
}

export function formOf(set: RuleSetSpec | null, start: Partial<RuleSetForm> = {}): RuleSetForm {
  return {
    name: set?.name ?? '',
    note: set?.note ?? '',
    kind: set?.kind ?? 'remote',
    url: set?.url ?? '',
    interval: intervalOf(set?.interval),
    text: set?.text ?? '',
    ...start,
  }
}

export function specOf(f: RuleSetForm): RuleSetSpec {
  const spec: RuleSetSpec = { name: f.name.trim(), kind: f.kind }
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

/** What keeps the form from being saved; taken are the names of the library's other sets. */
export function validateForm(f: RuleSetForm, taken: string[]): FormErrors {
  const errors: FormErrors = {}
  const name = f.name.trim()
  if (!name) errors.name = '请填写名称'
  else if (Array.from(name).length > NAME_LENGTH) errors.name = `名称不能超过 ${NAME_LENGTH} 个字符`
  else if (name.includes(',')) errors.name = '名称不能包含英文逗号'
  else if (taken.includes(name)) errors.name = '规则库中已有同名的规则集'
  if (f.kind === 'remote' && !isHTTP(f.url)) errors.url = '请填写 http:// 或 https:// 开头的地址'
  if (f.kind === 'manual' && ruleLines(f.text).length === 0) errors.text = '至少添加一条规则'
  return errors
}

/** Total lines skipped, from grouped reasons. */
export function skippedLines(view: Pick<RuleSetView, 'skipped'>): number {
  return view.skipped.reduce((n, g) => n + g.count, 0)
}

/** An address with the file it ends in, or null for a text that is none. */
export function parseURL(raw: string): { host: string; file: string } | null {
  try {
    const { host, pathname } = new URL(raw.trim())
    return { host, file: decodeURIComponent(pathname.split('/').filter(Boolean).at(-1) ?? '') }
  } catch {
    return null
  }
}

/**
 * A name for a list from the file its address ends in, such as Netflix for
 * …/Netflix.list. One that is taken has room for a number.
 */
export function nameFromURL(raw: string): string {
  const file = (parseURL(raw)?.file ?? '').replace(/\.(list|txt|ya?ml|conf|json|mrs|srs)$/i, '')
  return beginning(file.replaceAll(',', ' ').trim(), 60)
}

/** Whether a search finds a set: by name, note or address. */
export const findsSet = (set: RuleSet, search: string): boolean =>
  finds(search, set.name, set.note, set.url)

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
