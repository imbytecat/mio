// What there is to a subscription: its address, its download and its traffic.
import { siteOf } from '@/lib/ident'
import { parseURL } from '@/lib/library'
import type { Usage } from '@/lib/types'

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

/** Whether there is a page at an address instead of a subscription. */
export const isPage = (error: string | undefined): boolean =>
  error !== undefined && /内容是网页/.test(error)

/**
 * What to do about a failed download, from its error. Only what is in the
 * library is tried again by itself.
 */
export function downloadHint(
  error: string | undefined,
  { proxy, saved }: { proxy: boolean; saved: boolean },
): string | null {
  if (!error) return null
  // Something that never had nodes may have them in another form.
  if (!saved && /不是订阅|订阅的格式|缺少 proxies/.test(error))
    return '如需从中提取节点，请使用“解析脚本”。'
  if (/HTTP 403/.test(error))
    return proxy
      ? '订阅服务拒绝访问，请检查订阅链接及代理 IP 的访问权限。'
      : '订阅服务拒绝访问。请检查订阅链接，或在“下载设置”中指定代理。'
  if (/HTTP (401|404|410)/.test(error)) return '订阅链接可能已失效，请获取最新链接。'
  if (/HTTP 5\d\d/.test(error))
    return `订阅服务暂时不可用，${saved ? 'Mio 会自动重试' : '请稍后重试'}。`
  if (/无法连接|超时/.test(error))
    return proxy
      ? '请检查代理地址和代理服务状态。'
      : 'Mio 无法访问该地址，可在“下载设置”中指定代理。'
  return null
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
