import { describe, expect, it } from 'vitest'

import { splitRule } from '@/lib/rules'
import type { ConvertedRule, RuleSet } from '@/lib/types'
import { edit } from '@/lib/yaml/doc'

import {
  conditionKey,
  conditionOf,
  findIPs,
  geoHint,
  guesses,
  isLine,
  newRule,
  queryFor,
  readingOf,
  resolves,
  ruleFor,
  type Condition,
} from './condition'

const set = (id: string, key: string, name: string, ip: boolean): RuleSet => ({
  id,
  key,
  name,
  kind: 'manual',
  text: ip ? '10.0.0.0/8' : '+.google.com',
  rev: 1,
  created: 0,
  updated: 0,
  state: { status: 'local', count: 1 },
  resolves: ip,
  users: [],
})
const lan = set('a', 'lan', '内网', true)
const google = set('b', 'google', '谷歌', false)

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
        ruleFor(d, { type: 'RULE-SET', set: lan }, 'P', false),
        // A whole rule is what someone wrote.
        newRule(d, { type: 'RULE-SET', set: lan, params: [] }, 'P'),
        newRule(d, { type: 'GEOIP', code: 'CN', params: ['no-resolve'] }, 'P'),
        // What a rule said stays, even where nothing would be looked up.
        ruleFor(d, { type: 'RULE-SET', set: google }, 'P', true, ['no-resolve']),
      ]
    })!
    expect(rules).toEqual([
      'RULE-SET,lan,DIRECT,no-resolve',
      'RULE-SET,google,P',
      'RULE-SET,lan,P',
      'RULE-SET,lan,P',
      'GEOIP,CN,P,no-resolve',
      'RULE-SET,google,P,no-resolve',
    ])
    expect(out).toContain(
      'rule-providers:\n  lan: { type: http, url: mio://rulesets/a }\n  google: { type: http, url: mio://rulesets/b }\n',
    )
  })
})

describe('conditions on where connections come from', () => {
  const sets = new Map([['内网', lan]])
  const from = { type: 'GEOIP', code: 'CN', src: true } as const

  it('are others than those on where they go', () => {
    expect(conditionOf(splitRule('GEOIP,CN,P,src'), sets)).toEqual(from)
    expect(conditionOf(splitRule('RULE-SET,内网,P,src'), sets)).toEqual({
      type: 'RULE-SET',
      set: lan,
      src: true,
    })
    expect(conditionKey(from)).not.toBe(conditionKey({ type: 'GEOIP', code: 'CN' }))
    // Nothing has to be looked up for them.
    expect(resolves(from)).toBe(false)
    expect(resolves({ type: 'RULE-SET', set: lan, src: true })).toBe(false)
  })

  it('keep that in rules, and lose it with the condition', () => {
    edit('rules: []\n', (d) => {
      const rule = (c: Condition, noResolve: boolean, params: string[]) =>
        ruleFor(d, c, 'P', noResolve, params)
      expect(rule(from, false, ['src'])).toBe('GEOIP,CN,P,src')
      expect(rule(from, false, ['no-resolve'])).toBe('GEOIP,CN,P,src')
      expect(rule(from, true, ['x', 'src', 'y'])).toBe('GEOIP,CN,P,src,no-resolve')
      expect(rule({ type: 'GEOIP', code: 'US' }, true, ['src'])).toBe('GEOIP,US,P,no-resolve')
      expect(newRule(d, from, 'P')).toBe('GEOIP,CN,P,src')
    })
  })

  it('are found again by what is typed for them', () => {
    for (const [c, typed] of [
      [from, 'GEOIP,CN,src'],
      [{ type: 'RULE-SET', set: lan, src: true }, 'RULE-SET,lan,src'],
      [{ type: 'DOMAIN', code: 'a.com' }, 'a.com'],
      [{ type: 'GEOIP', code: 'CN' }, 'CN'],
      [{ type: 'DOMAIN-REGEX', code: '^ad{1,2}\\.' }, 'DOMAIN-REGEX,^ad{1,2}\\.'],
      [{ type: 'DOMAIN-KEYWORD', code: 'a|b' }, 'DOMAIN-KEYWORD,a|b'],
    ] as const) {
      expect(queryFor(c)).toBe(typed)
      expect(isLine(typed), typed).toBe(typed.includes(','))
    }
  })

  it('are several when there are several names', () => {
    for (const text of [
      'a.com b.com',
      'a.com; +.b.com',
      '10.0.0.0/8 ::1',
      '例子.中国、a.com',
      'a。com　b．com',
    ])
      expect(isLine(text), text).toBe(true)
    for (const text of ['a.com', 'a.com b', 'Some App', 'Sync 1.2.exe', '/a.b /c.d', 'a.com '])
      expect(isLine(text), text).toBe(false)
  })
})

