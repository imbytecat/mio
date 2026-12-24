import { describe, expect, it } from 'vitest'

import { splitRule } from '@/lib/rules'
import type { RuleSet } from '@/lib/types'
import { edit } from '@/lib/yaml'

import {
  localConditions,
  conditionKey,
  conditionOf,
  newRule,
  queryFor,
  resolves,
  ruleFor,
} from './condition'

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
    expect(conditionOf(splitRule('AND,((DOMAIN,a.com),(NETWORK,udp)),P'), sets)).toEqual({
      type: 'AND',
      code: '((DOMAIN,a.com),(NETWORK,udp))',
    })
    for (const raw of ['RULE-SET,gone,P', 'MATCH,P', 'GEOSITE,,P', 'SUB-RULE,(DOMAIN,a.com),x']) {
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

describe('direct profile rules', () => {
  it('offers exact and suffix matches without persisting a URL path', () => {
    const options = localConditions('https://www.EXAMPLE.com/a?key=1')
    expect(options).toContainEqual({ type: 'DOMAIN', code: 'www.example.com' })
    expect(options).toContainEqual({ type: 'DOMAIN-SUFFIX', code: 'www.example.com' })
    expect(JSON.stringify(options)).not.toContain('key')
  })
  it('normalizes hosts, address ranges, app names and ports', () => {
    for (const [value, type, payload] of [
      ['example.com', 'DOMAIN-SUFFIX', 'example.com'],
      ['192.0.2.1', 'IP-CIDR', '192.0.2.1/32'],
      ['192.0.2.0/24', 'IP-CIDR', '192.0.2.0/24'],
      ['[2001:db8::1]', 'IP-CIDR6', '2001:db8::1/128'],
      ['foo.exe', 'PROCESS-NAME', 'foo.exe'],
      ['/opt/my app', 'PROCESS-PATH', '/opt/my app'],
      ['443', 'DST-PORT', '443'],
    ] as const) {
      const c = localConditions(value)[0]!
      expect(c).toEqual({ type, code: payload })
      const d = edit('rules: []\n', (doc) => {
        const raw = newRule(doc, c, 'DIRECT')
        expect(conditionOf(splitRule(raw), new Map())).toEqual(c)
        expect(raw.endsWith('no-resolve')).toEqual(type.startsWith('IP-'))
      })
      expect(d).not.toContain('rule-providers')
    }
  })
  it('takes conditions of every type as they are written in rules', () => {
    for (const [typed, type, code] of [
      ['DOMAIN-REGEX,^ad{1,2}\\.', 'DOMAIN-REGEX', '^ad{1,2}\\.'],
      ['src-ip-cidr, 192.168.1.0/24', 'SRC-IP-CIDR', '192.168.1.0/24'],
      ['IP-ASN,13335,Proxy,no-resolve', 'IP-ASN', '13335'],
      ['AND,((DOMAIN,a.com),(NETWORK,udp)),REJECT', 'AND', '((DOMAIN,a.com),(NETWORK,udp))'],
      ['DOMAIN,example.com,P', 'DOMAIN', 'example.com'],
    ] as const) {
      expect(localConditions(typed), typed).toEqual([{ type, code }])
      const again = localConditions(queryFor({ type, code }))
      expect(again, typed).toContainEqual({ type, code })
    }
    expect(queryFor({ type: 'DOMAIN', code: 'a.com' })).toBe('a.com')
    expect(queryFor({ type: 'GEOIP', code: 'CN' })).toBe('CN')
    expect(resolves({ type: 'IP-ASN', code: '13335' })).toBe(true)
    expect(resolves({ type: 'SRC-IP-CIDR', code: '10.0.0.0/8' })).toBe(false)
  })
  it('rejects rule separators, multiline values and malformed networks', () => {
    for (const value of [
      'x,y',
      'MATCH,P',
      'RULE-SET,ads,P',
      'AND,x',
      'x\ny',
      '999.0.0.0',
      '192.0.2.1/33',
      '2001:db8::1/129',
      '::a::b',
    ])
      expect(localConditions(value)).toEqual([])
  })
})
