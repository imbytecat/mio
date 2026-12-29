import { describe, expect, it } from 'vitest'

import {
  cacheOf,
  downloading,
  downloadsFirst,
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

  it('is a colour for how old the copy is', () => {
    const url = 'https://a.example/sub'
    const toneOf = (more: Partial<SourceState>, busy = false) =>
      cacheOf({ url, state: state(more) }, busy)?.tone
    expect(toneOf({ status: 'ok' })).toBe('green')
    expect(toneOf({ status: 'stale' })).toBe('amber')
    expect(toneOf({ status: 'error' })).toBe('red')
    expect(toneOf({ status: 'disabled' })).toBe('gray')
    // What is on its way tells more than what there is.
    expect(toneOf({ status: 'pending' })).toBe('blue')
    expect(toneOf({ status: 'stale', refreshing: true })).toBe('blue')
    expect(toneOf({ status: 'error' }, true)).toBe('blue')
    // What is written in Mio has no copy.
    expect(cacheOf({ state: state({ status: 'local' }) })).toBeUndefined()
    expect(cacheOf({ state: state({ status: 'local' }) }, true)).toBeUndefined()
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
    for (const code of ['unavailable', 'missing-source', 'switched-off'])
      expect(problem(code)).toBe(true)
    for (const code of ['unused-source', '']) expect(problem(code)).toBe(false)
  })
})

describe('an entry', () => {
  it('names the profiles a change concerns', () => {
    expect(usedBy([])).toBeUndefined()
    expect(usedBy(['家'])).toBe('“家”正在使用，保存后立即生效，无需发布。')
    expect(usedBy(['家', '公司'])).toBe('“家”“公司”正在使用，保存后立即生效，无需发布。')
  })

  it('is listed below those that are downloaded when it is written in Mio', () => {
    const entries = [{ id: 1 }, { id: 2, url: 'https://a.example' }, { id: 3 }, { id: 4, url: 'b' }]
    expect(downloadsFirst(entries).map(({ id }) => id)).toEqual([2, 4, 1, 3])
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
