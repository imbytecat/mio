// What the node library and the rule library have in common.
import type { Diagnostic, SourceState } from './types'
import { quotedFew } from './utils'

/** How something is that Mio may have a copy of. */
type State = Pick<SourceState, 'status' | 'refreshing'>

/** The order entries are shown in, wherever that is: what is downloaded, then what is written in Mio. */
export const downloadsFirst = <T extends { url?: string }>(entries: T[]): T[] =>
  entries.toSorted((a, b) => Number(!a.url) - Number(!b.url))

/** Whether an entry is being downloaded, for the first time or again. */
export const downloading = (state: State | undefined): boolean =>
  state?.status === 'pending' || Boolean(state?.refreshing)

/** Whether there is nothing of an entry, and nothing on its way. */
export const unavailable = (state: SourceState | undefined): boolean =>
  state?.status === 'error' || state?.status === 'missing'

/** Whether what is in an entry is known, from a copy of before if need be. */
export const isRead = (state: SourceState): boolean =>
  state.status !== 'pending' && !unavailable(state)

/** How Mio's copy of a download is, as the colour of a dot and in words. */
export interface Cache {
  tone: 'green' | 'amber' | 'red' | 'gray' | 'blue'
  label: string
  /** It is being downloaded. */
  busy?: boolean
}

/** What is said of a copy from before, as the last download failed. */
export const OUTDATED = '更新失败，仍在使用旧缓存'

/**
 * How the copy of an entry is. What is written in Mio has none. It can be known to be `busy` before
 * the server says so.
 */
export function cacheOf(
  { url, state }: { url?: string | undefined; state: State },
  busy = false,
): Cache | undefined {
  if (!url) return undefined
  if (busy || downloading(state)) return { tone: 'blue', label: '正在下载', busy: true }
  switch (state.status) {
    case 'ok':
      return { tone: 'green', label: '缓存已是最新' }
    case 'stale':
      return { tone: 'amber', label: OUTDATED }
    case 'disabled':
      return { tone: 'gray', label: '已停用，不再更新' }
    default:
      return { tone: 'red', label: '下载失败，没有缓存' }
  }
}

/** Whether a subscription says that it is over. */
export const expired = ({ usage }: SourceState, now = Date.now()): boolean =>
  usage !== undefined && usage.expire > 0 && usage.expire * 1000 < now

/** Whether a problem is only that the library has nothing to give, which its state tells as well. */
export const isAbsence = ({ code }: Diagnostic): boolean =>
  ['unavailable', 'missing-source', 'switched-off'].includes(code ?? '')

/** Says which profiles a change to an entry concerns, if any: it needs no publishing to get to their devices. */
export const usedBy = (users: string[]): string | undefined =>
  users.length > 0
    ? `${quotedFew(users, '个配置')}正在使用，保存后${users.length > 1 ? '对它们都' : ''}直接生效，不用发布。`
    : undefined

/** Whether a text is an address to download from. */
export const isHTTP = (text: string): boolean => /^https?:\/\/[^\s/]+\S*$/i.test(text.trim())

/** An address with the file it ends in, or null for a text that is none. */
export function parseURL(raw: string): { host: string; hostname: string; file: string } | null {
  try {
    const { host, hostname, pathname } = new URL(raw.trim())
    const file = decodeURIComponent(pathname.split('/').findLast(Boolean) ?? '')
    return { host, hostname, file }
  } catch {
    return null
  }
}

interface Interval {
  /** Seconds; '' for the default. */
  value: string
  label: string
}

/** How often to update, with the interval in use when it is none of these. */
export const withInterval = (intervals: Interval[], seconds: string): Interval[] =>
  intervals.some((i) => i.value === seconds)
    ? intervals
    : [...intervals, { value: seconds, label: `每 ${seconds} 秒` }]
