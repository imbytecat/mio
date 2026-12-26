import { describe, expect, it } from 'vitest'

import {
  downloading,
  expired,
  isAbsence,
  isHTTP,
  isRead,
  unavailable,
  usedBy,
  withInterval,
} from './library'
import type { Diagnostic, SourceState } from './types'

const state = (more: Partial<SourceState>) => more as SourceState

describe('the state of an entry', () => {
  it('tells what is on its way from what is not there', () => {
    const states: [SourceState | undefined, boolean, boolean][] = [
      [undefined, false, false],
      [state({ status: 'pending' }), true, false],
      [state({ status: 'ok' }), false, false],
      [state({ status: 'ok', refreshing: true }), true, false],
      [state({ status: 'stale' }), false, false],
      [state({ status: 'error' }), false, true],
      [state({ status: 'missing' }), false, true],
    ]
    for (const [s, onItsWay, gone] of states) {
      expect(downloading(s), s?.status).toBe(onItsWay)
      expect(unavailable(s), s?.status).toBe(gone)
    }
    const read = states.flatMap(([s]) => (s && isRead(s) ? [s.status] : []))
    expect(read).toEqual(['ok', 'ok', 'stale'])
  })

  it('tells when a subscription is over', () => {
    const until = (expire: number) =>
      state({ usage: { expire } as NonNullable<SourceState['usage']> })
    expect(expired(state({}), 5000)).toBe(false)
    expect(expired(until(0), 5000)).toBe(false)
    expect(expired(until(4), 5000)).toBe(true)
    expect(expired(until(5), 5000)).toBe(false)
  })

  it('knows the problems it tells as well', () => {
    const problem = (code: string) => isAbsence({ code } as Diagnostic)
    expect(['unavailable', 'missing-source', 'empty', ''].map(problem)).toEqual([
      true,
      true,
      false,
      false,
    ])
  })
})

describe('an entry', () => {
  it('names the profiles a change concerns', () => {
    expect(usedBy([])).toBeUndefined()
    expect(usedBy(['家'])).toBe('「家」正在使用，保存后生效。')
    expect(usedBy(['家', '公司'])).toContain('对它们都生效')
  })

  it('has addresses to download from', () => {
    for (const text of ['https://example.com/x', ' http://1.2.3.4:8080 ', 'HTTPS://x'])
      expect(isHTTP(text), text).toBe(true)
    for (const text of ['', 'example.com', 'https://', 'https:///x', 'https://a b', 'ss://x'])
      expect(isHTTP(text), text).toBe(false)
  })

  it('may have an interval that is none of those offered', () => {
    const offered = [
      { value: '', label: '默认' },
      { value: '3600', label: '每小时' },
    ]
    expect(withInterval(offered, '3600')).toBe(offered)
    expect(withInterval(offered, '90').at(-1)).toEqual({ value: '90', label: '每 90 秒' })
  })
})
