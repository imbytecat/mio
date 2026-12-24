import { isHTTP, withInterval } from '@/lib/library'
import type {
  Behavior,
  RuleSet,
  RuleSetKind,
  RuleSetSpec,
  RuleSetView,
  SkipKind,
} from '@/lib/types'
import { finds } from '@/lib/utils'

export const BEHAVIORS: Behavior[] = ['domain', 'ipcidr', 'classical']

export const BEHAVIOR: Record<Behavior, { label: string; hint: string }> = {
  domain: { label: '域名', hint: '按域名或域名后缀匹配' },
  ipcidr: { label: 'IP 段', hint: '按 IP 地址和网段匹配' },
  classical: { label: '完整规则', hint: '支持多种匹配条件，例如 DOMAIN-KEYWORD、PROCESS-NAME' },
}

export const SKIP_KIND: Record<SkipKind, { label: string; tone: 'warning' | 'outline' }> = {
  misfit: { label: '内容类型不符', tone: 'warning' },
  unsupported: { label: '无法转换', tone: 'warning' },
  invalid: { label: '无法识别', tone: 'warning' },
  ignored: { label: '已忽略', tone: 'outline' },
}

export const KIND: Record<RuleSetKind, string> = { remote: '远程规则集', manual: '自定义规则集' }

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
  behavior: Behavior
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
    behavior: set?.behavior ?? 'domain',
    url: set?.url ?? '',
    interval: intervalOf(set?.interval),
    text: set?.text ?? '',
    ...start,
  }
}

export function specOf(f: RuleSetForm): RuleSetSpec {
  const spec: RuleSetSpec = { name: f.name.trim(), kind: f.kind, behavior: f.behavior }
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
  else if (Array.from(name).length > 64) errors.name = '名称不能超过 64 个字符'
  else if (name.includes(',')) errors.name = '名称不能包含英文逗号'
  else if (taken.includes(name)) errors.name = '规则库中已存在同名规则集'
  if (f.kind === 'remote' && !isHTTP(f.url)) errors.url = '请输入有效的 HTTP 或 HTTPS 地址'
  if (f.kind === 'manual' && ruleLines(f.text).length === 0) errors.text = '请至少添加一条规则'
  return errors
}

/**
 * The behavior that uses more lines than the current one, with how many
 * more; null when the current one is as good.
 */
export function betterBehavior(
  view: Pick<RuleSetView, 'fit' | 'keeps'>,
  current: Behavior,
): { behavior: Behavior; gain: number } | null {
  const fit = view.fit
  if (!fit || fit === current) return null
  const gain = (view.keeps[fit] ?? 0) - (view.keeps[current] ?? 0)
  return gain > 0 ? { behavior: fit, gain } : null
}

/** Total lines skipped, from grouped reasons. */
export function skippedLines(view: Pick<RuleSetView, 'skipped'>): number {
  return view.skipped.reduce((n, g) => n + g.count, 0)
}

/** An address with the file it ends in, or null for a text that is none. */
function parseURL(raw: string): { host: string; file: string } | null {
  try {
    const { host, pathname } = new URL(raw.trim())
    return { host, file: decodeURIComponent(pathname.split('/').filter(Boolean).at(-1) ?? '') }
  } catch {
    return null
  }
}

/** A name for a list from the file its address ends in, such as Netflix for …/Netflix.list. */
export const nameFromURL = (raw: string): string =>
  (parseURL(raw)?.file ?? '')
    .replace(/\.(list|txt|ya?ml|conf|json|mrs|srs)$/i, '')
    .replaceAll(',', ' ')
    .trim()
    .slice(0, 64)

/** Where a remote list comes from, in a few words. */
export function urlLabel(raw: string): string {
  const url = parseURL(raw)
  if (!url) return raw
  return url.file ? `${url.host} · ${url.file}` : url.host
}

/** Whether a search finds a set: by name, note or address. */
export const findsSet = (set: RuleSet, search: string): boolean =>
  finds(search, set.name, set.note, set.url)

const IPV4 = /^(\d{1,3})(\.\d{1,3}){3}$/

/**
 * A host or address as a line of a hand-written set: a domain with its
 * subdomains, or a single address. Null for anything else.
 */
export function entryFor(subject: string): { behavior: 'domain' | 'ipcidr'; entry: string } | null {
  const s = subject
    .trim()
    .toLowerCase()
    .replace(/^\[|\]$/g, '')
  if (IPV4.test(s)) return { behavior: 'ipcidr', entry: `${s}/32` }
  if (s.includes(':') && /^[0-9a-f:.]+$/.test(s)) return { behavior: 'ipcidr', entry: `${s}/128` }
  const host = s.replace(/^www\./, '').replace(/\.$/, '')
  if (/^(?:[\p{L}\p{N}_-]+\.)+[\p{L}\p{N}_-]+$/u.test(host))
    return { behavior: 'domain', entry: `+.${host}` }
  return null
}
