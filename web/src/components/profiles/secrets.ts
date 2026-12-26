import { isMap, isScalar, isSeq, Scalar, visit, type YAMLMap } from 'yaml'

import { plainKey } from '@/lib/config'
import { str } from '@/lib/yaml/values'

// What tells a credential in a config, whichever kernel it is for and
// whatever the block it is in is called.

/** Settings, and request headers, that hold a password, a key or who may log in. */
const CREDENTIAL =
  /(^|-)(passw(or)?d|passphrase|secret|token|uuid|psk|key|key-id|userkey|auth|auth-str|authorization|authentication|credentials?|cookie|username|users)$/
const PUBLIC = /(public|padding)-key$/

export const isCredentialKey = (key: string) => CREDENTIAL.test(key) && !PUBLIC.test(key)

/** The links apps share nodes as, which hold their address and password. */
const NODE_LINK =
  /^(ssr?|vmess|vless|trojan|hysteria2?|hy2|tuic|anytls|snell|juicity|mierus?|wireguard|wg|ssh|socks[45]?[ah]?|naive\+\w+):\/\//i
const PRIVATE_KEY = /-----BEGIN [A-Z ]*PRIVATE KEY/
const UUID = /^[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i

/** Whether a setting is a credential for certain, by its name or by what it says. */
export function isCredential(key: string, value: unknown): boolean {
  if (isSeq(value))
    return value.items.length > 0 && (isCredentialKey(key) || value.items.some(isPrivateKey))
  // Such as `users: {name: password}`.
  if (isMap(value))
    return isCredentialKey(key) && value.items.some((p) => isCredential(key, p.value))
  if (!isScalar(value)) return false
  const text = str(value)
  if (value.type === Scalar.PLAIN && /^(true|false)$/i.test(text)) return false
  if (!text) return false
  return isCredentialKey(key) || NODE_LINK.test(text) || UUID.test(text) || isPrivateKey(value)
}

const isPrivateKey = (value: unknown) => PRIVATE_KEY.test(str(value))

/** Whether a credential is anywhere in a mapping. */
export function holdsCredential(map: YAMLMap): boolean {
  let found = false
  visit(map, {
    Pair(_, { key, value }) {
      if (isCredential(plainKey(key), value)) found = true
      return found ? visit.BREAK : undefined
    },
  })
  return found
}

/** What sing-box writes like a node: DNS servers, and DNS rules that name one. */
const NOT_NODES = new Set(
  'default dhcp fakeip h3 hosts https local logical mdns quic resolved tailscale tcp tls udp'.split(
    ' ',
  ),
)

/** Whether a mapping describes a node. */
export function isNode(map: YAMLMap): boolean {
  const type = str(map.get('type'))
  return type !== '' && !NOT_NODES.has(type) && str(map.get('server')) !== ''
}

/** Whether a mapping says where nodes come from; that of rules has a behavior. */
export function isSubscription(map: YAMLMap): boolean {
  if (!['http', 'file', 'inline'].includes(str(map.get('type')))) return false
  return (map.has('url') || map.has('payload')) && !map.has('behavior')
}

/** A link without the name and password in front of its host, which may have an "@" in them. */
export const withoutLogin = (text: string) => text.replace(/^([a-z][\w+.-]*:\/\/)[^/?#\s]+@/i, '$1')

/**
 * Whether a text has a word that looks made up by a machine, as tokens do:
 * long, and changing between letters and digits more often than names do.
 */
export const looksRandom = (text: string) =>
  !/[^\w+/=-]/.test(text) && text.split('/').some(isRandom)

function isRandom(word: string): boolean {
  if (UUID.test(word)) return true
  if (word.length < 16 || !/\d/.test(word)) return false
  const text = word.replace(/[^\da-z]/gi, '')
  const runs = text.match(/\d+|[A-Z]?[a-z]+|[A-Z]+/g) ?? []
  // NamesInCamelCase change more often than others.
  const camel = /[a-z]/.test(text) && /[A-Z]/.test(text)
  return runs.length >= text.length / (camel ? 3 : 4)
}

/** Why a link may let others in as the sender, or null. */
export function linkWarning(link: string): string | null {
  if (NODE_LINK.test(link)) return '包含节点链接，分享前请删除'
  let u: URL
  try {
    u = new URL(link)
  } catch {
    return null
  }
  if (u.search || u.username || u.password) return '的链接包含参数或账号，请检查是否含有令牌'
  // Files on GitHub are often addressed by commit.
  const commits = /(^|\.)(githubusercontent\.com|jsdelivr\.net)$/.test(u.hostname)
  const words = u.pathname.split(/[^\w-]+/)
  if (words.some((w) => isRandom(w) && !(commits && /^[\da-f]{40}$/.test(w))))
    return '的链接可能包含令牌，请检查'
  return null
}

/** Whether a line has a credential in its comment. */
export function commentsOut(line: string): boolean {
  const comment = /(?:^|\s)#(.*)$/.exec(line)?.[1] ?? ''
  if (/(密码|密钥|口令|令牌)\s*[:：=]\s*\S/.test(comment)) return true
  return [...comment.matchAll(/([\w-]+)(?:["']:\s*|:\s+|=)["']?[^\s"',{}[\]=]/g)].some(([, key]) =>
    isCredentialKey(plainKey(key)),
  )
}
