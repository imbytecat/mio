// What a proxy group offers on the device, computed in the browser so a
// filter can be previewed while it is typed. Mirrors internal/profile/groups.go,
// which mirrors Mihomo's adapter/outboundgroup.

import { isSeq } from 'yaml'

import type { Inspection } from '@/lib/types'
import { BUILTINS, keyedItems, namedItems, str, type Doc } from '@/lib/yaml'

/** Config types and the adapter names a group's exclude-type is compared with. */
const ADAPTER_TYPES: Record<string, string> = {
  ss: 'Shadowsocks',
  ssr: 'ShadowsocksR',
  socks5: 'Socks5',
  http: 'Http',
  vmess: 'Vmess',
  vless: 'Vless',
  snell: 'Snell',
  trojan: 'Trojan',
  hysteria: 'Hysteria',
  hysteria2: 'Hysteria2',
  wireguard: 'WireGuard',
  tuic: 'Tuic',
  shadowquic: 'ShadowQuic',
  'gost-relay': 'GostRelay',
  direct: 'Direct',
  dns: 'Dns',
  reject: 'Reject',
  rematch: 'Rematch',
  ssh: 'Ssh',
  mieru: 'Mieru',
  anytls: 'AnyTLS',
  sudoku: 'Sudoku',
  masque: 'Masque',
  trusttunnel: 'TrustTunnel',
  openvpn: 'OpenVPN',
  tailscale: 'Tailscale',
  zerotier: 'ZeroTier',
  easytier: 'EasyTier',
  select: 'Selector',
  'url-test': 'URLTest',
  fallback: 'Fallback',
  'load-balance': 'LoadBalance',
  'reject-drop': 'RejectDrop',
  pass: 'Pass',
  compatible: 'Compatible',
}

export interface MemberSpec {
  name: string
  proxies: string[]
  use: string[]
  includeAll: boolean
  includeAllProxies: boolean
  includeAllProviders: boolean
  filter: string
  excludeFilter: string
  excludeType: string
  emptyFallback: string
}

export interface Pool {
  /** Config type of every outbound and provider node, by name. */
  types: Map<string, string>
  /** Names in `proxies`, sorted as Mihomo sorts them. */
  allProxies: string[]
  /** proxy-provider names, sorted. */
  allProviders: string[]
  /** Node names, as devices see them, of providers whose content is known. */
  providerNodes: Map<string, string[]>
  /** The name in its provider of a node devices see under another, which filters match. */
  original: Map<string, string>
  /** Whether a node connects through a group, see loops. */
  loops: (group: string, node: string) => boolean
}

export interface Members {
  members: string[]
  /** Providers whose nodes are not known yet. */
  pending: string[]
  /** Nodes of providers left out because they connect through the group. */
  through?: string[]
}

/** Go sorts strings by bytes, which for UTF-8 is code point order. */
export function byCodePoint(a: string, b: string): number {
  // Equal code points take equal UTF-16 units, so one index serves both.
  for (let i = 0; i < a.length && i < b.length;) {
    const x = a.codePointAt(i)!
    const y = b.codePointAt(i)!
    if (x !== y) return x - y
    i += x > 0xffff ? 2 : 1
  }
  return a.length - b.length
}

/**
 * Mihomo compiles filters with regexp2 (.NET syntax). JavaScript understands
 * the common subset; a leading inline flag group such as (?i) becomes a flag.
 */
export function toRegExp(source: string): RegExp {
  const m = /^\(\?([imsn]+)\)/.exec(source)
  let flags = ''
  let body = source
  if (m) {
    body = source.slice(m[0].length)
    for (const f of m[1]!) {
      if (f === 'i' || f === 'm' || f === 's') flags += f
    }
  }
  return new RegExp(body, flags)
}

type Compiled = { ok: true; list: RegExp[] | null } | { ok: false; error: string }

/** Several expressions separated by a backtick, as filter and exclude-filter take them. */
function compileList(pattern: string): Compiled {
  if (!pattern) return { ok: true, list: null }
  const list: RegExp[] = []
  for (const part of pattern.split('`')) {
    try {
      list.push(toRegExp(part))
    } catch {
      return { ok: false, error: `正则表达式「${part}」在浏览器里无法预览` }
    }
  }
  return { ok: true, list }
}

const test = (re: RegExp, s: string) => {
  re.lastIndex = 0
  return re.test(s)
}

/** The adapter name Mihomo reports for a config type, e.g. ss → Shadowsocks. */
export function adapterName(kind: string): string {
  return ADAPTER_TYPES[kind.toLowerCase()] ?? kind
}

function excludedType(kind: string | undefined, excluded: string[]): boolean {
  const name = kind === undefined ? '' : adapterName(kind)
  return name !== '' && excluded.some((t) => t.toLowerCase() === name.toLowerCase())
}

