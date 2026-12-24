// What the node library and the rule library have in common.
import type { SourceState } from './types'

/** Whether an entry is being downloaded, for the first time or again. */
export const downloading = (state: SourceState | undefined): boolean =>
  state?.status === 'pending' || Boolean(state?.refreshing)

/** Whether a text is an address to download from. */
export const isHTTP = (text: string): boolean => /^https?:\/\/[^\s/]+\S*$/.test(text.trim())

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
