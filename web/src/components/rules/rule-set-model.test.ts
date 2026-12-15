import { describe, expect, it } from 'vitest'

import {
  betterBehavior,
  isBehavior,
  payloadLines,
  previewProvider,
  skippedLines,
} from './rule-set-model'

describe('payloadLines', () => {
  it('drops blank lines and surrounding spaces', () => {
    expect(payloadLines('  +.a.com \n\n\tDOMAIN,b.com\n  ')).toEqual(['+.a.com', 'DOMAIN,b.com'])
    expect(payloadLines('')).toEqual([])
  })
})

describe('previewProvider', () => {
  const saved = {
    type: 'http',
    behavior: 'domain',
    url: 'https://old.example/a.list',
    header: { 'User-Agent': ['x'] },
    interval: 86400,
  }
  it('keeps saved settings the form does not edit', () => {
    expect(
      previewProvider(saved, {
        kind: 'http',
        behavior: 'classical',
        url: ' https://new.example/b.list ',
        payload: 'ignored',
      }),
    ).toEqual({
      type: 'http',
      behavior: 'classical',
      url: 'https://new.example/b.list',
      header: { 'User-Agent': ['x'] },
      interval: 86400,
    })
  })
  it('switches to inline content', () => {
    const p = previewProvider(saved, {
      kind: 'inline',
      behavior: 'domain',
      url: 'https://new.example',
      payload: 'a.com\n\nb.com',
    })
    expect(p['url']).toBeUndefined()
    expect(p).toMatchObject({ type: 'inline', payload: ['a.com', 'b.com'] })
  })
  it('works for a new set', () => {
    expect(
      previewProvider(undefined, {
        kind: 'inline',
        behavior: 'ipcidr',
        url: '',
        payload: '1.1.1.1',
      }),
    ).toEqual({ type: 'inline', behavior: 'ipcidr', payload: ['1.1.1.1'] })
  })
})

describe('betterBehavior', () => {
  it('suggests the behavior that uses more lines', () => {
    const view = { fit: 'classical' as const, keeps: { domain: 33, ipcidr: 1119, classical: 1157 } }
    expect(betterBehavior(view, 'domain')).toEqual({ behavior: 'classical', gain: 1124 })
    expect(betterBehavior(view, 'classical')).toBeNull()
  })
  it('stays quiet on a tie or without a fit', () => {
    expect(
      betterBehavior({ fit: 'domain', keeps: { domain: 5, classical: 5 } }, 'classical'),
    ).toBeNull()
    expect(betterBehavior({ keeps: {} }, 'domain')).toBeNull()
  })
})

describe('helpers', () => {
  it('recognizes behaviors', () => {
    expect(isBehavior('ipcidr')).toBe(true)
    expect(isBehavior('rules')).toBe(false)
  })
  it('sums skipped lines', () => {
    const group = (count: number) => ({ kind: 'invalid' as const, reason: 'x', count, lines: [] })
    expect(skippedLines({ skipped: [group(2), group(3)] })).toBe(5)
    expect(skippedLines({ skipped: [] })).toBe(0)
  })
})
