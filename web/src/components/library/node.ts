// One node, as it is written in YAML.
import { isMap, stringify, type YAMLMap } from 'yaml'

import { parseDoc } from '@/lib/yaml/doc'
import { bool, keyOf, str } from '@/lib/yaml/values'

/** The types of nodes there are, with their names. The server knows the same, see internal/node/check.go. */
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
  ['naive', 'NaiveProxy'],
  ['sudoku', 'Sudoku'],
  ['masque', 'MASQUE'],
  ['trusttunnel', 'TrustTunnel'],
  ['openvpn', 'OpenVPN'],
  ['tailscale', 'Tailscale'],
  ['zerotier', 'ZeroTier'],
  ['easytier', 'EasyTier'],
])

/** Mihomo has other names for these types where a group leaves out types. */
const TYPE_NAMES = new Map([
  ['shadowsocks', 'ss'],
  ['shadowsocksr', 'ssr'],
  ['gostrelay', 'gost-relay'],
])

/** A type as nodes have it. */
export function nodeType(name: string): string {
  const type = name.trim().toLowerCase()
  return TYPE_NAMES.get(type) ?? type
}

export const typeLabel = (type: string): string => TYPES.get(nodeType(type)) ?? type

/** "host:port", with brackets around IPv6 hosts. */
export function address(server = '', port: number | string = ''): string {
  if (!server) return ''
  const host = server.includes(':') && !server.startsWith('[') ? `[${server}]` : server
  return ['', '0'].includes(String(port)) ? host : `${host}:${port}`
}

/** A name as the server compares those of settings: in any case, and with - for _. */
const bare = (name: string) => name.trim().toLowerCase().replaceAll('_', '-')

/** What other apps call settings there is a field for, by type. To the server they are the same. */
const OTHER_NAMES: Record<string, Record<string, string>> = {
  hysteria2: { password: 'auth' },
  wireguard: { 'persistent-keepalive': 'keepalive' },
}

/** Where a setting such as "ws-opts.path" is in a node, by the names that are written there. */
export function placeIn(node: unknown, setting: string): string[] {
  const type = setting === 'type' ? '' : nodeType(str(settingIn(node, 'type')))
  const other = OTHER_NAMES[type]?.[setting]
  let at = node
  return setting.split('.').map((name) => {
    const names = isMap(at) ? at.items.map((pair) => keyOf(pair.key)).toSorted() : []
    const like = (wanted?: string) => wanted && names.find((n) => bare(n) === bare(wanted))
    const written = names.includes(name) ? name : like(name) || like(other) || name
    at = isMap(at) ? at.get(written) : undefined
    return written
  })
}

/** A setting of a node, whichever way its name is written. */
export const settingIn = (node: unknown, setting: string): unknown =>
  isMap(node) ? node.getIn(placeIn(node, setting)) : undefined

/** What the panel shows about a node. */
export interface NodeSummary {
  name: string
  type: string
  server: string
  port: string
  disabled: boolean
}