describe('categories of the Geo databases', () => {
  it('are found by code and by name', () => {
    const regions = ['HK', 'JP', 'US']
    expect(findIPs('', regions)).toEqual(['CN', 'LAN'])
    expect(findIPs('日本', regions)).toEqual(['JP'])
    expect(findIPs('jp', [])).toEqual(['JP'])
    expect(findIPs('中国', regions)).toEqual(['CN'])
    expect(findIPs('Netflix', regions)).toEqual(['netflix'])
    // No region has this code.
    expect(findIPs('qq', regions)).toEqual([])
  })

  it('say what they hold', () => {
    expect(geoHint('GEOSITE', 'CN')).toBe('中国大陆的网站')
    expect(geoHint('GEOIP', 'cn')).toBe('中国大陆的 IP')
    expect(geoHint('GEOIP', 'HK')).toBe('香港的 IP')
    expect(geoHint('GEOIP', 'telegram')).toBe('这项服务的 IP')
    expect(geoHint('GEOIP', 'qq')).toBeUndefined()
    expect(geoHint('GEOSITE', 'netflix')).toBeUndefined()
  })
})

describe('names and addresses', () => {
  it('come to the site and the host of a page', () => {
    for (const [page, site, host] of [
      ['https://www.EXAMPLE.com/a,b?key=1', 'example.com', 'www.example.com'],
      ['http://example.com./', 'example.com', 'example.com'],
      ['https://a.b.example.com.cn:8443/', 'example.com.cn', 'a.b.example.com.cn'],
      ['https://www.gov.cn/', 'www.gov.cn', 'www.gov.cn'],
      ['https://www.go.com/', 'go.com', 'www.go.com'],
      ['https://t.co/x', 't.co', 't.co'],
      ['https://cafe.de/', 'cafe.de', 'cafe.de'],
      ['http://nas/', 'nas', 'nas'],
    ])
      expect(guesses(page!), page).toEqual([
        { type: 'DOMAIN-SUFFIX', code: site },
        { type: 'DOMAIN', code: host },
      ])
    expect(guesses('http://192.0.2.1:8080/')).toEqual([{ type: 'IP-CIDR', code: '192.0.2.1/32' }])
    expect(guesses('https://')).toEqual([])
  })

  it('come to hosts, address ranges, app names and ports', () => {
    for (const [value, type, code] of [
      ['example.com', 'DOMAIN-SUFFIX', 'example.com'],
      ['+.example.com', 'DOMAIN-SUFFIX', 'example.com'],
      ['192.0.2.1', 'IP-CIDR', '192.0.2.1/32'],
      ['192.0.2.0/24', 'IP-CIDR', '192.0.2.0/24'],
      ['[2001:db8::1]', 'IP-CIDR6', '2001:db8::1/128'],
      ['foo.exe', 'PROCESS-NAME', 'foo.exe'],
      ['/opt/my app', 'PROCESS-PATH', '/opt/my app'],
      ['C:\\my app', 'PROCESS-PATH', 'C:\\my app'],
      ['443', 'DST-PORT', '443'],
      ['80/8000-9000', 'DST-PORT', '80/8000-9000'],
      ['geolocation-!cn', 'DOMAIN-KEYWORD', 'geolocation-!cn'],
      // A word is no domain, unless it says so.
      ['netflix', 'DOMAIN-KEYWORD', 'netflix'],
      ['+.lan', 'DOMAIN-SUFFIX', 'lan'],
      // As an input method writes them.
      ['example。com', 'DOMAIN-SUFFIX', 'example.com'],
      ['例子。中国', 'DOMAIN-SUFFIX', '例子.中国'],
      ['１０。０。０。０／８', 'IP-CIDR', '10.0.0.0/8'],
    ] as const) {
      const [first] = guesses(value)
      expect(first, value).toEqual({ type, code })
      expect(isLine(value), value).toBe(false)
      const written = edit('rules: []\n', (doc) => {
        const raw = newRule(doc, first!, 'DIRECT')
        expect(conditionOf(splitRule(raw), new Map())).toEqual(first)
        expect(raw.endsWith('no-resolve')).toBe(type.startsWith('IP-'))
      })
      expect(written).not.toContain('rule-providers')
    }
  })

  it('are not found in what is none', () => {
    for (const value of [
      '999.0.0.0',
      '192.0.2.1/33',
      '2001:db8::1/129',
      '::a::b',
      'a.com/x',
      '192.0.2.1-192.0.2.9',
      'x\ny',
    ])
      expect(guesses(value), value).toEqual([])
    // An address is no name, whatever is wrong with it.
    expect(guesses('nas.1').map((o) => o.type)).toEqual(['DOMAIN-KEYWORD', 'PROCESS-NAME'])
  })
})

