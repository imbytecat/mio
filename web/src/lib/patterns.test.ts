import { describe, expect, it } from 'vitest'

import {
  choose,
  exactly,
  onlyName,
  partsOf,
  singledOut,
  toggle,
  typedIn,
  withTyped,
  wordsOf,
} from './patterns'

/** Some of the regions as the server has them. */
const HK = {
  name: '香港',
  pattern: '🇭🇰|香港|[广深沪京莞]港|Hong ?[Kk]ong|HONG ?KONG|(?<![A-Za-z])(?:HK|HKG)(?![A-Za-z])',
}
const DE = {
  name: '德国',
  pattern:
    '🇩🇪|德国|德國|法兰克福|Germany|Deutschland|Frankfurt|GERMANY|DEUTSCHLAND|FRANKFURT|(?<![A-Za-z])(?:DE|DEU)(?![A-Za-z])',
}
const MO = {
  name: '澳门',
  pattern: '🇲🇴|澳门|澳門|Maca[uo]|MACA[UO]|(?<![A-Za-z])(?:MO)(?![A-Za-z])',
}
const CN = {
  name: '中国',
  pattern:
    '🇨🇳(?<!^(?=.*(?:[香台澳]|Hong|(?:HK|TW)(?![A-Za-z]))).*)|回国|中国(?![-_ (（]*(?:[香台澳]|移动))|China(?![-_ (（]*(?:Mobile|HK))|(?<![A-Za-z])(?:CN(?!2|[-_ (（]*(?:HK|TW))|CHN)(?![A-Za-z])',
}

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

  it('tell the words an expression looks for', () => {
    expect(wordsOf(MO.pattern)).toEqual(['🇲🇴', '澳门', '澳門', 'macau', 'macao', 'mo'])
    expect(wordsOf(HK.pattern)).toEqual([
      '🇭🇰',
      '香港',
      '广港',
      '深港',
      '沪港',
      '京港',
      '莞港',
      'hongkong',
      'hk',
      'hkg',
    ])
    // What must not be around them is not among them.
    expect(wordsOf(CN.pattern)).toEqual(['🇨🇳', '回国', '中国', 'china', 'cn', 'chn'])
    expect(wordsOf(String.raw`(?i)(新|sg)|\bHong\s*Kong\b|(?i:tw)`)).toEqual([
      '新',
      'sg',
      'hongkong',
      'tw',
    ])
  })

  it('take a chip in place of what was written for the same', () => {
    expect(choose('', DE)).toBe(DE.pattern)
    expect(choose('IPLC', DE)).toBe(`IPLC\`${DE.pattern}`)
    for (const same of [
      '德国',
      'DE',
      '🇩🇪|德国|German|Deutschland|(?<![A-Za-z])(?:DE|DEU)(?![A-Za-z])',
      '(?i)德|de|germany',
    ])
      expect(choose(`a\`${same}\`b`, DE), same).toBe(`a\`${DE.pattern}\`b`)
    expect(choose('(?i)港|hk|hongkong|hong kong', HK)).toBe(HK.pattern)
    expect(choose(`德国\`${HK.pattern}\`DE`, DE)).toBe(`${DE.pattern}\`${HK.pattern}`)
  })

  it('keep what finds others beside a chip, or fewer', () => {
    for (const other of [
      '国',
      '德',
      '德国|专线',
      '^德国',
      '德国 01',
      '^德国 01$',
      '德国.*IPLC',
      '德国|法国',
      HK.pattern,
    ])
      expect(choose(other, DE), other).toBe(`${other}\`${DE.pattern}`)
    expect(choose('澳', MO)).toBe(`澳\`${MO.pattern}`)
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
