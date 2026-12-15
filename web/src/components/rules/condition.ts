import { joinRule, type RuleParts } from '@/lib/rules'
import { ruleSetName } from '@/lib/rulesets'
import type { RuleSet } from '@/lib/types'
import type { Doc } from '@/lib/yaml'

// What the rules list matches on: a set of the rule library, a category of
// the Geo databases devices download, or, last, everything else (MATCH).

export type Condition =
  | { type: 'RULE-SET'; set: RuleSet }
  | { type: 'GEOSITE'; code: string }
  | { type: 'GEOIP'; code: string }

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
  return c.type === 'GEOIP' || (c.type === 'RULE-SET' && c.set.resolves)
}

/** A key that is the same for the same condition. */
export function conditionKey(c: Condition): string {
  if (c.type === 'RULE-SET') return `RULE-SET:${c.set.id}`
  return c.type === 'GEOSITE' ? `GEOSITE:${c.code.toLowerCase()}` : `GEOIP:${c.code.toUpperCase()}`
}

/** The condition of a rule; null for MATCH, sets the library lacks and other rules. */
export function conditionOf(parts: RuleParts, sets: Map<string, RuleSet>): Condition | null {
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
