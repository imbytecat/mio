// One node, as it is written in YAML.
import { isMap, stringify, type YAMLMap } from 'yaml'

import { parseDoc, str } from '@/lib/yaml'

/** The types of nodes Mihomo v1.19 has (adapter/parser.go), with their names. */
const TYPES = new Map([
  ['ss', 'Shadowsocks'],
  ['ssr', 'ShadowsocksR'],
  ['socks5', 'SOCKS5'],
  ['http', 'HTTP'],
  ['vmess', 'VMess'],
  ['vless', 'VLESS'],
  ['snell', 'Snell'],
  ['trojan', 'Trojan'],
  ['hysteria', 'Hysteria'],
  ['hysteria2', 'Hysteria2'],
  ['wireguard', 'WireGuard'],
  ['tuic', 'TUIC'],
  ['shadowquic', 'ShadowQUIC'],
  ['gost-relay', 'GOST Relay'],
  ['direct', 'Direct'],
  ['dns', 'DNS'],
  ['reject', 'Reject'],
  ['rematch', 'Rematch'],
  ['ssh', 'SSH'],
  ['mieru', 'Mieru'],
  ['anytls', 'AnyTLS'],
  ['sudoku', 'Sudoku'],
  ['masque', 'MASQUE'],
  ['trusttunnel', 'TrustTunnel'],
  ['openvpn', 'OpenVPN'],
  ['tailscale', 'Tailscale'],
  ['zerotier', 'ZeroTier'],
  ['easytier', 'EasyTier'],
])

export const typeLabel = (type: string): string => TYPES.get(type.toLowerCase()) ?? type

/** "host:port", with brackets around IPv6 hosts. */
export function address(server = '', port: number | string = ''): string {
  if (!server) return ''
  const host = server.includes(':') && !server.startsWith('[') ? `[${server}]` : server
  return port === '' ? host : `${host}:${port}`
}

/** What the panel shows about a node. */
export interface NodeSummary {
  name: string
  type: string
  server: string
  port: string
}

export function summarize(node: YAMLMap): NodeSummary {
  return {
    name: str(node.get('name')),
    type: str(node.get('type')),
    server: str(node.get('server')),
    port: str(node.get('port')),
  }
}

// ---------------------------------------------------------------------------
// The types there is a form for

export const PROTOCOLS = [
  'ss',
  'vmess',
  'vless',
  'trojan',
  'hysteria2',
  'tuic',
  'anytls',
  'socks5',
  'http',
]

export const CIPHERS = [
  'aes-128-gcm',
  'aes-256-gcm',
  'chacha20-ietf-poly1305',
  '2022-blake3-aes-128-gcm',
  '2022-blake3-aes-256-gcm',
  '2022-blake3-chacha20-poly1305',
]

export const usesUUID = (type: string) => ['vmess', 'vless', 'tuic'].includes(type)
export const usesLogin = (type: string) => type === 'socks5' || type === 'http'
export const usesPassword = (type: string) => type !== 'vmess' && type !== 'vless'
/** Others can do without a password. */
export const needsPassword = (type: string) => ['ss', 'trojan', 'anytls'].includes(type)

export function blankNode(type: string, name = '', server = '', port = 443): string {
  return stringify({
    name,
    type,
    server,
    port,
    ...(type === 'ss' ? { cipher: CIPHERS[0] } : {}),
    ...(type === 'vmess' ? { cipher: 'auto', alterId: 0 } : {}),
    ...(usesUUID(type) ? { uuid: '' } : {}),
    ...(usesPassword(type) ? { password: '' } : {}),
    ...(type === 'vless' ? { tls: true } : {}),
    ...(type === 'tuic' ? { alpn: ['h3'], 'congestion-controller': 'bbr' } : {}),
    ...(type !== 'http' ? { udp: true } : {}),
  })
}

/**
 * A node as typed, or what keeps it from being one: what the form asks for
 * is missing. The server checks everything else.
 */
export function checkNode(text: string): { node: YAMLMap; name: string } | { error: string } {
  const doc = parseDoc(text)
  const [wrong] = doc.errors
  if (wrong) return { error: `YAML 格式有误：${wrong.message}` }
  const node: unknown = doc.contents
  if (!isMap(node)) return { error: '应为键值映射，例如 name: 香港' }
  const at = (key: string) => str(node.get(key)).trim()
  const type = at('type').toLowerCase()
  if (!type) return { error: '请填写节点类型，例如 type: ss' }
  if (!TYPES.has(type)) return { error: `不支持节点类型「${type}」` }
  const server = at('server')
  if (PROTOCOLS.includes(type)) {
    if (!server || /[\s/]/.test(server)) return { error: '请填写服务器域名或 IP' }
    const port = Number(at('port'))
    if (!at('ports') && !(Number.isInteger(port) && port >= 1 && port <= 65535))
      return { error: '端口范围为 1 到 65535' }
    if (usesUUID(type) && !at('uuid') && !(type === 'tuic' && at('token')))
      return { error: '请填写 UUID' }
    if (needsPassword(type) && !at('password') && at('cipher') !== 'none')
      return { error: '请填写密码' }
  }
  const name = at('name') || server
  return name ? { node, name } : { error: '请填写节点名称' }
}
