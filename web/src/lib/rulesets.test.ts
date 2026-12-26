import { describe, expect, it } from 'vitest'

import { edit, ensureSeq } from './config'
import { newRuleItem, readRules, writeRules } from './rules'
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
import { parseDoc } from './yaml/doc'

const text = `mihomo:
  tun:
    enable: true
    route-exclude-address-set: [lan]
  sub-rules:
    x: ["OR,((RULE-SET,sub),(NETWORK,udp)),P"]
sing-box:
  route:
    +rules:
      - {rule_set: sb, outbound: P}
      - {rule_set: [sb-1, sb-2], outbound: P}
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
  # - RULE-SET,gone,REJECT
  - name: 广告
    rules:
      - rule: RULE-SET,off,REJECT
        note: 不用 RULE-SET,raw 了
        disabled: true
  - MATCH,P
`

const set = (id: string, name: string): RuleSet => ({
  id,
  name,
  kind: 'manual',
  text: 'example.com',
  rev: 1,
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

  it('see every use: rules turned off, the DNS policy and what single clients get', () => {
    expect([...ruleSetNamesInUse(parseDoc(text))].sort()).toEqual([
      'cn',
      'cn-ip',
      'lan',
      'off',
      'sb',
      'sb-1',
      'sb-2',
      'sub',
    ])
  })

  it('go when nothing uses them any more, written sets stay', () => {
    const prune = (from: string, ...used: string[]) =>
      edit(from, (d) => pruneRuleSets(d, new Set(used)))!
    const out = prune(text, 'gone', 'off', 'raw')
    expect(out).not.toContain('  gone: ')
    expect(out).toContain('  off: {type: http, url: mio://rulesets/d}')
    expect(out).toContain('  raw: {type: http')
    expect(prune(text, 'off')).toContain('  gone: ')
    // Without uses left, the block goes too.
    const bare = 'rule-providers:\n  a: {type: http, url: mio://rulesets/a}\nrules:\n  - MATCH,P\n'
    expect(prune(bare, 'a')).toBe('rules:\n  - MATCH,P\n')
    // One that had none is none of our business.
    for (const block of ['rule-providers: {} # 以后再加\n', 'rule-providers:\n  # a: {}\n']) {
      const text = `${block}rules:\n  - MATCH,P\n`
      expect(prune(text, 'a')).toBe(text)
    }
  })

  it('are added under a name of the profile', () => {
    let names: string[] = []
    const out = edit(text, (d) => {
      names = [ruleSetName(d, { id: 'a', name: '中国' }), ruleSetName(d, { id: 'z', name: 'cn' })]
      const seq = ensureSeq(d, 'rules')
      writeRules(seq, [newRuleItem('RULE-SET,cn 2,P'), ...readRules(seq)])
    })!
    expect(names).toEqual(['cn', 'cn 2'])
    expect(out).toContain(
      '  cn 2: {type: http, url: mio://rulesets/z}\nrules:\n  - RULE-SET,cn 2,P\n',
    )
  })
})
