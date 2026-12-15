import { describe, expect, it } from 'vitest'

import { splitRule } from '@/lib/rules'
import type { RuleSet } from '@/lib/types'
import { edit } from '@/lib/yaml'

import { conditionKey, conditionOf, newRule, resolves, ruleFor } from './condition'

const set = (id: string, name: string, ip: boolean): RuleSet => ({
  id,
  name,
  kind: 'manual',
  behavior: ip ? 'ipcidr' : 'domain',
  text: ip ? '10.0.0.0/8' : '+.google.com',
  created: 0,
  updated: 0,
  state: { status: 'local', count: 1 },
  resolves: ip,
  users: [],
})
const lan = set('lan', '内网', true)
const google = set('g', '谷歌', false)

describe('conditions', () => {
  it('are read from rules', () => {
    const sets = new Map([['google', google]])
    expect(conditionOf(splitRule('RULE-SET,google,P'), sets)).toEqual({
      type: 'RULE-SET',
      set: google,
    })
    expect(conditionOf(splitRule('GEOSITE,cn,DIRECT'), sets)).toEqual({
      type: 'GEOSITE',
      code: 'cn',
    })
    expect(conditionOf(splitRule('GEOIP,CN,DIRECT,no-resolve'), sets)).toEqual({
      type: 'GEOIP',
      code: 'CN',
    })
    for (const raw of ['RULE-SET,gone,P', 'MATCH,P', 'DOMAIN,a.com,P', 'GEOSITE,,P']) {
      expect(conditionOf(splitRule(raw), sets), raw).toBeNull()
    }
  })

  it('know what needs a DNS query', () => {
    expect(resolves({ type: 'RULE-SET', set: lan })).toBe(true)
    expect(resolves({ type: 'RULE-SET', set: google })).toBe(false)
    expect(resolves({ type: 'GEOIP', code: 'CN' })).toBe(true)
    expect(resolves({ type: 'GEOSITE', code: 'cn' })).toBe(false)
    expect(conditionKey({ type: 'GEOSITE', code: 'CN' })).toBe(
      conditionKey({ type: 'GEOSITE', code: 'cn' }),
    )
  })

  it('become rules, with the rule-provider a set needs', () => {
    let rules: string[] = []
    const out = edit('rules:\n  - MATCH,P\n', (d) => {
      rules = [
        newRule(d, { type: 'RULE-SET', set: lan }, 'DIRECT'),
        newRule(d, { type: 'RULE-SET', set: google }, 'P'),
        ruleFor(d, { type: 'GEOIP', code: 'CN' }, 'DIRECT', false, ['no-resolve', 'src']),
        ruleFor(d, { type: 'RULE-SET', set: lan }, 'P', false),
      ]
    })!
    expect(rules).toEqual([
      'RULE-SET,内网,DIRECT,no-resolve',
      'RULE-SET,谷歌,P',
      'GEOIP,CN,DIRECT,src',
      'RULE-SET,内网,P',
    ])
    expect(out).toContain(
      'rule-providers:\n  内网: { type: http, url: mio://rulesets/lan }\n  谷歌: { type: http, url: mio://rulesets/g }\n',
    )
  })
})
