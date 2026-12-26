// What the node library and the rule library have in common.
import type { Diagnostic, SourceState } from './types'
import { quotedFew } from './utils'

/** Whether an entry is being downloaded, for the first time or again. */
export const downloading = (state: SourceState | undefined): boolean =>
  state?.status === 'pending' || Boolean(state?.refreshing)

/** Whether there is nothing of an entry, and nothing on its way. */
export const unavailable = (state: SourceState | undefined): boolean =>
  state?.status === 'error' || state?.status === 'missing'

/** Whether what is in an entry is known, from a copy of before if need be. */
export const isRead = (state: SourceState): boolean =>
  state.status !== 'pending' && !unavailable(state)

/** Whether a subscription says that it is over. */
export const expired = ({ usage }: SourceState, now = Date.now()): boolean =>
  usage !== undefined && usage.expire > 0 && usage.expire * 1000 < now

/** Whether a problem is only that something is unavailable, which its state tells as well. */
export const isAbsence = ({ code }: Diagnostic): boolean =>
  code === 'unavailable' || code === 'missing-source'

/** Says which profiles a change to an entry concerns, if any. */
export const usedBy = (users: string[]): string | undefined =>
  users.length > 0
    ? `${quotedFew(users, '个配置')}正在使用，保存后${users.length > 1 ? '对它们都' : ''}生效。`
    : undefined

/** Whether a text is an address to download from. */
export const isHTTP = (text: string): boolean => /^https?:\/\/[^\s/]+\S*$/i.test(text.trim())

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
