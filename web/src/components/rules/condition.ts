import { joinRule, ruleCategory, type RuleGroup, type RuleParts } from '@/lib/rules'
import { ruleSetName } from '@/lib/rulesets'
import type { ConvertedRule, ConvertedRules, RuleSet, SkippedRules } from '@/lib/types'
import { finds } from '@/lib/utils'
import type { Doc } from '@/lib/yaml/doc'

/**
 * What a rule matches on: a set of the rule library, or what the line says itself. With `src`,
 * addresses are compared with where a connection comes from.
 */
export type Condition = ({ type: 'RULE-SET'; set: RuleSet } | WrittenCondition) & { src?: true }
type WrittenCondition = { type: string; code: string }

/** One someone typed or pasted, and what else the line said. */
export type TypedCondition = Condition & {
  outbound?: string
  /** What a whole rule has behind its outbound. */
  params?: string[]
  note?: string
  disabled?: true
}

/** Rules that were copied together: those of a group, or ones outside of any. */
export interface CopiedRules {
  group?: Pick<RuleGroup, 'name' | 'note' | 'disabled'>
  rules: TypedCondition[]
}

/** What a text comes to here, and the lines that no rule can be made of. */
export interface Reading {
  parts: CopiedRules[]
  skipped: SkippedRules[]
}

/** What rules can name: outbounds, and sets of the library by the names there are for them. */
export interface Names {
  outbounds: ReadonlySet<string>
  sets: ReadonlyMap<string, RuleSet>
}

/** Reads what the server found in a text by the names there are here. */
export function readingOf({ parts, skipped }: ConvertedRules, { outbounds, sets }: Names): Reading {
  const lost: string[] = []
  const typed = (rule: ConvertedRule): TypedCondition[] => {
    const { type, value, options, outbound, builtin, note, disabled } = rule
    const said = {
      ...(options.includes('src') && { src: true as const }),
      ...(outbound && { outbound: outbounds.has(outbound) ? outbound : builtin || outbound }),
      ...((outbound || options.length > 0) && { params: options }),
      ...(note && { note }),
      ...(disabled && { disabled: true as const }),
    }
    if (type !== 'RULE-SET') return [{ type, code: value, ...said }]
    const set = sets.get(value)
    if (set) return [{ type, set, ...said }]
    lost.push([type, value, ...(outbound ? [outbound] : []), ...options].join(','))
    return []
  }
  const found = parts.map(({ group: name, note, disabled, rules }) => ({
    ...(name && { group: { name, note, disabled } }),
    rules: rules.flatMap(typed),
  }))
  return {
    parts: found.filter(({ rules }) => rules.length > 0),
    skipped: [
      ...(lost.length > 0
        ? [
            {
              kind: 'unsupported' as const,
              reason: '规则集不在规则库中',
              count: lost.length,
              lines: lost,
            },
          ]
        : []),
      ...skipped,
    ],
  }
}

/** The characters of ASCII for the wide ones that input methods for Chinese have in their place. */
const narrow = (text: string): string =>
  text
    .replace(/[！-～]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0xfee0))
    .replaceAll('。', '.')
    .replaceAll('　', ' ')

/** What no name and no app has in it, but lines of configs and lists do. */
const PUNCTUATION = /[,:|^{}]/

/** The first and the last address of a range. */
const RANGE = /^\d+\.[\d.]+-\d+\.[\d.]+$/

/** Whether there are several names or addresses in a text, and nothing else. */
function hasSeveral(text: string): boolean {
  const names = text.split(/[\s;、]+/).filter(Boolean)
  const isName = (s: string) => /^[\p{L}\p{N}*+.:[][\p{L}\p{N}_.:*/\]-]*$/u.test(s)
  return names.length > 1 && names.every((s) => isName(s) && /[.:]/.test(s) && !/\.exe$/i.test(s))
}

