import { describe, it, expect } from 'vitest'

import { providersOf } from '@/components/library/model'
import { edit, parseDoc } from '@/lib/yaml'

import { refinement, setRefinement, describe as describeEdits, exactPattern } from './refinement'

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
      set: { udp: false, tfo: true },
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
  it('excludes only the literal selected name including regexp punctuation', () => {
    const name = '[HK]+ (01) $5.00 ^ % \\ | ? * ' + String.fromCharCode(96)
    const pattern = exactPattern(name)
    expect(pattern).not.toContain(String.fromCharCode(96))
    expect(new RegExp(pattern).test(name)).toBe(true)
    expect(new RegExp(pattern).test(name + ' 2')).toBe(false)
  })
})
