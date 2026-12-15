import { Document, isMap, isSeq, parseDocument, type YAMLMap } from 'yaml'

import type { Usage } from '@/lib/types'
import { bool, formatOptions, namedItems, str, strList, type Doc, type Named } from '@/lib/yaml'

// Proxy types Mihomo v1.19 parses (adapter/parser.go), with display names.
const TYPE_LABEL: Record<string, string> = {
  ss: 'Shadowsocks',
  ssr: 'ShadowsocksR',
  socks5: 'SOCKS5',
  http: 'HTTP',
  vmess: 'VMess',
  vless: 'VLESS',
  snell: 'Snell',
  trojan: 'Trojan',
  hysteria: 'Hysteria',
  hysteria2: 'Hysteria2',
  wireguard: 'WireGuard',
  tuic: 'TUIC',
  shadowquic: 'ShadowQUIC',
  'gost-relay': 'GOST Relay',
  direct: 'Direct',
  dns: 'DNS',
  reject: 'Reject',
  rematch: 'Rematch',
  ssh: 'SSH',
  mieru: 'Mieru',
  anytls: 'AnyTLS',
  sudoku: 'Sudoku',
  masque: 'MASQUE',
  trusttunnel: 'TrustTunnel',
  openvpn: 'OpenVPN',
  tailscale: 'Tailscale',
  zerotier: 'ZeroTier',
  easytier: 'EasyTier',
}

export function typeLabel(type: string): string {
  return TYPE_LABEL[type.toLowerCase()] ?? type
}

// Types that do not dial a server of their own (WireGuard may set it per peer).
const NO_SERVER = new Set([
  'direct',
  'dns',
  'reject',
  'rematch',
  'tailscale',
  'zerotier',
  'easytier',
  'wireguard',
])

/** Checks the YAML of one proxy as typed in the editor. */
export function checkProxyYAML(
  text: string,
): { node: YAMLMap; name: string } | { error: string; line?: number } {
  const doc = parseDocument(text)
  const first = doc.errors[0]
  if (first) {
    const line = first.linePos?.[0].line
    return {
      error: `YAML 格式有误：${first.message.split('\n')[0]}`,
      ...(line === undefined ? {} : { line }),
    }
  }
  if (!isMap(doc.contents)) return { error: '需要是一组键值，例如 name: 香港' }
  const node = doc.contents as YAMLMap
  const name = str(node.get('name')).trim()
  if (!name) return { error: '缺少 name' }
  const type = str(node.get('type')).trim().toLowerCase()
  if (!type) return { error: '缺少 type' }
  if (!(type in TYPE_LABEL)) return { error: `Mihomo 不认识类型「${type}」` }
  if (!NO_SERVER.has(type)) {
    if (!str(node.get('server')).trim()) return { error: '缺少 server' }
    const port = Number(str(node.get('port')))
    if (!Number.isInteger(port) || port < 1 || port > 65535)
      return { error: 'port 需要是 1 到 65535 之间的端口号' }
  }
  return { node, name }
}

const SECOND_LEVEL = new Set(['com', 'net', 'org', 'co', 'edu', 'gov', 'ac'])
const PREFIXES = new Set([
  'www',
  'sub',
  'subs',
  'api',
  'rss',
  'link',
  'dy',
  'subscribe',
  'proxy',
  'cdn',
  's',
])

/** A short provider name from a subscription URL: the site's own label. */
export function nameFromURL(raw: string): string {
  let host = ''
  try {
    host = new URL(raw.trim()).hostname.toLowerCase()
  } catch {
    return ''
  }
  if (!host || /^[\d.]+$/.test(host) || host.includes(':') || host.startsWith('[')) return '订阅'
  const labels = host.split('.').filter(Boolean)
  if (labels.length === 1) return labels[0]!
  const parts = labels.slice(0, -1)
  while (parts.length > 1 && SECOND_LEVEL.has(parts[parts.length - 1]!)) parts.pop()
  const own = parts.filter((p) => !PREFIXES.has(p))
  return own[own.length - 1] ?? parts[parts.length - 1] ?? '订阅'
}

/** Mihomo's `header` (a map of value lists) as "Name: value" lines. */
export function formatHeaders(value: unknown): string {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return ''
  const lines: string[] = []
  for (const [key, v] of Object.entries(value as Record<string, unknown>)) {
    const list = Array.isArray(v) ? v : [v]
    for (const item of list) {
      if (typeof item === 'string' || typeof item === 'number' || typeof item === 'boolean') {
        lines.push(`${key}: ${String(item)}`)
      }
    }
  }
  return lines.join('\n')
}

export function parseHeaders(
  text: string,
): { headers: Record<string, string[]> } | { error: string } {
  const headers: Record<string, string[]> = {}
  for (const raw of text.split('\n')) {
    const line = raw.trim()
    if (!line) continue
    const i = line.indexOf(':')
    if (i <= 0) return { error: `「${line}」需要写成「名称: 值」` }
    const key = line.slice(0, i).trim()
    const value = line.slice(i + 1).trim()
    if (!/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(key))
      return { error: `「${key}」不是有效的请求头名称` }
    ;(headers[key] ??= []).push(value)
  }
  return { headers }
}

export interface UsageView {
  used: number
  total: number
  /** used / total, or null when the subscription reports no total. */
  ratio: number | null
  /** Unix seconds, 0 when unknown. */
  expire: number
  /** Whole days until expiry, negative once expired, null when unknown. */
  daysLeft: number | null
}