/**
 * Whether a text is a line of a config or a list, which the server reads, and neither a name nor an
 * address that is still being typed.
 */
export function isLine(text: string): boolean {
  const q = narrow(text)
  return (
    hasSeveral(q) ||
    RANGE.test(q) ||
    ((/^-\s/.test(q) || PUNCTUATION.test(q)) &&
      guesses(q).length === 0 &&
      !/^[a-f\d:.[\]/]+$/i.test(q))
  )
}

/** What a name or an address may mean to match, the most likely first. */
export function guesses(text: string): WrittenCondition[] {
  let q = narrow(text)
  if (!q || /[\r\n]/.test(q)) return []
  let named = domainOptions
  if (/^https?:\/\//i.test(q)) {
    try {
      q = new URL(q).hostname.replace(/\.$/, '')
    } catch {
      return []
    }
    named = siteOptions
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
      return named(q)
    }
    const bits = v6 ? 128 : 32
    const prefix = Number(cidr[2] ?? bits)
    return prefix > bits ? [] : [{ type: v6 ? 'IP-CIDR6' : 'IP-CIDR', code: host + '/' + prefix }]
  }
  if (/^\d+(?:[-/]\d+)*$/.test(q)) {
    const isPort = (n: string) => Number(n) > 0 && Number(n) <= 65535
    if (q.split(/[-/]/).every(isPort)) return [{ type: 'DST-PORT', code: q }]
  }
  if (/^-\s|\//.test(q) || PUNCTUATION.test(q) || RANGE.test(q)) return []
  return named(q)
}

/** Whether a text is a word, such as the name of a service, and no address, port or file. */
export const isWord = (text: string): boolean => !/[.:/\\]|^[\d-]+$/.test(narrow(text))

/** Under which many countries give out domains, such as bbc.co.uk. */
const UNDER_COUNTRY = /\.(?:ac|com?|edu|gov?|net?|org?)\.[a-z]{2}$/

/** The domain that a site is part of, as far as names tell. */
const mainDomain = (host: string): string =>
  host
    .split('.')
    .slice(UNDER_COUNTRY.test(host) ? -3 : -2)
    .join('.')

/** For the address of a page: the whole site it is on, or its host alone. */
const siteOptions = (host: string): WrittenCondition[] => [
  { type: 'DOMAIN-SUFFIX', code: mainDomain(host) },
  { type: 'DOMAIN', code: host },
]

function domainOptions(q: string): WrittenCondition[] {
  const domains: WrittenCondition[] = []
  const host = q
    .replace(/^[+*]\./, '')
    .replace(/\.$/, '')
    .toLowerCase()
  // No top-level domain is a number.
  if (/^[\p{L}\p{N}_-]+(?:\.[\p{L}\p{N}_-]+)*$/u.test(host) && !/(?:^|\.)\d+$/.test(host)) {
    domains.push({ type: 'DOMAIN-SUFFIX', code: host }, { type: 'DOMAIN', code: host })
  }
  const keyword = { type: 'DOMAIN-KEYWORD', code: q }
  const process = { type: 'PROCESS-NAME', code: q }
  if (/\.exe$/i.test(q) || q.includes(' ')) return [process, ...domains, keyword]
  // Hardly any domain is a single word.
  return isWord(q) ? [keyword, process, ...domains] : [...domains, keyword, process]
}

