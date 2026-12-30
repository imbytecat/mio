import { describe, expect, it } from 'vitest'

import {
  alertOf,
  byKind,
  cacheOf,
  downloading,
  expired,
  isAbsence,
  isHTTP,
  isRead,
  isRemote,
  unavailable,
  usedBy,
  withInterval,
} from './library'
import type { Diagnostic, SourceKind, SourceState } from './types'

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
    const toneOf = (more: Partial<SourceState>, busy = false) =>
      cacheOf({ kind: 'script', state: state(more) }, busy)?.tone
    expect(toneOf({ status: 'ok' })).toBe('green')
    expect(toneOf({ status: 'stale' })).toBe('amber')
    expect(toneOf({ status: 'error' })).toBe('red')
    expect(toneOf({ status: 'disabled' })).toBe('gray')
    // What is on its way tells more than what there is.
    expect(toneOf({ status: 'pending' })).toBe('blue')
    expect(toneOf({ status: 'stale', refreshing: true })).toBe('blue')
    expect(toneOf({ status: 'error' }, true)).toBe('blue')
    // What is written in Mio has no copy.
    expect(cacheOf({ kind: 'nodes', state: state({ status: 'local' }) }, true)).toBeUndefined()
    expect(cacheOf({ kind: 'nodes', state: state({ status: 'disabled' }) })).toBeUndefined()
    expect(cacheOf({ kind: undefined, state: state({ status: 'missing' }) })).toBeUndefined()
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
  it('names the profiles and shares a change concerns', () => {
    const said = (users: string[], shares?: string[]) =>
      usedBy({ users, ...(shares && { shares }) })
    expect(usedBy(null)).toBeUndefined()
    expect(said([])).toBeUndefined()
    expect(said(['家'])).toBe('“家”正在使用，保存后立即生效，无需发布。')
    expect(said(['家', '公司'])).toBe('“家”“公司”正在使用，保存后立即生效，无需发布。')
    expect(said([], ['朋友'])).toBe('分享“朋友”正在使用，保存后立即生效，无需发布。')
    expect(said(['家'], ['甲', '乙', '丙', '丁'])).toBe(
      '“家”和分享“甲”“乙”“丙”等 4 个正在使用，保存后立即生效，无需发布。',
    )
  })

  it('needs looking after when it could not be updated', () => {
    const entry = (
      name: string,
      status: SourceState['status'],
      kind: SourceKind = 'subscription',
    ) => ({ name, kind, state: { status, refreshing: true } })
    expect(alertOf([entry('甲', 'ok'), entry('乙', 'pending'), entry('丙', 'disabled')])).toBe(
      undefined,
    )
    expect(alertOf([entry('甲', 'stale'), entry('乙', 'ok')])).toEqual({
      tone: 'amber',
      label: '“甲”更新失败，仍在使用旧缓存',
    })
    expect(alertOf([entry('甲', 'stale'), entry('乙', 'error', 'script')])).toEqual({
      tone: 'red',
      label: '“乙”更新失败，没有缓存',
    })
    // It has no copy that could be old.
    expect(alertOf([entry('甲', 'error', 'nodes')])).toBeUndefined()
  })

  it('is listed below those that come from elsewhere when it is written in Mio', () => {
    const kinds = ['nodes', 'script', 'subscription', 'nodes', 'script'] as const
    const entries = kinds.map((kind, id) => ({ kind, id }))
    expect(byKind(entries).map(({ id }) => id)).toEqual([2, 1, 4, 0, 3])
    expect(kinds.filter(isRemote)).toEqual(['script', 'subscription', 'script'])
    expect(byKind([{ kind: 'manual' }, { kind: 'remote' }])[0]!.kind).toBe('remote')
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
