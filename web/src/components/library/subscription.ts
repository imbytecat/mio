// What there is to a subscription: its address, its download and its traffic.
import { siteOf } from '@/lib/ident'
import { isHTTP, isRemote, parseURL } from '@/lib/library'
import type { SourceSpec, Usage } from '@/lib/types'

/**
 * A host and its port, and nothing that is asked of it. An HTTP proxy is linked to like that, also
 * with settings behind a question mark when it has a login.
 */
const PROXY = /^https?:\/\/(?:[^\s/?#]*@[^\s/?#]+:\d+\/?(?:[?#]|$)|[^\s/?#]+:\d+\/?(?:#|$))/i

/** The links in a text that has nothing but links to subscriptions, each of them once. */
export function subscriptionsIn(text: string): string[] {
  const links = text.split(/\s+/).filter(Boolean)
  return links.every((link) => isHTTP(link) && !PROXY.test(link)) ? [...new Set(links)] : []
}

/** A text with another one put in: links to subscriptions join those there are, anything else takes their place. */
export function joined(text: string, next: string): string {
  const [there, more] = [subscriptionsIn(text), subscriptionsIn(next)]
  return there.length > 0 && more.length > 0 ? [...new Set([...there, ...more])].join('\n') : next
}

/** A short name from the address of a subscription: that of the site, if it has one. */
export const nameFromURL = (raw: string): string => (parseURL(raw) ? siteOf(raw) || '订阅' : '')

/** The headers of a download as "Name: value" lines. */
export const formatHeaders = (headers: Record<string, string[]> = {}): string =>
  Object.entries(headers)
    .flatMap(([name, values]) => values.map((value) => `${name}: ${value}`))
    .join('\n')

export function parseHeaders(
  text: string,
): { headers: Record<string, string[]> } | { error: string } {
  const headers = new Map<string, string[]>()
  for (const raw of text.split('\n')) {
    const line = raw.trim()
    if (!line) continue
    const i = line.indexOf(':')
    if (i <= 0) return { error: `“${line}”应使用“名称: 值”格式` }
    const name = line.slice(0, i).trim()
    if (!/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(name))
      return { error: `“${name}”不是有效的请求头名称` }
    headers.set(name, [...(headers.get(name) ?? []), line.slice(i + 1).trim()])
  }
  return { headers: Object.fromEntries(headers) }
}

/** A proxy address as the server takes it; host:port means an HTTP proxy. */
export function validProxy(proxy: string): boolean {
  const p = proxy.trim()
  return /^(https?|socks5h?):\/\/[^\s/]+\/?$/.test(p) || /^[^\s:/]+:\d+$/.test(p)
}

/** Whether there is something else at an address than a subscription, which a script may find nodes in. */
export const isForeign = (error: string | undefined): boolean =>
  error !== undefined && /不是订阅|订阅的格式|缺少 (proxies|type)/.test(error)

/**
 * What to do when there are no nodes from a source, from the error. Only what is `saved` in the
 * library is tried again by itself.
 */
export function downloadHint(
  error: string | undefined,
  { kind, proxy }: Pick<SourceSpec, 'kind' | 'proxy'>,
  saved: boolean,
): string | null {
  if (!error || !isRemote(kind)) return null
  const unreachable = /无法连接|超时/.test(error)
  const later = saved ? 'Mio 会自动重试' : '请稍后重试'
  if (unreachable && proxy) return '请检查代理地址和代理服务状态。'
  // Where a script goes, and what it makes of the answers, is up to the script.
  if (kind === 'script') {
    if (/HTTP 5\d\d/.test(error)) return `网站暂时不可用，${later}。`
    return !proxy && (unreachable || /HTTP 403/.test(error)) ? '可在“下载设置”中指定代理。' : null
  }
  if (/HTTP 403/.test(error))
    return proxy
      ? '订阅服务拒绝访问，请检查订阅链接及代理 IP 的访问权限。'
      : '订阅服务拒绝访问。请检查订阅链接，或在“下载设置”中指定代理。'
  if (/HTTP (401|404|410)/.test(error)) return '订阅链接可能已失效，请获取最新链接。'
  if (/HTTP 5\d\d/.test(error)) return `订阅服务暂时不可用，${later}。`
  return unreachable ? 'Mio 无法访问该地址，可在“下载设置”中指定代理。' : null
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
  const expire = Math.max(0, u.expire)
  if (total === 0 && used === 0 && expire === 0) return null
  return {
    used,
    total,
    ratio: total > 0 ? used / total : null,
    expire,
    daysLeft: expire > 0 ? Math.ceil((expire * 1000 - now) / 86_400_000) : null,
  }
}
