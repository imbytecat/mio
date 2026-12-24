import { describe, expect, it } from 'vitest'

import { referencesTo, renameOutbound } from './refs'
import { newRuleItem, readRules, splitRule, withTarget, writeRules } from './rules'
import { edit, ensureMap, ensureSeq, findNamed, parseDoc, seqOf, setValue } from './yaml'

const sample = `# 我的配置
mixed-port: 7890
dns:
  nameserver:
    - https://1.1.1.1/dns-query#🚀 节点选择
proxies:
  - {name: hk, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}
proxy-groups:
  - {name: 🚀 节点选择, type: select, proxies: [hk, DIRECT]}
  - name: 自动
    type: url-test
    proxies:
      - 🚀 节点选择
rule-providers:
  ads: {type: http, url: mio://rulesets/r1}
rules:
  - name: 广告
    rules:
      - RULE-SET,ads,REJECT
      - AND,((RULE-SET,ads),(NETWORK,udp)),REJECT
  - name: 个人规则
    rules:
      - DOMAIN-SUFFIX,google.com,🚀 节点选择 # 谷歌
      - rule: DOMAIN,x.test,🚀 节点选择
        disabled: true
  - MATCH,🚀 节点选择
`

describe('splitRule', () => {
  it('follows Mihomo', () => {
    expect(splitRule('DOMAIN-SUFFIX, a.com ,Proxy,no-resolve')).toEqual({
      type: 'DOMAIN-SUFFIX',
      payload: 'a.com',
      target: 'Proxy',
      params: ['no-resolve'],
    })
    expect(splitRule('AND,((DOMAIN,a.com),(NETWORK,udp)),REJECT')).toMatchObject({
      payload: '((DOMAIN,a.com),(NETWORK,udp))',
      target: 'REJECT',
    })
    expect(splitRule('match,Proxy')).toMatchObject({ type: 'MATCH', target: 'Proxy' })
    expect(withTarget('IP-CIDR,1.1.1.0/24,A,no-resolve', 'B')).toBe(
      'IP-CIDR,1.1.1.0/24,B,no-resolve',
    )
    expect(withTarget('OR,((DOMAIN,a),(DOMAIN,b)),A', 'B')).toBe('OR,((DOMAIN,a),(DOMAIN,b)),B')
  })
})

describe('structured edits', () => {
  it('keep the formatting of untouched lines', () => {
    const out = edit(sample, (doc) => {
      setValue(doc, findNamed(doc, 'proxy-groups', '自动')!.node, 'interval', 300)
    })!
    const changed = out.split('\n').filter((l) => !sample.split('\n').includes(l))
    expect(changed).toEqual(['    interval: 300'])
  })

  it('insert new sections in Mihomo order', () => {
    const out = edit('mixed-port: 7890\nrules:\n  - MATCH,DIRECT\n', (doc) => {
      ensureMap(doc, 'proxy-providers').set(
        'sub',
        doc.createNode({ type: 'http', url: 'https://x.test' }),
      )
    })!
    expect(out.indexOf('proxy-providers')).toBeLessThan(out.indexOf('rules'))
    expect(out.indexOf('mixed-port')).toBeLessThan(out.indexOf('proxy-providers'))
  })

  it('respects four-space indentation and tight flow maps', () => {
    const text = 'proxy-groups:\n    - {name: A, type: select, proxies: [DIRECT]}\n'
    const out = edit(text, (doc) => {
      ensureSeq(doc, 'rules').add('MATCH,A')
    })!
    expect(out).toContain('    - {name: A, type: select, proxies: [DIRECT]}')
    expect(out).toContain('rules:\n    - MATCH,A')
  })

  it('write flow collections as most are written, not as text in quotes looks', () => {
    const text =
      'dns:\n  nameserver: [ https://1.1.1.1/dns-query ]\n' +
      'proxy-groups:\n  - name: HK\n    filter: "[港]|(?<![A-Za-z])HK(?![A-Za-z])"\n'
    const out = edit(text, (doc) => {
      ensureMap(doc, 'proxy-providers').set(
        'sub',
        doc.createNode({ type: 'http', url: 'mio://sources/x' }, { flow: true }),
      )
    })!
    expect(out).toContain('nameserver: [ https://1.1.1.1/dns-query ]')
    expect(out).toContain('sub: { type: http, url: mio://sources/x }')
  })

  it('part new sections with a blank line where the config parts its own', () => {
    const spaced = edit('mixed-port: 7890\n\nrules:\n  - MATCH,DIRECT\n', (doc) => {
      ensureMap(doc, 'rule-providers').set('a', 1)
    })!
    expect(spaced).toBe('mixed-port: 7890\n\nrule-providers:\n  a: 1\n\nrules:\n  - MATCH,DIRECT\n')
    const dense = edit('mixed-port: 7890\nrules:\n  - MATCH,DIRECT\n', (doc) => {
      ensureMap(doc, 'rule-providers').set('a', 1)
    })!
    expect(dense).toBe('mixed-port: 7890\nrule-providers:\n  a: 1\nrules:\n  - MATCH,DIRECT\n')
  })

  it('keep the comments of a section with nothing else', () => {
    const off = `rule-providers:
  # 备用
  # ads: {type: http, url: mio://rulesets/r1}
rules:
  # 说明
dns:
  enable: true
`
    expect(readRules(seqOf(parseDoc(off), 'rules'))).toEqual([])
    const added = edit(off, (d) => {
      writeRules(ensureSeq(d, 'rules'), [newRuleItem('MATCH,DIRECT')])
      ensureMap(d, 'rule-providers').set('cn', 1)
    })!
    expect(added).toBe(`rule-providers:
  cn: 1
  # 备用
  # ads: {type: http, url: mio://rulesets/r1}
rules:
  - MATCH,DIRECT
  # 说明
dns:
  enable: true
`)
  })

  it('refuse to edit broken YAML', () => {
    expect(edit('rules: [\n', () => {})).toBeNull()
  })
})

