import { describe, it, expect } from 'vitest'

import { edited, providersOf } from '@/components/library/model'
import { exactly } from '@/lib/patterns'
import { edit, parseDoc } from '@/lib/yaml/doc'

import { refinement, setRefinement, settingsText, type RefinementEdits } from './refinement'

const input =
  'proxy-providers:\n  home: { type: http, url: mio://sources/s1, dialer-proxy: jump }\nrules:\n  - MATCH,DIRECT\n'
describe('what a profile does with a source', () => {
  it('round trips filters, explicit off settings and empty replacements', () => {
    const f = {
      ...refinement(),
      filter: 'hk',
      excludeFilter: 'no',
      excludeType: 'http|socks5',
      dialer: 'exit',
      prefix: 'A ',
      suffix: ' ➜',
      set: { ...refinement().set, udp: false, tfo: true },
      renames: [{ pattern: '^free', target: '' }],
    }
    const output = edit(input, (d) => setRefinement(d, 'home', f))!
    const doc = parseDoc(output)
    const p = providersOf(doc)[0]!
    expect(p.id).toBe('s1')
    expect(p.dialer).toBe('exit')
    expect(refinement(p)).toEqual(f)
    expect(settingsText(f)).toBe('筛选、改名、参数、前置代理')
    const reset = edit(output, (d) =>
      setRefinement(d, 'home', { ...refinement(), dialer: 'jump' }),
    )!
    expect(parseDoc(reset).toJS()).toEqual(parseDoc(input).toJS())
    expect(settingsText(refinement())).toBe('')
    // Nodes that are left out one by one are switched off, which filters nothing else.
    const excludeFilter = [exactly('香港 01'), exactly('日本 (2)')].join('`')
    expect(settingsText({ ...refinement(), excludeFilter })).toBe('停用 2 个节点')
    expect(settingsText({ ...refinement(), excludeFilter: excludeFilter + '`试用' })).toBe(
      '筛选、停用 2 个节点',
    )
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
    const [ads, hk, jp] = was.renames
    expect(write({})).toBe(text)
    expect(write({ suffix: ' ➜' })).toBe(
      write({})!.replace('target: 日本}\n', '$&      additional-suffix: " ➜"\n'),
    )
    // An edited rule stays where it is; one that goes takes its comment along.
    expect(write({ renames: [ads!, { ...hk!, target: '港' }, jp!] })).toBe(
      write({})!.replace('target: 香港', 'target: 港'),
    )
    expect(write({ renames: [ads!, jp!] })).toBe(write({})!.replace(/ +- \{pattern: 'HK'.*\n/, ''))
    expect(
      write({ renames: [hk!, jp!, { pattern: 'SG', target: '' }, { pattern: '', target: '' }] }),
    ).toBe(
      write({})!
        .replace(/ +# 去掉广告\n.*免费.*\n/, '')
        .replace(/.*日本}\n/, '$&        - {pattern: SG, target: ""}\n'),
    )
    // Set back to what the library says, one by one or all of it.
    expect(write({ filter: '', set: { udp: undefined } })).not.toMatch(/filter|udp/)
    const more = text.replace('    override:\n', '$&      ip-version: ipv4\n      up: 50 Mbps\n')
    expect(refinement(providersOf(parseDoc(more))[0]).more).toEqual(['ip-version', 'up'])
    expect(edit(more, (d) => setRefinement(d, 'home', { suffix: '!' }))).toContain('up: 50 Mbps')
    expect(edit(more, (d) => setRefinement(d, 'home', refinement()))).toBe(write(refinement()))
    const plain = refinement(providersOf(parseDoc(write(refinement())!))[0])
    expect(plain).toEqual({ ...refinement(), set: refinement().set })
    // What someone else changes meanwhile shows, and stays.
    expect(edited(was, { prefix: 'B', set: { tfo: true } })).toEqual({
      ...was,
      prefix: 'B',
      set: { ...was.set, tfo: true },
    })
  })
})
