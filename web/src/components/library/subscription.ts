// What there is to a subscription: its address, its download and its traffic.
import { siteOf } from '@/lib/ident'
import { isHTTP, parseURL } from '@/lib/library'
import type { SourceState, Usage } from '@/lib/types'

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
export const isForeign = ({ status, fetched, format }: SourceState): boolean =>
  status === 'error' && Boolean(fetched) && !format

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