describe('references', () => {
  it('renames a group everywhere', () => {
    const out = edit(sample, (doc) => renameOutbound(doc, '🚀 节点选择', 'Proxy'))!
    expect(out).not.toContain('🚀 节点选择')
    expect(out).toContain('- {name: Proxy, type: select, proxies: [hk, DIRECT]}')
    expect(out).toContain('      - Proxy')
    expect(out).toContain('- DOMAIN-SUFFIX,google.com,Proxy # 谷歌')
    expect(out).toContain('- rule: DOMAIN,x.test,Proxy\n')
    expect(out).toContain('- MATCH,Proxy')
    expect(out).toContain('https://1.1.1.1/dns-query#Proxy')
  })

  it('renames what DNS servers go through beside their parameters', () => {
    const text = `dns:
  nameserver:
    - https://1.1.1.1/dns-query#A&h3=true
    - https://8.8.8.8/dns-query#ecs=1.2.3.0/24&A
    - https://9.9.9.9/dns-query#h3=true
  nameserver-policy: {a.com: "tls://1.1.1.1#B #1"}
`
    const out = edit(text, (doc) => {
      renameOutbound(doc, 'A', 'X')
      renameOutbound(doc, 'B #1', 'Y')
    })!
    expect(out).toContain('- https://1.1.1.1/dns-query#X&h3=true\n')
    expect(out).toContain('- https://8.8.8.8/dns-query#ecs=1.2.3.0/24&X\n')
    expect(out).toContain('- https://9.9.9.9/dns-query#h3=true\n')
    expect(out).toContain('{a.com: "tls://1.1.1.1#Y"}')
    expect(referencesTo(parseDoc(text), 'A').map((r) => r.where)).toEqual([
      'DNS 服务器 https://1.1.1.1/dns-query',
      'DNS 服务器 https://8.8.8.8/dns-query',
    ])
  })

  it('renames the default selection of select groups', () => {
    const text =
      'proxies:\n  - {name: hk, type: ss}\nproxy-groups:\n  - {name: P, type: select, proxies: [hk, DIRECT], default-selected: hk}\n'
    const out = edit(text, (doc) => renameOutbound(doc, 'hk', 'HK-01'))!
    expect(out).toContain(
      '{name: P, type: select, proxies: [HK-01, DIRECT], default-selected: HK-01}',
    )
  })

  it('renames what sections of clients name', () => {
    const text = `mihomo:
  listeners:
    - {name: 视频, type: socks, port: 7000, proxy: A}
  +rules:
    - DOMAIN,a.com,A
    - DOMAIN,b.com,B
  dns:
    nameserver+: [https://1.1.1.1/dns-query#A]
sing-box:
  dns: {final: A, +servers: [{tag: A, type: udp, server: 1.1.1.1, detour: A}]}
  route: {final: A, rule_set: [{tag: x, download_detour: A}]}
dae:
  routing: {fallback: A}
`
    const out = edit(text, (doc) => renameOutbound(doc, 'A', 'X'))!
    expect(out).toBe(
      text
        .replace('proxy: A', 'proxy: X')
        .replace('a.com,A', 'a.com,X')
        .replace('#A', '#X')
        .replaceAll('detour: A', 'detour: X')
        .replace('route: {final: A', 'route: {final: X'),
    )
    expect(referencesTo(parseDoc(text), 'A').map((r) => r.where)).toEqual([
      'mihomo 部分的 listeners.proxy',
      'mihomo 部分的 +rules',
      'mihomo 部分的 dns.nameserver+',
      'sing-box 部分的 dns.+servers.detour',
      'sing-box 部分的 route.final',
      'sing-box 部分的 route.rule_set.download_detour',
    ])
  })

  it('renames what groups say for single clients', () => {
    const text = `x-own: &own {sing-box: {default: A}}
proxy-groups:
  - {<<: *own, name: P, type: select, proxies: [A, B], default-selected: A}
  - name: Q
    type: select
    proxies: [A]
    mihomo: {empty-fallback: A, icon: A}
`
    const out = edit(text, (doc) => renameOutbound(doc, 'A', 'X'))!
    expect(out).toBe(text.replaceAll(/A(?=[,\]}])/g, 'X').replace('icon: X', 'icon: A'))
    const refs = referencesTo(parseDoc(text), 'A')
    expect(refs.map((r) => r.where)).toEqual([
      '策略组「P」的成员',
      '策略组「P」的默认成员',
      // What it shares counts as its own.
      '策略组「P」的 sing-box 部分的 default',
      '策略组「Q」的成员',
      '策略组「Q」的 mihomo 部分的 empty-fallback',
    ])
    expect(refs.at(-1)).toMatchObject({
      path: ['proxy-groups', 1, 'mihomo', 'empty-fallback'],
      group: 'Q',
    })
  })

  it('lists where a group is used', () => {
    const refs = referencesTo(parseDoc(sample), '🚀 节点选择').map((r) => r.where)
    expect(refs).toEqual([
      '策略组「自动」的成员',
      '规则 #3',
      '规则 #4',
      '规则 #5',
      'DNS 服务器 https://1.1.1.1/dns-query',
    ])
  })
})
