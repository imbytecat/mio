import { describe, expect, it } from 'vitest'

import { ensureSeq } from './config'
import { newRuleItem, readRules, writeRules } from './rules'
import {
  librarySets,
  pruneRuleSets,
  renameRuleSets,
  ruleSetIdOf,
  ruleSetKey,
  ruleSetRef,
  ruleSetsInUse,
  setsByKey,
  setsIn,
} from './rulesets'
import type { RuleSet } from './types'
import { edit, parseDoc } from './yaml/doc'

const text = `tun:
  enable: true
  route-exclude-address-set: [lan]
sub-rules:
  x: ["OR,((RULE-SET,sub),(NETWORK,udp)),P", {rule: "MATCH,P", note: "RULE-SET,raw,P"}]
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
  key: id,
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

  it('find the library sets by the keys of the profile', () => {
    const byKey = setsByKey(parseDoc(text), [
      set('a', '中国'),
      set('d', '停用的'),
      set('x', '别的'),
    ])
    expect([...byKey].map(([key, s]) => [key, s.name])).toEqual([
      ['cn', '中国'],
      ['off', '停用的'],
    ])
  })

  it('see every use: rules turned off, sub-rules, the DNS policy and TUN', () => {
    expect([...ruleSetsInUse(parseDoc(text))].sort()).toEqual(['cn', 'cn-ip', 'lan', 'off', 'sub'])
  })

  it('are read from rules, whatever they are called', () => {
    for (const [rule, ...sets] of [
      ['RULE-SET,cn,P', 'cn'],
      ['rule-set , 广告 (2) ,P', '广告 (2)'],
      ['RULE-SET,:),P', ':)'],
      ['AND,((RULE-SET,广告 (2)),(NOT,((RULE-SET, lan )))),P', '广告 (2)', 'lan'],
      ['SUB-RULE,(RULE-SET,cn),x', 'cn'],
      ['RULE-SET', undefined],
      ['RULE-SET,', undefined],
      ['DOMAIN,RULE-SET,cn', undefined],
      ['DOMAIN-REGEX,(rule-set,)a,P', undefined],
      ['DOMAIN,a.com,RULE-SET', undefined],
    ] as const)
      expect(setsIn(rule), rule).toEqual(sets.filter(Boolean))
  })

  it('may be under other keys, for everything that names them', () => {
    const renamed = (...keys: [string, string][]) =>
      edit(text, (d, shared) => renameRuleSets(d, shared, new Map(keys)))!
    expect(renamed(['cn', 'cn-ip'], ['cn-ip', 'cn'], ['lan', 'home'], ['off', '停用'])).toBe(
      text
        .replace('[lan]', '[home]')
        .replace("'rule-set:cn,cn-ip'", 'rule-set:cn-ip,cn')
        .replace('  cn: {', '  X: {')
        .replace('  cn-ip: {', '  cn: {')
        .replace('  X: {', '  cn-ip: {')
        .replace('  lan: {', '  home: {')
        .replace('  off: {', '  停用: {')
        .replace('RULE-SET,cn,', 'RULE-SET,cn-ip,')
        .replace('RULE-SET,off,', 'RULE-SET,停用,'),
    )
    expect(renamed(['sub', 'other'])).toBe(text.replace('RULE-SET,sub', 'RULE-SET,other'))
    expect(renamed(['nothing', 'else'])).toBe(text)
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

  it('are added under their ID, unless it is taken', () => {
    let keys: string[] = []
    const out = edit(text, (d) => {
      keys = [
        ruleSetKey(d, { id: 'a', key: 'china' }),
        ruleSetKey(d, { id: 'y', key: 'new' }),
        ruleSetKey(d, { id: 'z', key: 'cn' }),
      ]
      const seq = ensureSeq(d, 'rules')
      writeRules(seq, [newRuleItem('RULE-SET,cn-2,P'), ...readRules(seq)])
    })!
    expect(keys).toEqual(['cn', 'new', 'cn-2'])
    expect(out).toContain(
      '  new: {type: http, url: mio://rulesets/y}\n  cn-2: {type: http, url: mio://rulesets/z}\nrules:\n  - RULE-SET,cn-2,P\n',
    )
  })
})
