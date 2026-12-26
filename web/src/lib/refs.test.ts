import { describe, expect, it } from 'vitest'

import { edit } from './config'
import { referencesTo, removeProviderUse, renameOutbound, replaceOutbound } from './refs'
import { parseDoc } from './yaml/doc'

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
    expect(out).toContain('{a.com: tls://1.1.1.1#Y}')
    expect(referencesTo(parseDoc(text), 'A').map((r) => r.where)).toEqual([
      'DNS 服务器「https://1.1.1.1/dns-query」',
      'DNS 服务器「https://8.8.8.8/dns-query」',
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
        .replace('route: {final: A', 'route: {final: X')
        .replace('fallback: A', 'fallback: X'),
    )
    expect(referencesTo(parseDoc(text), 'A').map((r) => r.where)).toEqual([
      'mihomo 部分的 listeners.proxy',
      'mihomo 部分的 +rules',
      'mihomo 部分的 dns.nameserver+',
      'sing-box 部分的 dns.+servers.detour',
      'sing-box 部分的 route.final',
      'sing-box 部分的 route.rule_set.download_detour',
      'dae 部分的 routing.fallback',
    ])
  })

  it('renames an outbound where sections of clients change it', () => {
    const text = `proxy-groups:
  - {name: A, type: select}
mihomo:
  proxy-groups:
    # 不再懒惰
    A: {lazy: false}
    X: {lazy: true}
  proxies: [{name: A, mtu: 1400}, {name: B}]
sing-box:
  outbounds:
    - {tag: A, interrupt_exist_connections: true}
    - {tag: X, interrupt_exist_connections: false}
    - {tag: B, type: direct}
`
    // What was written for the new name changed nothing, and does not start to.
    expect(edit(text, (doc) => renameOutbound(doc, 'A', 'X'))).toBe(`proxy-groups:
  - {name: X, type: select}
mihomo:
  proxy-groups:
    # 不再懒惰
    X: {lazy: false}
  proxies: [{name: X, mtu: 1400}, {name: B}]
sing-box:
  outbounds:
    - {tag: X, interrupt_exist_connections: true}
    - {tag: B, type: direct}
`)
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
      // What it shares counts as its own.
      '策略组「P」的 sing-box 部分的 default',
      '策略组「P」的成员',
      '策略组「P」的默认成员',
      '策略组「Q」的成员',
      '策略组「Q」的 mihomo 部分的 empty-fallback',
    ])
    expect(refs.at(-1)).toMatchObject({
      path: ['proxy-groups', 1, 'mihomo', 'empty-fallback'],
      group: 'Q',
    })
  })

  it('leaves what is commented out in lists that lose their last entry', () => {
    const at = (b: string, sub: string) => `proxy-groups:
  - name: A
    type: select
    proxies: # 备选
${b}      # - JP
      # - US
  - name: C
    type: select
    use:
      # - old

${sub}  - {name: D, type: select, include-all: true, proxies: [DIRECT]}
rules:
  - MATCH,A
`
    const text = at('      - B\n', '      - sub\n')
    const less = edit(text, (doc) => replaceOutbound(doc, 'B', 'A'))!
    expect(less).toBe(at('', '      - sub\n'))
    expect(edit(less, (doc) => removeProviderUse(doc, 'sub'))).toBe(
      at('', '').replace('old\n\n', 'old\n'),
    )
    // Without any, the key goes too.
    expect(edit(text, (doc) => replaceOutbound(doc, 'DIRECT', 'A'))).toBe(
      text.replace(', proxies: [DIRECT]', ''),
    )
  })

  it('lists where a group is used', () => {
    const refs = referencesTo(parseDoc(sample), '🚀 节点选择').map((r) => r.where)
    expect(refs).toEqual([
      'DNS 服务器「https://1.1.1.1/dns-query」',
      '策略组「自动」的成员',
      '规则 #3',
      '规则 #4',
      '规则 #5',
    ])
  })
})