export function usageView(u: Usage | undefined, now = Date.now()): UsageView | null {
  if (!u) return null
  const used = Math.max(0, u.upload) + Math.max(0, u.download)
  const total = Math.max(0, u.total)
  if (total === 0 && used === 0 && !u.expire) return null
  return {
    used,
    total,
    ratio: total > 0 ? used / total : null,
    expire: u.expire > 0 ? u.expire : 0,
    daysLeft: u.expire > 0 ? Math.ceil((u.expire * 1000 - now) / 86_400_000) : null,
  }
}

export interface GroupInfo {
  name: string
  type: string
  /** Members listed in `proxies`. */
  proxies: string[]
  /** Providers listed in `use`. */
  use: string[]
  /** Takes in every provider by itself (include-all / include-all-providers). */
  allProviders: boolean
  /** Takes in every entry of `proxies` (include-all / include-all-proxies). */
  allProxies: boolean
}

export function groupInfos(doc: Doc): GroupInfo[] {
  return namedItems(doc, 'proxy-groups').map((g) => {
    const all = bool(g.node.get('include-all'))
    return {
      name: g.name,
      type: str(g.node.get('type')),
      proxies: strList(g.node.get('proxies', true)),
      use: strList(g.node.get('use', true)),
      allProviders: all || bool(g.node.get('include-all-providers')),
      allProxies: all || bool(g.node.get('include-all-proxies')),
    }
  })
}

/**
 * Groups a new subscription should join: the ones that already use other
 * subscriptions, otherwise the first select group.
 */
export function defaultProviderGroups(groups: GroupInfo[]): string[] {
  const users = groups.filter((g) => !g.allProviders && g.use.length > 0).map((g) => g.name)
  if (users.length > 0) return users
  const first = groups.find((g) => g.type === 'select' && !g.allProviders)
  return first ? [first.name] : []
}

/** Groups new manual nodes should join: those holding other manual nodes, else the first select group. */
export function defaultNodeGroups(groups: GroupInfo[], manual: string[]): string[] {
  const names = new Set(manual)
  const holders = groups
    .filter((g) => !g.allProxies && g.proxies.some((p) => names.has(p)))
    .map((g) => g.name)
  if (holders.length > 0) return holders
  const first = groups.find((g) => g.type === 'select' && !g.allProxies)
  return first ? [first.name] : []
}

/** Adds or removes a name in a list key (`use`, `proxies`) of a group, keeping its style. */
export function setListMember(
  doc: Doc,
  group: YAMLMap,
  key: 'use' | 'proxies',
  name: string,
  on: boolean,
) {
  const list = group.get(key, true)
  const has = isSeq(list) && list.items.some((i) => str(i) === name)
  if (on && !has) {
    if (isSeq(list)) {
      list.items.push(doc.createNode(name))
      return
    }
    const sibling = group.get(key === 'use' ? 'proxies' : 'use', true)
    const flow = isSeq(sibling) ? sibling.flow : group.flow
    group.set(key, doc.createNode([name], { flow: Boolean(flow) }))
  } else if (!on && has && isSeq(list)) {
    list.items = list.items.filter((i) => str(i) !== name)
    if (list.items.length === 0) group.delete(key)
  }
}

/** Scrolls an element into view and plays the highlight animation. */
export function reveal(selector: string) {
  const el = document.querySelector<HTMLElement>(selector)
  if (!el) return
  el.scrollIntoView({ block: 'center', behavior: 'smooth' })
  el.classList.remove('flash')
  // Restart the animation when it is still running: force a reflow.
  el.getBoundingClientRect()
  el.classList.add('flash')
  setTimeout(() => el.classList.remove('flash'), 1900)
}

/** "host:port", with brackets around IPv6 hosts. */
export function address(server: string | undefined, port: number | string | undefined): string {
  if (!server) return ''
  const host = server.includes(':') && !server.startsWith('[') ? `[${server}]` : server
  return port === undefined || port === '' ? host : `${host}:${port}`
}

/** One entry of the top-level `proxies` list, as the page shows it. */
export interface ProxyEntry {
  index: number
  name: string
  type: string
  server: string
  port: string
  udp: boolean
  dialer: string
  node: YAMLMap
}

export function readProxy(item: Named): ProxyEntry {
  const n = item.node
  return {
    index: item.index,
    name: item.name,
    type: str(n.get('type')),
    server: str(n.get('server')),
    port: str(n.get('port')),
    udp: bool(n.get('udp')),
    dialer: str(n.get('dialer-proxy')),
    node: n,
  }
}

/** One list item as a block YAML document, for editing on its own. */
export function itemText(node: YAMLMap, original: string): string {
  const copy = node.clone() as YAMLMap
  copy.flow = false
  // The comment above an item usually belongs to the list, not the item.
  delete copy.commentBefore
  delete copy.spaceBefore
  return new Document(copy).toString(formatOptions(original))
}

export const NEW_PROXY = `name: 新节点
type: ss
server:
port: 443
cipher: aes-128-gcm
password: ""
udp: true
`

/** A single subscription link pasted where share links were expected. */
export function looksLikeSubscription(text: string): string | null {
  const t = text.trim()
  return /^https?:\/\/\S+$/.test(t) ? t : null
}
