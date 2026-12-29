import { describe, expect, it } from 'vitest'

import { exactly, onlyName, partsOf, singledOut, toggle, typedIn, withTyped } from './patterns'

describe('filters', () => {
  it('add and remove one expression', () => {
    expect(partsOf('')).toEqual([])
    expect(toggle('', '香港')).toBe('香港')
    expect(toggle('香港', '日本')).toBe('香港`日本')
    expect(toggle('香港`日本', '香港')).toBe('日本')
    expect(toggle('(?i)hk', '日本')).toBe('(?i)hk`日本')
  })

  it('tell what was typed from what has a chip', () => {
    const known = new Set(['香港', '日本'])
    expect(typedIn('香港`IPLC`日本', known)).toBe('IPLC')
    expect(typedIn('香港', known)).toBe('')
    // Typing leaves the chips and their order alone.
    expect(withTyped('香港`IPLC`日本', 'IPLC|IEPL', known)).toBe('香港`IPLC|IEPL`日本')
    expect(withTyped('香港`IPLC`日本', '', known)).toBe('香港`日本')
    expect(withTyped('香港`日本', 'x', known)).toBe('香港`日本`x')
    expect(withTyped('a`香港`b', 'c`d', known)).toBe('c`d`香港')
    expect(withTyped('', 'x', known)).toBe('x')
  })

  it('match one name only, whatever is in it', () => {
    const name = '[HK]+ (01) $5.00 ^ % \\ | ? * `'
    const pattern = exactly(name)
    // Agents have the server write the same, see TestSingle.
    expect(pattern).toBe(String.raw`^\[HK\]\+ \(01\) \$5\.00 \^ % \\ \| \? \* \x60$`)
    expect(new RegExp(pattern).test(name)).toBe(true)
    expect(new RegExp(pattern).test(`${name} 2`)).toBe(false)
    expect(onlyName(pattern)).toBe(name)
  })

  it('tell what is for one name from what may find others', () => {
    for (const pattern of [
      '香港',
      '^香港',
      '香港$',
      '^香港.*$',
      '^香港|日本$',
      '^\\d$',
      '^a\\$',
      '^',
      '',
    ])
      expect(onlyName(pattern), pattern).toBeNull()
    expect(singledOut('剩余|到期`^香港 01$`HK`^日本 \\(1\\)$')).toEqual({
      single: ['^香港 01$', '^日本 \\(1\\)$'],
      others: ['剩余|到期', 'HK'],
    })
    expect(singledOut('')).toEqual({ single: [], others: [] })
  })
})
