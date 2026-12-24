import { describe, it, expect } from 'vitest'

import { providersOf } from '@/components/library/model'
import { edit, parseDoc } from '@/lib/yaml'

import {
  describe as describeEdits,
  exactPattern,
  refined,
  refinement,
  setRefinement,
  type RefinementEdits,
} from './refinement'

const input =
  'proxy-providers:\n  home: { type: http, url: mio://sources/s1, dialer-proxy: jump }\nrules:\n  - MATCH,DIRECT\n'
describe('local source settings', () => {
  it('round trips filters, explicit off settings and empty replacements, without touching the dialer', () => {
    const f = {
      ...refinement(),
      filter: 'hk',
      exclude: 'no',
      types: 'http|socks5',
      prefix: 'A ',
      suffix: ' ➜',
      set: { ...refinement().set, udp: false, tfo: true },
      rename: [{ pattern: '^free', target: '' }],
    }
    const output = edit(input, (d) => setRefinement(d, 'home', f))!
    const doc = parseDoc(output)
    const p = providersOf(doc)[0]!
    expect(p.id).toBe('s1')
    expect(p.dialer).toBe('jump')
    expect(refinement(p)).toEqual(f)
    expect(describeEdits(f)).toContain('已筛选')
    const reset = edit(output, (d) => setRefinement(d, 'home', refinement()))!
    expect(parseDoc(reset).toJS()).toEqual(parseDoc(input).toJS())
    expect(describeEdits(refinement())).toBe('')
  })
  it('writes what was changed and leaves the rest as it is', () => {
    const text = `proxy-providers:
  home:
    type: http
    url: mio://sources/s1
    filter: "港 "   # 只要香港
    override:
      # 游戏要用
      udp: "true"
      additional-prefix: 'A | '
      proxy-name:
        # 去掉广告
        - {pattern: "免费", target: ""}
        - {pattern: 'HK', target: 香港} # 换成中文
        - {pattern: 'JP', target: 日本}
`
    const write = (edits: RefinementEdits) => edit(text, (d) => setRefinement(d, 'home', edits))
    const was = refinement(providersOf(parseDoc(text))[0])
    const [ads, hk, jp] = was.rename
    expect(write({})).toBe(text.replace('   # 只要', ' # 只要'))
    expect(write({ suffix: ' ➜' })).toBe(
      write({})!.replace('target: 日本}\n', '$&      additional-suffix: " ➜"\n'),
    )
    // An edited rule stays where it is; one that goes takes its comment along.
    expect(write({ rename: [ads!, { ...hk!, target: '港' }, jp!] })).toBe(
      write({})!.replace('target: 香港', 'target: 港'),
    )
    expect(write({ rename: [ads!, jp!] })).toBe(write({})!.replace(/ +- \{pattern: 'HK'.*\n/, ''))
    expect(
      write({ rename: [hk!, jp!, { pattern: 'SG', target: '' }, { pattern: '', target: '' }] }),
    ).toBe(
      write({})!
        .replace(/ +# 去掉广告\n.*免费.*\n/, '')
        .replace(/.*日本}\n/, '$&        - {pattern: SG, target: ""}\n'),
    )
    // Set back to what the library says, one by one or all of it.
    expect(write({ filter: '', set: { udp: undefined } })).not.toMatch(/filter|udp/)
    const plain = refinement(providersOf(parseDoc(write(refinement())!))[0])
    expect(plain).toEqual({ ...refinement(), set: refinement().set })
    // What someone else changes meanwhile shows, and stays.
    expect(refined(was, { prefix: 'B', set: { tfo: true } })).toEqual({
      ...was,
      prefix: 'B',
      set: { ...was.set, tfo: true },
    })
  })
  it('excludes only the literal selected name including regexp punctuation', () => {
    const name = '[HK]+ (01) $5.00 ^ % \\ | ? * ' + String.fromCharCode(96)
    const pattern = exactPattern(name)
    expect(pattern).not.toContain(String.fromCharCode(96))
    expect(new RegExp(pattern).test(name)).toBe(true)
    expect(new RegExp(pattern).test(name + ' 2')).toBe(false)
  })
})
