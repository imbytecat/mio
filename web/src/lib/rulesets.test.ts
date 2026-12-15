import { describe, expect, it } from 'vitest'

import { readRows, writeRows } from './rules'
import {
  librarySets,
  pruneRuleSets,
  ruleSetIdOf,
  ruleSetName,
  ruleSetNamesInUse,
  ruleSetRef,
  setsByName,
} from './rulesets'
import type { RuleSet } from './types'
import { edit, ensureSeq, parseDoc } from './yaml'

const text = `tun:
  enable: true
  route-exclude-address-set: [lan]
dns:
  nameserver-policy:
    'rule-set:cn,cn-ip': 223.5.5.5
rule-providers:
  cn: {type: http, url: mio://rulesets/a}
  cn-ip: {type: http, url: mio://rulesets/b}
  lan: {type: http, url: mio://rulesets/c}
  off: {type: http, url: mio://rulesets/d}
  gone: {type: http, url: mio://rulesets/e}
  raw: {type: http, behavior: domain, url: https://example.com/list.txt}
rules:
  - RULE-SET,cn,DIRECT
  # - RULE-SET,off,REJECT
  - MATCH,P
`

const set = (id: string, name: string): RuleSet => ({
  id,
  name,
  kind: 'manual',
  behavior: 'domain',
  text: 'example.com',
  created: 0,
  updated: 0,
  state: { status: 'local', count: 1 },
  resolves: false,
  users: [],
})

describe('rule library references', () => {
  it('read the set a rule-provider uses', () => {
    expect(ruleSetRef('a')).toBe('mio://rulesets/a')
    expect(ruleSetIdOf('mio://rulesets/a')).toBe('a')
    expect(ruleSetIdOf('mio://rulesets/a/b')).toBeNull()
    expect(ruleSetIdOf('mio://rulesets/')).toBeNull()
    expect(ruleSetIdOf('https://example.com/a')).toBeNull()
    expect([...librarySets(parseDoc(text))]).toEqual([
      ['cn', 'a'],
      ['cn-ip', 'b'],
      ['lan', 'c'],
      ['off', 'd'],
      ['gone', 'e'],
    ])
  })

  it('find the library sets by the profile name', () => {
    const byName = setsByName(parseDoc(text), [
      set('a', '中国'),
      set('d', '停用的'),
      set('x', '别的'),
    ])
    expect([...byName].map(([name, s]) => [name, s.name])).toEqual([
      ['cn', '中国'],
      ['off', '停用的'],
    ])
  })

  it('see every use: rules turned off, the DNS policy and tun', () => {
    expect([...ruleSetNamesInUse(parseDoc(text))].sort()).toEqual(['cn', 'cn-ip', 'lan', 'off'])
  })

  it('go when nothing uses them, written sets stay', () => {
    const out = edit(text, pruneRuleSets)!
    expect(out).not.toContain('gone')
    expect(out).toContain('  off: {type: http, url: mio://rulesets/d}')
    expect(out).toContain('  raw: {type: http')
    // Without uses left, the block goes too.
    const bare = 'rule-providers:\n  a: {type: http, url: mio://rulesets/a}\nrules:\n  - MATCH,P\n'
    expect(edit(bare, pruneRuleSets)).toBe('rules:\n  - MATCH,P\n')
  })

  it('are added under a name of the profile', () => {
    let names: string[] = []
    const out = edit(text, (d) => {
      names = [ruleSetName(d, { id: 'a', name: '中国' }), ruleSetName(d, { id: 'z', name: 'cn' })]
      const seq = ensureSeq(d, 'rules')
      const rows = readRows(seq)
      rows.unshift({
        kind: 'rule',
        id: 'n',
        raw: 'RULE-SET,cn 2,P',
        note: '',
        index: -1,
        node: null,
      })
      writeRows(seq, rows)
    })!
    expect(names).toEqual(['cn', 'cn 2'])
    expect(out).toContain(
      '  cn 2: {type: http, url: mio://rulesets/z}\nrules:\n  - RULE-SET,cn 2,P\n',
    )
  })
})
