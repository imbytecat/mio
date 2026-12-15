import type {
  Behavior,
  RuleSet,
  RuleSetKind,
  RuleSetSpec,
  RuleSetView,
  SkipKind,
} from '@/lib/types'

export const BEHAVIORS: Behavior[] = ['domain', 'ipcidr', 'classical']

export const BEHAVIOR: Record<Behavior, { label: string; hint: string }> = {
  domain: { label: '域名', hint: '只放域名，Mihomo 匹配得最快' },
  ipcidr: { label: 'IP 段', hint: '只放 IP 段，匹配前要先把域名解析成 IP' },
  classical: { label: '完整规则', hint: '什么规则都能放，例如 DOMAIN-KEYWORD、PROCESS-NAME' },
}

export const SKIP_KIND: Record<SkipKind, { label: string; tone: 'warning' | 'outline' }> = {
  misfit: { label: '内容类型不符', tone: 'warning' },
  unsupported: { label: 'Mihomo 不支持', tone: 'warning' },
  invalid: { label: '无法识别', tone: 'warning' },
  ignored: { label: '已忽略', tone: 'outline' },
}

export const KIND: Record<RuleSetKind, string> = { remote: '下载', manual: '手写' }

/** How often Mio downloads a remote list; '' is the default, daily. */
export const INTERVALS = [
  { value: '3600', label: '每小时' },
  { value: '43200', label: '每 12 小时' },
  { value: '', label: '每天' },
  { value: '604800', label: '每周' },
]

export function intervalLabel(interval: number | undefined): string {
  const v = interval && interval !== 86400 ? String(interval) : ''
  return INTERVALS.find((i) => i.value === v)?.label ?? `每 ${v} 秒`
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
    interval: set?.interval && set.interval !== 86400 ? String(set.interval) : '',
    text: set?.text ?? '',
    ...start,
  }
}

/** What a set of the library is, without what the library adds. */
export function specOfSet(set: RuleSet): RuleSetSpec {
  const { name, kind, behavior, note, url, interval, text } = set
  return {
    name,
    kind,
    behavior,
    ...(note ? { note } : {}),
    ...(url ? { url } : {}),
    ...(interval ? { interval } : {}),
    ...(text !== undefined ? { text } : {}),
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
  else if (Array.from(name).length > 64) errors.name = '名称太长，最多 64 个字'
  else if (name.includes(',')) errors.name = '名称里不能有英文逗号，规则会读错'
  else if (taken.includes(name)) errors.name = '规则库里已经有这个名字了'
  if (f.kind === 'remote' && !/^https?:\/\/[^\s/]+\S*$/.test(f.url.trim()))
    errors.url = '请填写 http(s) 开头的地址'
  if (f.kind === 'manual' && ruleLines(f.text).length === 0) errors.text = '至少写一条规则'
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

/** A name for a list from the file its address ends in, such as Netflix for …/Netflix.list. */
export function nameFromURL(raw: string): string {
  try {
    const path = new URL(raw.trim()).pathname.split('/').filter(Boolean)
    const file = decodeURIComponent(path[path.length - 1] ?? '')
    return file
      .replace(/\.(list|txt|ya?ml|conf|json|mrs|srs)$/i, '')
      .replaceAll(',', ' ')
      .trim()
      .slice(0, 64)
  } catch {
    return ''
  }
}

/** Where a remote list comes from, in a few words. */
export function urlLabel(raw: string): string {
  try {
    const u = new URL(raw)
    const file = decodeURIComponent(u.pathname.split('/').filter(Boolean).pop() ?? '')
    return file ? `${u.host} · ${file}` : u.host
  } catch {
    return raw
  }
}

/** Whether a search finds a set: by name, note or address. */
export function findsSet(set: RuleSet, query: string): boolean {
  const q = query.trim().toLowerCase()
  if (!q) return true
  return [set.name, set.note ?? '', set.url ?? ''].some((t) => t.toLowerCase().includes(q))
}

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
