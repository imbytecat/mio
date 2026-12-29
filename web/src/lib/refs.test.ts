import { describe, expect, it } from 'vitest'

import {
  referencesTo,
  removeProviderUse,
  renameOutbound,
  renameProviders,
  replaceOutbound,
} from './refs'
import { edit, parseDoc } from './yaml/doc'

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
    const out = edit(sample, (doc, shared) => renameOutbound(doc, shared, '🚀 节点选择', 'Proxy'))!
    expect(out).not.toContain('🚀 节点选择')
    expect(out).toContain('- {name: Proxy, type: select, proxies: [hk, DIRECT]}')
    expect(out).toContain('      - Proxy')
    expect(out).toContain('- DOMAIN-SUFFIX,google.com,Proxy # 谷歌')
    expect(out).toContain('- rule: DOMAIN,x.test,Proxy\n')
    expect(out).toContain('- MATCH,Proxy')
    expect(out).toContain('https://1.1.1.1/dns-query#Proxy')
  })

  it('renames a source where it stands, and in the groups that draw on it', () => {
    const text = `x-all: &all {type: select, use: [机场, 家]}
proxy-providers:
  机场: {type: http, url: mio://sources/a} # 月付
  家: {type: http, url: mio://sources/b}
proxy-groups:
  - {name: 机场, <<: *all}
  - {name: 自动, type: url-test, use: [家, 机场], filter: 机场}
rules:
  - MATCH,机场
`
    const renamed = (...keys: [string, string][]) =>
      edit(text, (doc, shared) => renameProviders(doc, shared, new Map(keys)))
    expect(renamed(['机场', 'ikuuu'])).toBe(
      text
        .replace('use: [机场, 家]', 'use: [ikuuu, 家]')
        .replace('  机场: {type: http', '  ikuuu: {type: http')
        .replace('use: [家, 机场]', 'use: [家, ikuuu]'),
    )
    expect(renamed(['没有', 'ikuuu'])).toBe(text)
    // The two may change places.
    expect(renamed(['机场', '家'], ['家', '机场'])).toBe(
      text
        .replace('use: [机场, 家]', 'use: [家, 机场]')
        .replace('  机场: {type: http', '  X: {type: http')
        .replace('  家: {type: http', '  机场: {type: http')
        .replace('  X: {type: http', '  家: {type: http')
        .replace('use: [家, 机场], filter', 'use: [机场, 家], filter'),
    )
  })

  it('renames what DNS servers go through beside their parameters', () => {
    const text = `dns:
  nameserver:
    - https://1.1.1.1/dns-query#A&h3=true
    - https://8.8.8.8/dns-query#ecs=1.2.3.0/24&A
    - https://9.9.9.9/dns-query#h3=true
  nameserver-policy: {a.com: "tls://1.1.1.1#B #1"}
`
    const out = edit(text, (doc, shared) => {
      renameOutbound(doc, shared, 'A', 'X')
      renameOutbound(doc, shared, 'B #1', 'Y')
    })!
    expect(out).toContain('- https://1.1.1.1/dns-query#X&h3=true\n')
    expect(out).toContain('- https://8.8.8.8/dns-query#ecs=1.2.3.0/24&X\n')
    expect(out).toContain('- https://9.9.9.9/dns-query#h3=true\n')
    expect(out).toContain('{a.com: tls://1.1.1.1#Y}')
    expect(referencesTo(parseDoc(text), 'A').map((r) => r.where)).toEqual([
      'DNS 服务器“https://1.1.1.1/dns-query”',
      'DNS 服务器“https://8.8.8.8/dns-query”',
    ])
  })

  it('renames the default selection of select groups', () => {
    const text =
      'proxies:\n  - {name: hk, type: ss}\nproxy-groups:\n  - {name: P, type: select, proxies: [hk, DIRECT], default-selected: hk}\n'
    const out = edit(text, (doc, shared) => renameOutbound(doc, shared, 'hk', 'HK-01'))!
    expect(out).toContain(
      '{name: P, type: select, proxies: [HK-01, DIRECT], default-selected: HK-01}',
    )
  })

  it('renames what rules of a list, listeners and tunnels go through', () => {
    const text = `sub-rules:
  视频:
    - DOMAIN,a.com,A
    - {rule: "DOMAIN,b.com,A", note: "DOMAIN,c.com,A", disabled: true}
listeners:
  - {name: 客厅, type: socks, port: 7000, proxy: A}
tunnels:
  - tcp/udp,127.0.0.1:6553,1.1.1.1:53,A
  - {network: [tcp], address: 127.0.0.1:7777, target: a.test:1, proxy: A}
ntp: {enable: true, dialer-proxy: A}
`
    const out = edit(text, (doc, shared) => renameOutbound(doc, shared, 'A', 'X'))!
    expect(out).toBe(text.replaceAll(/\bA\b/g, 'X').replace('c.com,X', 'c.com,A'))
    expect(referencesTo(parseDoc(text), 'A').map((r) => r.where)).toEqual([
      '子规则“视频” #1',
      '子规则“视频” #2',
      '监听器“客厅”的策略',
      'tunnels 第 1 项的策略',
      'tunnels 第 2 项的策略',
      'ntp 的前置代理',
    ])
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
    const less = edit(text, (doc, shared) => replaceOutbound(doc, shared, 'B', 'A'))!
    expect(less).toBe(at('', '      - sub\n'))
    expect(edit(less, (doc, shared) => removeProviderUse(doc, shared, 'sub'))).toBe(
      at('', '').replace('old\n\n', 'old\n'),
    )
    // Without any, the key goes too.
    expect(edit(text, (doc, shared) => replaceOutbound(doc, shared, 'DIRECT', 'A'))).toBe(
      text.replace(', proxies: [DIRECT]', ''),
    )
  })

  it('lists where a group is used', () => {
    const refs = referencesTo(parseDoc(sample), '🚀 节点选择').map((r) => r.where)
    expect(refs).toEqual([
      'DNS 服务器“https://1.1.1.1/dns-query”',
      '策略组“自动”的成员',
      '规则 #3',
      '规则 #4',
      '规则 #5',
    ])
  })
})