/** The members of one group, or an error when a filter cannot be compiled here. */
export function members(g: MemberSpec, pool: Pool): Members | { error: string } {
  const filter = compileList(g.filter)
  if (!filter.ok) return { error: filter.error }
  const exclude = compileList(g.excludeFilter)
  if (!exclude.ok) return { error: exclude.error }
  const filters = filter.list
  const excludes = exclude.list ?? []
  const fallback = g.emptyFallback || 'COMPATIBLE'
  const pending: string[] = []
  const through: string[] = []
  const nameOf = (m: string) => pool.original.get(m) ?? m
  // Nodes that connect through the group stay out of it.
  const take = (n: string) => {
    if (!pool.loops(g.name, n)) return true
    if (!through.includes(n)) through.push(n)
    return false
  }

  const listed = [...g.proxies]
  const use = g.includeAll || g.includeAllProviders ? pool.allProviders : g.use
  if (g.includeAll || g.includeAllProxies) {
    if (filters) {
      for (const p of pool.allProxies) {
        for (const re of filters) if (test(re, p)) listed.push(p)
      }
    } else {
      listed.push(...pool.allProxies)
    }
    if (listed.length === 0 && use.length === 0) listed.push(fallback)
  }

  // Explicit proxies form a provider of their own that the filter skips.
  let all = [...listed]
  let providers = 0
  for (const name of use) {
    const nodes = pool.providerNodes.get(name)
    if (!nodes) {
      pending.push(name)
      continue
    }
    providers++
    if (!filters) {
      all.push(...nodes.filter(take))
      continue
    }
    const seen = new Set<string>()
    for (const re of filters) {
      for (const n of nodes) {
        if (!seen.has(n) && test(re, nameOf(n))) {
          seen.add(n)
          if (take(n)) all.push(n)
        }
      }
    }
  }
  // With several providers and filters, Mihomo orders the whole list by filter.
  if (listed.length > 0) providers++
  if (filters && providers > 1 && filters.length > 1) {
    const seen = new Set<string>()
    const ordered: string[] = []
    for (const re of filters) {
      for (const m of all) {
        if (!seen.has(m) && test(re, nameOf(m))) {
          seen.add(m)
          ordered.push(m)
        }
      }
    }
    for (const m of all) {
      if (!seen.has(m)) {
        seen.add(m)
        ordered.push(m)
      }
    }
    all = ordered
  }

  const excludeTypes = g.excludeType ? g.excludeType.split('|') : []
  const seen = new Set<string>()
  const out: string[] = []
  for (const m of all) {
    if (
      seen.has(m) ||
      excludes.some((re) => test(re, nameOf(m))) ||
      excludedType(pool.types.get(m), excludeTypes)
    )
      continue
    seen.add(m)
    out.push(m)
  }
  if (out.length === 0 && pending.length === 0) out.push(fallback)
  return { members: out, pending, ...(through.length > 0 ? { through } : {}) }
}

/**
 * Whether a node connects through a group: its dialer, or the dialer of the
 * node it connects through and so on, is a group that can pick the group,
 * itself or through groups it lists. Mirrors loops in groups.go.
 */
function loopsOf(
  lists: Map<string, string[]>,
  dialer: Map<string, string>,
): (group: string, node: string) => boolean {
  const reach = new Map<string, Set<string>>()
  const picks = (from: string) => {
    let r = reach.get(from)
    if (r) return r
    r = new Set([from])
    const queue = [from]
    for (let at = queue.shift(); at !== undefined; at = queue.shift()) {
      for (const next of lists.get(at) ?? []) {
        if (!r.has(next)) {
          r.add(next)
          queue.push(next)
        }
      }
    }
    reach.set(from, r)
    return r
  }
  return (group, node) => {
    const seen = new Set([node])
    for (let d = dialer.get(node) ?? ''; d !== '' && !seen.has(d); d = dialer.get(d) ?? '') {
      if (lists.has(d)) return picks(d).has(group)
      seen.add(d)
    }
    return false
  }
}

const KNOWN = new Set(['ok', 'stale', 'local'])

/** Everything groups can draw members from: the draft plus downloaded subscriptions. */
export function poolOf(doc: Doc, inspection: Inspection | null): Pool {
  const types = new Map<string, string>()
  for (const b of BUILTINS) types.set(b, b.toLowerCase())
  const proxies = namedItems(doc, 'proxies')
  for (const p of proxies) types.set(p.name, str(p.node.get('type')))
  const groups = namedItems(doc, 'proxy-groups')
  const lists = new Map<string, string[]>()
  for (const g of groups) {
    types.set(g.name, str(g.node.get('type')))
    lists.set(g.name, [])
  }
  for (const g of groups) {
    const list = g.node.get('proxies', true)
    if (!isSeq(list)) continue
    for (const item of list.items) {
      const m = str(item)
      if (m !== g.name && lists.has(m)) lists.get(g.name)!.push(m)
    }
  }
  const keyed = keyedItems(doc, 'proxy-providers')
  const providers = keyed.map((p) => p.name)
  const providerNodes = new Map<string, string[]>()
  const original = new Map<string, string>()
  const dialer = new Map<string, string>()
  for (const { name, node } of keyed) {
    if (!KNOWN.has(inspection?.providers[name]?.status ?? '')) continue
    const nodes = (inspection?.nodes ?? []).filter((n) => n.source === name)
    const via = str(node.get('dialer-proxy'))
    for (const n of nodes) {
      types.set(n.name, n.type)
      if (n.original !== undefined) original.set(n.name, n.original)
      const d = via || n.dialer
      if (d) dialer.set(n.name, d)
    }
    providerNodes.set(
      name,
      nodes.map((n) => n.name),
    )
  }
  return {
    types,
    allProxies: proxies.map((p) => p.name).sort(byCodePoint),
    allProviders: [...providers].sort(byCodePoint),
    providerNodes,
    original,
    loops: loopsOf(lists, dialer),
  }
}