/** What to type to find a condition again. */
export function queryFor(c: Condition): string {
  if (c.src) return `${c.type},${'set' in c ? c.set.name : c.code},src`
  if ('set' in c) return ''
  const plain = c.type.startsWith('GEO') || guesses(c.code).some((o) => o.type === c.type)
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

const GEOIP_HINTS: Record<string, string> = {
  CN: '中国大陆的 IP',
  LAN: '局域网和保留地址',
  PRIVATE: '局域网和保留地址',
}

/** Services whose addresses the GeoIP database has as well. */
const GEOIP_SERVICES = [
  'cloudflare',
  'cloudfront',
  'facebook',
  'fastly',
  'google',
  'netflix',
  'telegram',
  'tor',
  'twitter',
]

const regionNames = new Intl.DisplayNames('zh-CN', {
  type: 'region',
  style: 'short',
  fallback: 'none',
})

/** What a category of the Geo databases holds, where that is known. */
export function geoHint(type: string, code: string): string | undefined {
  if (type === 'GEOSITE') return GEOSITE_HINTS[code.toLowerCase()]
  if (type !== 'GEOIP') return undefined
  const upper = code.toUpperCase()
  const region = /^[A-Z]{2}$/.test(upper) && regionNames.of(upper)
  return (
    GEOIP_HINTS[upper] ??
    (region
      ? `${region}的 IP`
      : GEOIP_SERVICES.includes(code.toLowerCase())
        ? '该服务的 IP'
        : undefined)
  )
}

/** The categories of the GeoIP database a search finds, by code or name; `regions` are the codes to look in. */
export function findIPs(search: string, regions: string[]): string[] {
  const common = ['CN', 'LAN']
  if (!search) return common
  const typed = search.toUpperCase()
  const codes = new Set([
    ...(geoHint('GEOIP', typed) && typed.length === 2 ? [typed] : []),
    ...common,
    ...regions,
    ...GEOIP_SERVICES,
  ])
  return [...codes].filter((code) => finds(search, code, geoHint('GEOIP', code)))
}

/** Whether matching needs the IP address of a domain, which takes a DNS query. */
export const resolves = (c: Condition): boolean =>
  !c.src && ('set' in c ? c.set.resolves : /^(IP-|GEOIP$)/.test(c.type))

/** A key that is the same for the same condition. */
export function conditionKey(c: Condition): string {
  const anyCase = /^(DOMAIN|GEO)/.test(c.type) && !c.type.endsWith('-REGEX')
  const what = 'set' in c ? c.set.id : anyCase ? c.code.toLowerCase() : c.code
  return `${c.type}:${what}${c.src ? ',src' : ''}`
}

/**
 * The condition of a rule; null for MATCH, for SUB-RULE, which is edited as YAML, for sets the
 * library lacks and what is no rule.
 */
export function conditionOf(parts: RuleParts, sets: Map<string, RuleSet>): Condition | null {
  const { type, payload, params } = parts
  const src = params.includes('src') && { src: true as const }
  if (type === 'RULE-SET') {
    const set = sets.get(payload)
    return set ? { type, set, ...src } : null
  }
  if (type === 'MATCH' || type === 'SUB-RULE' || !ruleCategory(type) || !payload) return null
  return { type, code: payload, ...src }
}

export const hasNoResolve = (parts: { params: string[] }) => parts.params.includes('no-resolve')

/** A rule with a condition, adding the rule-provider that a set of the library needs. */
const withCondition = (d: Doc, c: Condition, outbound: string, params: string[]) =>
  joinRule({ type: c.type, payload: 'set' in c ? ruleSetName(d, c.set) : c.code, outbound, params })

/** The rule for a condition, with the parameters it had in their order. */
export function ruleFor(
  d: Doc,
  c: Condition,
  outbound: string,
  noResolve: boolean,
  params: string[] = [],
): string {
  const has: Record<string, boolean> = { 'no-resolve': noResolve, src: !!c.src }
  const kept = params.filter((p) => has[p])
  const added = Object.keys(has).filter((p) => has[p] && !kept.includes(p))
  return withCondition(d, c, outbound, [...kept, ...added])
}

/** What a new rule written at the top of the list looks like. */
export function newRule(d: Doc, c: TypedCondition, outbound: string): string {
  // Someone who writes a whole rule knows. On top, a set of IP ranges would resolve every domain
  // before any other rule looks.
  if (c.params) return withCondition(d, c, outbound, c.params)
  return ruleFor(d, c, outbound, resolves(c))
}