export function summarize(node: YAMLMap): NodeSummary {
  return {
    name: str(settingIn(node, 'name')),
    type: str(settingIn(node, 'type')),
    server: str(settingIn(node, 'server')),
    port: str(settingIn(node, 'port')),
    disabled: bool(settingIn(node, 'disabled')),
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
  'naive',
  'wireguard',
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
export const usesLogin = (type: string) => ['socks5', 'http', 'naive'].includes(type)
export const usesPassword = (type: string) => !['vmess', 'vless', 'wireguard'].includes(type)
/** Others can do without a password. */
export const needsPassword = (type: string) => ['ss', 'trojan', 'anytls'].includes(type)

/**
 * The others have no switch for UDP: HTTP and SSH cannot carry it, QUIC always does,
 * and NaiveProxy needs a server that takes it over TCP.
 */
export const switchesUDP = (type: string) =>
  !['http', 'ssh', 'hysteria2', 'tuic', 'naive'].includes(type)

/** What Mihomo has to be told about a server with REALITY, see internal/node/process.go. */
export const MLKEM = {
  key: 'support-x25519mlkem768',
  label: 'REALITY 后量子密钥交换',
  hint: 'Xray 26.9 起的服务端须开启，节点无法连接时可尝试开启',
  /** Of the browsers to imitate, Chrome is the one that has it in every version of Mihomo. */
  otherBrowser: '部分客户端指纹不支持，仍无法连接时请改用 chrome',
} as const

/** What a WireGuard node cannot do without. */
const KEYS = { 'private-key': '私钥', 'public-key': '服务器公钥', ip: '本机地址' }

/** The port that most servers of a type are at. */
export const usualPort = (type: string) => (type === 'wireguard' ? 51820 : 443)

export function blankNode(type: string, name = '', server = '', port = usualPort(type)): string {
  return stringify({
    name,
    type,
    server,
    port,
    ...(type === 'ss' ? { cipher: CIPHERS[0] } : {}),
    ...(type === 'vmess' ? { cipher: 'auto', alterId: 0 } : {}),
    ...(usesUUID(type) ? { uuid: '' } : {}),
    ...(usesPassword(type) ? { password: '' } : {}),
    ...(type === 'wireguard' ? { 'private-key': '', 'public-key': '', ip: '' } : {}),
    ...(type === 'vless' ? { tls: true } : {}),
    ...(type === 'tuic' ? { alpn: ['h3'], 'congestion-controller': 'bbr' } : {}),
    ...(switchesUDP(type) ? { udp: true } : {}),
  })
}

const typeOf = (node: unknown) => nodeType(str(settingIn(node, 'type')))

const hasUsualPort = (node: unknown) =>
  str(settingIn(node, 'port')) === String(usualPort(typeOf(node)))

/** What stays of a node that becomes one of another type, and which types have it. */
const LASTING: [key: string, has: (type: string) => boolean][] = [
  ['name', () => true],
  ['disabled', () => true],
  ['server', () => true],
  ['port', () => true],
  ['username', usesLogin],
  ['uuid', usesUUID],
  ['password', usesPassword],
]

/** A node as one of another type, from what was `written` for the types it had, the last one first. */
export function withType(written: string[], type: string): string {
  const nodes = written.map((text) => parseDoc(text).contents)
  const to = parseDoc(written.find((_, i) => typeOf(nodes[i]) === type) ?? blankNode(type))
  for (const [key, has] of LASTING) {
    const from = has(type) && nodes.find((node) => has(typeOf(node)))
    if (!from) continue
    // Nobody has chosen the ones they began with.
    if (key === 'port' && hasUsualPort(from) && hasUsualPort(to.contents)) continue
    const value = settingIn(from, key)
    if (value !== undefined) to.setIn(placeIn(to.contents, key), value)
    // It was taken out.
    else to.deleteIn(placeIn(to.contents, key))
  }
  return to.toString()
}

/** What keeps a text from being a node, and the key it is about if there is one. */
export interface Mistake {
  error: string
  at?: string
}

/**
 * A node as typed, or what keeps it from being one: what the form asks for
 * is missing. The server checks everything else.
 */
export function checkNode(text: string): { node: YAMLMap; name: string } | Mistake {
  const doc = parseDoc(text)
  const [wrong] = doc.errors
  if (wrong) return { error: `YAML 格式有误：${wrong.message}` }
  const node: unknown = doc.contents
  if (!isMap(node)) return { error: '应为键值映射，例如 name: 香港' }
  const at = (key: string) => str(settingIn(node, key)).trim()
  const type = at('type').toLowerCase()
  if (!type) return { error: '请填写节点类型，例如 type: ss' }
  if (!TYPES.has(type)) return { error: `暂不支持节点类型 ${type}` }
  const server = at('server')
  // The peers of WireGuard have what would be the node's.
  if (PROTOCOLS.includes(type) && settingIn(node, 'peers') === undefined) {
    if (!server) return { error: '请填写服务器域名或 IP', at: 'server' }
    if (/[\s/]/.test(server))
      return { error: '服务器仅支持域名或 IP，不能包含空格或 /', at: 'server' }
    const port = Number(at('port'))
    if (!at('ports') && !(Number.isInteger(port) && port >= 1 && port <= 65535))
      return { error: '端口范围为 1 到 65535', at: 'port' }
    if (usesUUID(type) && !at('uuid') && !(type === 'tuic' && at('token')))
      return { error: '请填写 UUID', at: 'uuid' }
    if (needsPassword(type) && !at('password') && at('cipher') !== 'none')
      return { error: '请填写密码', at: 'password' }
    if (type === 'wireguard')
      for (const [key, what] of Object.entries(KEYS))
        if (!at(key) && !(key === 'ip' && at('ipv6'))) return { error: `请填写${what}`, at: key }
    // The key is what turns it on, but nobody means to lose the rest by taking it out.
    const reality = settingIn(node, 'reality-opts')
    const publicKey = 'reality-opts.public-key'
    if (isMap(reality) && reality.items.length > 0 && settingIn(node, publicKey) === undefined)
      return {
        error: '请填写 REALITY 公钥。不使用 REALITY 时，请清空 Short ID 并关闭后量子密钥交换',
        at: publicKey,
      }
  }
  const name = at('name') || server
  return name ? { node, name } : { error: '请填写节点名称', at: 'name' }
}
