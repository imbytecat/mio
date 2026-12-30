// What the node library and the rule library have in common.
import type { Diagnostic, RuleSetKind, SourceKind, SourceState } from './types'
import { quotedFew } from './utils'

type Kind = SourceKind | RuleSetKind

/** All kinds, in the order they are shown in: what comes from elsewhere, then what is written in Mio. */
const KINDS: Kind[] = ['subscription', 'script', 'remote', 'nodes', 'manual']

/** Entries in the order they are shown in, wherever that is. */
export const byKind = <T extends { kind: Kind }>(entries: T[]): T[] =>
  entries.toSorted((a, b) => KINDS.indexOf(a.kind) - KINDS.indexOf(b.kind))

/** Whether Mio has a copy of an entry, instead of the entry itself. */
export const isRemote = (kind: Kind | undefined): boolean =>
  kind !== undefined && kind !== 'nodes' && kind !== 'manual'

/** How something is that Mio may have a copy of. */
type State = Pick<SourceState, 'status' | 'refreshing'>

/** Whether there is about to be something else in an entry, or anything at all. */
export const downloading = (state: State | undefined): boolean =>
  state?.status === 'pending' || Boolean(state?.refreshing)

/** Whether there is nothing of an entry, and nothing on its way. */
export const unavailable = (state: SourceState | undefined): boolean =>
  state?.status === 'error' || state?.status === 'missing'

/** Whether what is in an entry is known, from a copy of before if need be. */
export const isRead = (state: SourceState): boolean =>
  state.status !== 'pending' && !unavailable(state)

/** How Mio's copy of an entry is, as the colour of a dot and in words. */
export interface Cache {
  tone: 'green' | 'amber' | 'red' | 'gray' | 'blue'
  label: string
  /** There is another one on its way. */
  busy?: boolean
}

/** What is said of a copy from before, as there is no newer one. */
export const OUTDATED = '更新失败，仍在使用旧缓存'

/**
 * How the copy of an entry is. What is written in Mio has none. It can be known to be `busy` before
 * the server says so.
 */
export function cacheOf(
  { kind, state }: { kind: Kind | undefined; state: State },
  busy = false,
): Cache | undefined {
  if (!isRemote(kind)) return undefined
  if (busy || downloading(state)) return { tone: 'blue', label: '正在更新', busy: true }
  switch (state.status) {
    case 'ok':
      return { tone: 'green', label: '缓存已是最新' }
    case 'stale':
      return { tone: 'amber', label: OUTDATED }
    case 'disabled':
      return { tone: 'gray', label: '已停用，不再更新' }
    default:
      return { tone: 'red', label: '更新失败，没有缓存' }
  }
}

/**
 * What there is to look after among some entries, by the worst of them; undefined when they are all
 * fine. Those that are being updated again stay as they are until that is done.
 */
export function alertOf(entries: { name: string; kind: Kind; state: State }[]): Cache | undefined {
  const failed = (status: State['status']) =>
    entries.filter((e) => isRemote(e.kind) && e.state.status === status)
  for (const status of ['error', 'stale'] as const) {
    const names = failed(status).map(({ name }) => name)
    if (names.length === 0) continue
    const { tone, label } = cacheOf({ kind: 'remote', state: { status } })!
    return { tone, label: `${quotedFew(names, '个')}${label}` }
  }
  return undefined
}

/** Whether a subscription says that it is over. */
export const expired = ({ usage }: SourceState, now = Date.now()): boolean =>
  usage !== undefined && usage.expire > 0 && usage.expire * 1000 < now

/** Whether a problem is only that the library has nothing to give, which its state tells as well. */
export const isAbsence = ({ code }: Diagnostic): boolean =>
  ['unavailable', 'missing-source', 'switched-off'].includes(code ?? '')

/** The names of what uses an entry: profiles, and shares when it is a source. */
interface Users {
  users: string[]
  shares?: string[]
}

/** What uses an entry, all the same what it is. */
export const usersOf = ({ users, shares = [] }: Users): string[] => [...users, ...shares]

/** Names what uses an entry: “家”和分享“朋友”; '' when nothing does. */
export const namesOfUsers = ({ users, shares = [] }: Users): string =>
  [
    users.length > 0 && quotedFew(users, '个配置'),
    shares.length > 0 && `分享${quotedFew(shares, '个')}`,
  ]
    .filter(Boolean)
    .join('和')

/**
 * Says what a change to an entry concerns, if anything: it needs no publishing to get to the devices
 * there.
 */
export const usedBy = (entry: Users | null | undefined): string | undefined =>
  entry && usersOf(entry).length > 0
    ? `${namesOfUsers(entry)}正在使用，保存后立即生效，无需发布。`
    : undefined

/** What the nodes of a share are given out as, which depends on the client. */
export const SHARED_AS: Record<string, string> = { mihomo: 'Mihomo 配置', links: '节点链接' }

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
