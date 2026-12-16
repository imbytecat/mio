import { joinRule, type RuleParts } from '@/lib/rules'
import { ruleSetName } from '@/lib/rulesets'
import type { RuleSet } from '@/lib/types'
import type { Doc } from '@/lib/yaml'

const LOCAL = [
  'DOMAIN',
  'DOMAIN-SUFFIX',
  'DOMAIN-KEYWORD',
  'IP-CIDR',
  'IP-CIDR6',
  'PROCESS-NAME',
  'PROCESS-PATH',
  'DST-PORT',
] as const
type LocalType = (typeof LOCAL)[number]
export type LocalCondition = { type: LocalType; code: string }
export type Condition =
  | { type: 'RULE-SET'; set: RuleSet }
  | { type: 'GEOSITE'; code: string }
  | { type: 'GEOIP'; code: string }
  | LocalCondition

function local(type: string): type is LocalType {
  return LOCAL.some((t) => t === type)
}

/** Preserve the exact host. A broader suffix is a separate explicit choice. */
export function localConditions(text: string): LocalCondition[] {
  let q = text.trim()
  if (!q || /[\r\n]/.test(q)) return []
  if (/^https?:\/\//i.test(q)) {
    try {
      q = new URL(q).hostname
    } catch {
      return []
    }
  }
  if (q.includes(',')) return []
  if (q.startsWith('/') || /^[a-z]:\\/i.test(q)) return [{ type: 'PROCESS-PATH', code: q }]
  const cidr = /^(\[?[a-f\d:.]+\]?)(?:\/(\d+))?$/i.exec(q)
  if (cidr && /[.:]/.test(q)) {
    const host = cidr[1]!.replace(/^\[|\]$/g, '')
    const v6 = host.includes(':')
    if (v6) {
      try {
        new URL('http://[' + host + ']/')
      } catch {
        return []
      }
    } else if (
      !/^\d{1,3}(\.\d{1,3}){3}$/.test(host) ||
      host.split('.').some((x) => Number(x) > 255 || /^0\d/.test(x))
    ) {
      if (/^[\d./]+$/.test(q)) return []
      return domainOptions(q)
    }
    const bits = v6 ? 128 : 32
    const prefix = Number(cidr[2] ?? bits)
    return prefix > bits ? [] : [{ type: v6 ? 'IP-CIDR6' : 'IP-CIDR', code: host + '/' + prefix }]
  }
  if (/^\d+$/.test(q) && Number(q) > 0 && Number(q) <= 65535) return [{ type: 'DST-PORT', code: q }]
  if (/[/:]/.test(q)) return []
  return domainOptions(q)
}

function domainOptions(q: string): LocalCondition[] {
  const out: LocalCondition[] = []
  const host = q
    .replace(/^[+*]\./, '')
    .replace(/\.$/, '')
    .toLowerCase()
  if (/^[\p{L}\p{N}_-]+(?:\.[\p{L}\p{N}_-]+)*$/u.test(host)) {
    out.push({ type: 'DOMAIN-SUFFIX', code: host }, { type: 'DOMAIN', code: host })
  }
  out.push({ type: 'DOMAIN-KEYWORD', code: q })
  const process: LocalCondition = { type: 'PROCESS-NAME', code: q }
  if (/\.exe$/i.test(q) || q.includes(' ')) out.unshift(process)
  else out.push(process)
  return out
}

/** Categories most configs use, with what they hold. */
export const GEOSITE_HINTS: Record<string, string> = {
  cn: '中国大陆的网站',
  'geolocation-!cn': '中国大陆以外的网站',
  'geolocation-cn': '中国大陆的网站',
  gfw: '在中国大陆被屏蔽的网站',
  'category-ads-all': '广告和跟踪',
  private: '局域网和保留域名',
}

export const GEOIP_HINTS: Record<string, string> = {
  CN: '中国大陆的 IP',
  LAN: '局域网和保留地址',
}

export function geoHint(type: string, code: string): string | undefined {
  if (type === 'GEOSITE') return GEOSITE_HINTS[code.toLowerCase()]
  if (type === 'GEOIP') return GEOIP_HINTS[code.toUpperCase()]
  return undefined
}

/** Whether matching needs the IP address of a domain, which takes a DNS query. */
export function resolves(c: Condition): boolean {
  return (
    c.type === 'IP-CIDR' ||
    c.type === 'IP-CIDR6' ||
    c.type === 'GEOIP' ||
    (c.type === 'RULE-SET' && c.set.resolves)
  )
}

/** A key that is the same for the same condition. */
export function conditionKey(c: Condition): string {
  if (c.type === 'RULE-SET') return `RULE-SET:${c.set.id}`
  if (local(c.type))
    return c.type + ':' + (c.type.startsWith('DOMAIN') ? c.code.toLowerCase() : c.code)
  return c.type === 'GEOSITE' ? `GEOSITE:${c.code.toLowerCase()}` : `GEOIP:${c.code.toUpperCase()}`
}

/** The condition of a rule; null for MATCH, sets the library lacks and other rules. */
export function conditionOf(parts: RuleParts, sets: Map<string, RuleSet>): Condition | null {
  if (local(parts.type) && parts.payload) return { type: parts.type, code: parts.payload }
  switch (parts.type) {
    case 'RULE-SET': {
      const set = sets.get(parts.payload)
      return set ? { type: 'RULE-SET', set } : null
    }
    case 'GEOSITE':
    case 'GEOIP':
      return parts.payload ? { type: parts.type, code: parts.payload } : null
  }
  return null
}

export const hasNoResolve = (parts: RuleParts) =>
  parts.params.some((p) => p.toLowerCase() === 'no-resolve')

/**
 * The rule for a condition, adding the rule-provider a set of the library
 * needs. Parameters other than no-resolve stay as they were.
 */
export function ruleFor(
  d: Doc,
  c: Condition,
  target: string,
  noResolve: boolean,
  params: string[] = [],
): string {
  const payload = c.type === 'RULE-SET' ? ruleSetName(d, c.set) : c.code
  const rest = params.filter((p) => p.toLowerCase() !== 'no-resolve')
  return joinRule({
    type: c.type,
    payload,
    target,
    params: noResolve && resolves(c) ? ['no-resolve', ...rest] : rest,
  })
}

/** What a new rule written at the top of the list looks like. */
export function newRule(d: Doc, c: Condition, target: string): string {
  // On top, a set of IP ranges would resolve every domain before any other rule looks.
  return ruleFor(d, c, target, true)
}
