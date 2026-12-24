import { joinRule, ruleType, type RuleParts } from '@/lib/rules'
import { ruleSetName } from '@/lib/rulesets'
import type { RuleSet } from '@/lib/types'
import type { Doc } from '@/lib/yaml'

/** What a rule matches on: a set of the rule library, or what the line says itself. */
export type Condition = { type: 'RULE-SET'; set: RuleSet } | WrittenCondition
export type WrittenCondition = { type: string; code: string }

/** A condition typed as it is written in a rule, with or without the outbound of one behind it. */
function written(q: string): WrittenCondition[] {
  const [, name = '', rest = ''] = /^([a-z][\da-z-]*)\s*,\s*(.+)$/i.exec(q) ?? []
  const type = ruleType(name)
  if (!type || type.type === 'MATCH' || type.type === 'RULE-SET') return []
  // Those of others end at the last bracket, and a pattern may hold anything.
  const code =
    type.category === 'logic'
      ? rest.slice(0, rest.lastIndexOf(')') + 1)
      : type.type.endsWith('-REGEX')
        ? rest
        : rest.split(',')[0]!.trim()
  return code ? [{ type: type.type, code }] : []
}

/** Preserve the exact host. A broader suffix is a separate explicit choice. */
export function localConditions(text: string): WrittenCondition[] {
  let q = text.trim()
  if (!q || /[\r\n]/.test(q)) return []
  const typed = written(q)
  if (typed.length > 0) return typed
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

function domainOptions(q: string): WrittenCondition[] {
  const out: WrittenCondition[] = []
  const host = q
    .replace(/^[+*]\./, '')
    .replace(/\.$/, '')
    .toLowerCase()
  if (/^[\p{L}\p{N}_-]+(?:\.[\p{L}\p{N}_-]+)*$/u.test(host)) {
    out.push({ type: 'DOMAIN-SUFFIX', code: host }, { type: 'DOMAIN', code: host })
  }
  out.push({ type: 'DOMAIN-KEYWORD', code: q })
  const process = { type: 'PROCESS-NAME', code: q }
  if (/\.exe$/i.test(q) || q.includes(' ')) out.unshift(process)
  else out.push(process)
  return out
}

/** What to type to find a condition again. */
export function queryFor(c: Condition): string {
  if ('set' in c) return ''
  const plain = c.type.startsWith('GEO') || localConditions(c.code).some((o) => o.type === c.type)
  return plain ? c.code : `${c.type},${c.code}`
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
export const resolves = (c: Condition): boolean =>
  'set' in c ? c.set.resolves : /^(IP-|GEOIP$)/.test(c.type)

/** A key that is the same for the same condition. */
export function conditionKey(c: Condition): string {
  if ('set' in c) return `RULE-SET:${c.set.id}`
  const anyCase = /^(DOMAIN|GEO)/.test(c.type) && !c.type.endsWith('-REGEX')
  return `${c.type}:${anyCase ? c.code.toLowerCase() : c.code}`
}

/** The condition of a rule; null for MATCH, sets the library lacks and what is no rule. */
export function conditionOf(parts: RuleParts, sets: Map<string, RuleSet>): Condition | null {
  if (parts.type === 'RULE-SET') {
    const set = sets.get(parts.payload)
    return set ? { type: 'RULE-SET', set } : null
  }
  if (parts.type === 'MATCH' || !ruleType(parts.type) || !parts.payload) return null
  return { type: parts.type, code: parts.payload }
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
  const payload = 'set' in c ? ruleSetName(d, c.set) : c.code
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