describe('lines', () => {
  it('go to the server, and what is still being typed does not', () => {
    for (const line of [
      'DOMAIN,a.com',
      'DOMAIN，a.com',
      '- a.com',
      '||ads.example^',
      'full:a.com',
      'a.com:443',
      '{"domain":"a.com"}',
      'x,y',
      '192.0.2.1-192.0.2.9',
    ])
      expect(isLine(line), line).toBe(true)
    for (const text of [
      '',
      'DOMAIN',
      '-',
      'a b',
      '1.2.3',
      '1.2.3.0/',
      '2001:',
      '[2001:db8',
      'a.com/x',
    ])
      expect(isLine(text), text).toBe(false)
  })

  const plain = { options: [], outbound: '', builtin: '', note: '', disabled: false }
  const line = (type: string, value: string, more: Partial<ConvertedRule> = {}): ConvertedRule => ({
    ...plain,
    type,
    value,
    ...more,
  })
  const read = (rules: ConvertedRule[], group = {}) =>
    readingOf(
      { parts: [{ group: '', note: '', disabled: false, ...group, rules }], skipped: [] },
      {
        outbounds: new Set(['代理', 'REJECT', 'DIRECT', 'reject-200']),
        sets: new Map([
          ['google', google],
          ['https://example.com/lan.txt', lan],
        ]),
      },
    )

  it('say where to go when there is such an outbound', () => {
    const to = (outbound: string, builtin = '') =>
      read([line('DOMAIN', 'a.com', { outbound, builtin })]).parts[0]!.rules[0]!.outbound
    expect(to('代理')).toBe('代理')
    // Another app's name for one Mihomo has, unless something here goes by it.
    expect(to('reject-img', 'REJECT')).toBe('REJECT')
    expect(to('reject-200', 'REJECT')).toBe('reject-200')
    expect(to('没有的')).toBe('没有的')
    expect(to('')).toBeUndefined()
  })

  it('are whole rules when they have an outbound or options', () => {
    expect(
      read([
        line('GEOIP', 'CN'),
        line('GEOIP', 'CN', { outbound: '代理', note: '国内', disabled: true }),
        line('IP-CIDR', '10.0.0.0/8', { options: ['no-resolve'] }),
        line('IP-CIDR', '10.0.0.0/8', { options: ['src'] }),
      ]).parts,
    ).toEqual([
      {
        rules: [
          { type: 'GEOIP', code: 'CN' },
          {
            type: 'GEOIP',
            code: 'CN',
            outbound: '代理',
            params: [],
            note: '国内',
            disabled: true,
          },
          { type: 'IP-CIDR', code: '10.0.0.0/8', params: ['no-resolve'] },
          { type: 'IP-CIDR', code: '10.0.0.0/8', src: true, params: ['src'] },
        ],
      },
    ])
  })

  it('find sets by their name here or their address, and say which are missing', () => {
    const { parts, skipped } = read(
      [
        line('RULE-SET', 'google', { outbound: '代理' }),
        line('RULE-SET', 'https://example.com/lan.txt', { options: ['no-resolve'] }),
        line('RULE-SET', '没有的', { outbound: '代理', options: ['no-resolve'] }),
      ],
      { group: '国内', note: '说明', disabled: true },
    )
    expect(parts).toEqual([
      {
        group: { name: '国内', note: '说明', disabled: true },
        rules: [
          { type: 'RULE-SET', set: google, outbound: '代理', params: [] },
          { type: 'RULE-SET', set: lan, params: ['no-resolve'] },
        ],
      },
    ])
    expect(skipped).toEqual([
      {
        kind: 'unsupported',
        reason: '规则集不在规则库中',
        count: 1,
        lines: ['RULE-SET,没有的,代理,no-resolve'],
      },
    ])
    expect(read([line('RULE-SET', '没有的')]).parts).toEqual([])
  })
})
