import { describe, expect, it } from 'vitest'
import { parse } from 'yaml'

import type { RuleSet } from '@/lib/types'

import { privateDNS, shareable } from './share'

const ruleSets: RuleSet[] = [
  {
    id: 'ads',
    name: '广告',
    note: '拦截广告和跟踪',
    kind: 'remote',
    url: 'https://example.com/ads.txt?key=abc',
    interval: 43200,
    rev: 1,
    created: 0,
    updated: 0,
    state: { status: 'ok', count: 100 },
    resolves: false,
    users: [],
  },
  {
    id: 'work',
    name: '公司',
    kind: 'manual',
    text: '# 内网\nDOMAIN-SUFFIX,corp.example\n\nIP-CIDR,10.8.0.0/16,no-resolve',
    rev: 1,
    created: 0,
    updated: 0,
    state: { status: 'local', count: 2 },
    resolves: true,
    users: [],
  },
]

const config = `mixed-port: 7890
secret: hunter2
external-controller: 0.0.0.0:9090
authentication:
  - "user:pass"
listeners: []
dns:
  enable: true
  nameserver:
    - https://dns.alidns.com/dns-query
    - https://dns.nextdns.io/abc123
    - quic://abc123.dns.nextdns.io
    - https://1.1.1.1/dns-query#ecs=114.114.114.0/24
hosts:
  localhost: 127.0.0.1
  "*.localhost": [127.0.0.1, ::1]
  nas.home: 192.168.1.10
proxies:
  - {name: 香港01, type: ss, server: 1.2.3.4, port: 443, cipher: aes-128-gcm, password: x}
  - {name: 家里, type: socks5, server: 10.0.0.1, port: 1080}
proxy-providers:
  机场: {type: http, url: "mio://sources/abcdefghij", health-check: {enable: true, interval: 300}}
  # 月付十五
  直连:
    type: http
    url: https://sub.example.com/api?token=SUBTOKEN
    interval: 3600
    path: ./sub.yaml
    filter: 香港
  自建:
    type: inline
    payload:
      - {name: x, type: ss, server: 5.6.7.8, port: 443, cipher: aes-128-gcm, password: y}
  空位: {type: http, url: "mio://sources/"}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [香港01, 自动选择, DIRECT], use: [机场]}
  - {name: 自动选择, type: url-test, use: [机场, 直连]}
  - {name: 家, type: select, proxies: [家里]}
rule-providers:
  广告: {type: http, url: mio://rulesets/ads}
  # 我的说明
  work: {type: http, url: mio://rulesets/work}
  丢了: {type: http, url: mio://rulesets/gone}
rules:
  - name: 工作
    note: 走家里
    rules:
      - RULE-SET,work,家里
      - {rule: "DOMAIN,nas.home,家里", note: 以后再说, disabled: true}
  - RULE-SET,广告,REJECT
  - RULE-SET,丢了,DIRECT
  - MATCH,节点选择
`

/** Nodes of a source, as the server lists them. */
const library = (...names: string[]) => names.map((name) => ({ name, provider: '机场' }))

describe('sharing a profile', () => {
  const shared = shareable(config, ruleSets)!
  const out = parse(shared.yaml) as Record<string, unknown>

  it('leaves out what is the sender’s alone', () => {
    for (const secret of [
      'hunter2',
      'user:pass',
      'SUBTOKEN',
      'abcdefghij',
      'sub.example.com',
      '1.2.3.4',
      '5.6.7.8',
      '10.0.0.1',
    ]) {
      expect(shared.yaml).not.toContain(secret)
    }
    expect(out).not.toHaveProperty('proxies')
    expect(out).not.toHaveProperty('secret')
    expect(out).not.toHaveProperty('authentication')
    expect(out).not.toHaveProperty('listeners')
    // An empty setting is not news.
    expect(shared.report.removed).toEqual([
      'secret（控制接口密码）',
      'authentication（代理的用户名和密码）',
    ])
    expect(shared.report.nodes).toEqual(['香港01', '家里'])
  })

  it('leaves a slot for every source, with how the profile uses it', () => {
    expect(out['proxy-providers']).toEqual({
      机场: {
        type: 'http',
        url: 'mio://sources/',
        'health-check': { enable: true, interval: 300 },
      },
      直连: { type: 'http', url: 'mio://sources/', filter: '香港' },
      自建: { type: 'http', url: 'mio://sources/' },
      空位: { type: 'http', url: 'mio://sources/' },
    })
    expect(shared.report.slots).toEqual(['机场', '直连', '自建', '空位'])
    // Comments stay, the ones that went with an address too.
    expect(shared.yaml).toContain('# 月付十五')
  })

  it('takes nodes out of groups and says what that breaks', () => {
    expect(out['proxy-groups']).toEqual([
      { name: '节点选择', type: 'select', proxies: ['自动选择', 'DIRECT'], use: ['机场'] },
      { name: '自动选择', type: 'url-test', use: ['机场', '直连'] },
      { name: '家', type: 'select' },
    ])
    expect(out['rules']).toEqual([
      {
        name: '工作',
        note: '走家里',
        rules: [
          'RULE-SET,work,家里',
          { rule: 'DOMAIN,nas.home,家里', note: '以后再说', disabled: true },
        ],
      },
      'RULE-SET,广告,REJECT',
      'RULE-SET,丢了,DIRECT',
      'MATCH,节点选择',
    ])
    expect(shared.report.checks).toEqual([
      '策略组「家」在分享副本中无可用成员',
      '规则引用的节点「家里」未包含在分享副本中：「RULE-SET,work,家里」「DOMAIN,nas.home,家里」',
      '规则集「丢了」不存在，接收方需手动补充',
      '自定义规则集「公司」将完整导出，请检查是否包含内网或私人服务器地址',
      '控制接口 0.0.0.0:9090 对外开放，副本已移除访问密钥，接收方需重新设置',
      'DNS「https://dns.nextdns.io/abc123」可能包含私人 DNS 标识',
      'DNS「quic://abc123.dns.nextdns.io」可能包含私人 DNS 标识',
      'DNS「https://1.1.1.1/dns-query#ecs=114.114.114.0/24」包含 ECS 子网信息，可能泄露大致位置',
      'Hosts 自定义了 nas.home 的解析，请检查是否包含内网或私人服务器地址',
      `第 ${shared.yaml.split('\n').findIndex((l) => l.includes('ads.txt')) + 1} 行的链接包含参数或账号，请检查是否含有令牌`,
    ])
  })

  it('takes the library’s nodes out where they are named', () => {
    const text = `proxy-providers:
  机场: {type: http, url: "mio://sources/abcdefghij", dialer-proxy: 家宽}
  落地: {type: http, url: "mio://sources/abcdefghij", dialer-proxy: 节点选择}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [HK-1, DIRECT], use: [机场]}
  - {name: 家, type: select, proxies: [家宽]}
  - {name: 日本, type: select, use: [机场], filter: 日本, empty-fallback: HK-1}
rules:
  - DOMAIN,example.com,HK-1
  - MATCH,节点选择
`
    const shared = shareable(text, ruleSets, library('HK-1', '家宽', 'JP-1'))!
    expect(parse(shared.yaml)).toEqual({
      'proxy-providers': {
        机场: { type: 'http', url: 'mio://sources/' },
        落地: { type: 'http', url: 'mio://sources/', 'dialer-proxy': '节点选择' },
      },
      'proxy-groups': [
        { name: '节点选择', type: 'select', proxies: ['DIRECT'], use: ['机场'] },
        { name: '家', type: 'select' },
        { name: '日本', type: 'select', use: ['机场'], filter: '日本' },
      ],
      rules: ['DOMAIN,example.com,HK-1', 'MATCH,节点选择'],
    })
    expect(shared.report.nodes).toEqual([])
    expect(shared.report.named).toEqual(['HK-1', '家宽'])
    expect(shared.report.checks).toEqual([
      '策略组「家」在分享副本中无可用成员',
      '「机场」的前置代理「家宽」已从分享副本中移除',
      '规则引用的节点「HK-1」未包含在分享副本中：「DOMAIN,example.com,HK-1」',
    ])
  })

  it('takes out what its links are called, as the server says', () => {
    const text = `proxies:
  - ss://YWVzOmh1bnRlcjI@1.2.3.4:443#%E9%A6%99%E6%B8%AF
  - {name: 日本, type: ss}
proxy-groups:
  - {name: 选择, type: select, proxies: [香港, 日本, DIRECT]}
rules:
  - MATCH,选择
`
    const nodes = ['香港', '日本'].map((name) => ({ name, provider: '' }))
    const { yaml, report } = shareable(text, ruleSets, nodes)!
    expect(yaml).toBe(`proxy-groups:
  - {name: 选择, type: select, proxies: [DIRECT]}
rules:
  - MATCH,选择
`)
    expect(report.nodes.toSorted()).toEqual(['日本', '香港'])
    expect(report.named).toEqual([])
  })

  it('writes the rule sets of the library out, named as the library names them', () => {
    expect(out['rule-providers']).toEqual({
      广告: {
        note: '拦截广告和跟踪',
        type: 'http',
        url: 'https://example.com/ads.txt?key=abc',
        interval: 43200,
      },
      work: {
        name: '公司',
        type: 'inline',
        payload: ['DOMAIN-SUFFIX,corp.example', 'IP-CIDR,10.8.0.0/16,no-resolve'],
      },
      丢了: { type: 'http', url: 'mio://rulesets/gone' },
    })
    expect(shared.yaml).toContain('  # 我的说明\n  work:\n    name: 公司\n')
    expect(shared.report.ruleSets).toEqual(['广告', '公司'])
  })

  it('lists many hand-written sets after the sentence', () => {
    const sets = ['甲', '乙', '丙', '丁'].map((name, i) => ({
      ...ruleSets[1]!,
      id: `m${i}`,
      name,
    }))
    const text = `rule-providers:\n${sets.map((s) => `  ${s.id}: {type: http, url: mio://rulesets/${s.id}}`).join('\n')}\nrules:\n${sets.map((s) => `  - RULE-SET,${s.id},DIRECT`).join('\n')}\n`
    expect(shareable(text, sets)?.report.checks).toEqual([
      '4 个自定义规则集将完整导出，请检查是否包含内网或私人服务器地址：「甲」「乙」「丙」「丁」',
    ])
  })

  it('needs YAML that parses', () => {
    expect(shareable('proxies: [', ruleSets)).toBeNull()
  })

  it('leaves a profile without anything private as it is', () => {
    const plain = 'mixed-port: 7890\nrules:\n  - MATCH,DIRECT # 全部直连\n'
    expect(shareable(plain, ruleSets)).toEqual({
      yaml: plain,
      report: { nodes: [], named: [], slots: [], ruleSets: [], removed: [], checks: [] },
    })
  })
})

describe('sharing what is private elsewhere', () => {
  const share = (text: string, ...nodes: string[]) => shareable(text, ruleSets, library(...nodes))!

  it('looks through anchors, which say the same as what is made of them', () => {
    const { yaml, report } = share(`x-auth: &auth
  Authorization: [Bearer abcdef]
x-airport: &airport
  type: http
  url: https://sub.example.com/link/AbC123dEf456
  interval: 3600
  health-check: {enable: true, interval: 300}
x-spare: &spare
  type: http
  url: https://sub.example.com/link/GhI789jKl012
x-url: &url https://sub.example.com/link/MnO345pQr678
x-ss: &ss {type: ss, server: 1.2.3.4, port: 443, cipher: aes-128-gcm}
x-password: &password hunter2
proxies:
  - {<<: *ss, name: HK, password: *password}
proxy-providers:
  A: {<<: *airport, filter: 香港}
  B: {<<: *airport, filter: 日本}
  C: {type: http, url: *url, header: *auth}
rule-providers:
  ads: {type: http, behavior: domain, url: https://example.com/ads.txt, header: *auth}
rules:
  - RULE-SET,ads,REJECT
`)
    expect(yaml).toBe(`x-airport: &airport
  type: http
  health-check: {enable: true, interval: 300}
proxy-providers:
  A: {<<: *airport, url: mio://sources/, filter: 香港}
  B: {<<: *airport, url: mio://sources/, filter: 日本}
  C: {type: http, url: mio://sources/}
rule-providers:
  ads: {type: http, behavior: domain, url: https://example.com/ads.txt}
rules:
  - RULE-SET,ads,REJECT
`)
    expect(report).toEqual({
      nodes: ['HK'],
      named: [],
      slots: ['A', 'B', 'C'],
      ruleSets: [],
      removed: ['x-spare（订阅地址）', 'rule-providers 中的 header'],
      checks: [],
    })
  })

  it('finds what went wherever it is used again', () => {
    const { yaml, report } = share(`proxy-providers:
  users: {type: http, url: &url "https://sub.test/TOKEN", header: &head {X-Device: [nas]}}
  家: {type: inline, payload: [{name: H, type: socks5, server: &home nas.test, port: 1080}]}
x-links: &links [*url, "https://example.com/a.txt"]
hosts:
  router.test: *home
rule-providers:
  a: {type: http, behavior: domain, url: *url, header: *head}
mihomo:
  external-ui-url: *url
  external-ui-name: links
  geox-url: {geoip: *url, geosite: "https://example.com/geosite.dat"}
  x: *links
sing-box:
  services:
    - {type: ssm-api, users: {alice: hunter2}, listen_port: 80}
rules:
  - MATCH,DIRECT
`)
    expect(yaml).toBe(`proxy-providers:
  users: {type: http, url: mio://sources/}
  家: {type: http, url: mio://sources/}
x-links: &links ["https://example.com/a.txt"]
rule-providers:
  a: {type: http, behavior: domain}
mihomo:
  external-ui-name: links
  geox-url: {geosite: "https://example.com/geosite.dat"}
  x: *links
sing-box:
  services:
    - {type: ssm-api, listen_port: 80}
rules:
  - MATCH,DIRECT
`)
    expect(report.slots).toEqual(['users', '家'])
    expect(report.removed).toEqual([
      'x-links',
      'hosts 中的 router.test',
      'rule-providers 中的 url',
      'rule-providers 中的 header',
      'mihomo 中的 external-ui-url',
      'mihomo 中的 geoip',
      'mihomo 中的 x',
      'sing-box 中的 users',
    ])
  })

  it('takes nodes out of members that groups share', () => {
    const { yaml, report } = share(`x-members: &members [HK, DIRECT]
x-group: &group {type: select, proxies: *members}
proxies:
  - {name: HK, type: socks5, server: 1.2.3.4, port: 1080}
proxy-groups:
  - {<<: *group, name: 甲}
  - {<<: *group, name: 乙}
  - {name: 丙, type: select, proxies: &all [甲, HK]}
  - {name: 丁, type: select, proxies: *all}
  - {name: 戊, type: select, proxies: &one [HK]}
  - {name: 己, type: select, proxies: *one}
`)
    expect(yaml).toBe(`x-members: &members [DIRECT]
x-group: &group {type: select, proxies: *members}
proxy-groups:
  - {<<: *group, name: 甲}
  - {<<: *group, name: 乙}
  - {name: 丙, type: select, proxies: &all [甲]}
  - {name: 丁, type: select, proxies: *all}
  - {name: 戊, type: select}
  - {name: 己, type: select}
`)
    expect(report.checks).toEqual([
      '策略组「戊」在分享副本中无可用成员',
      '策略组「己」在分享副本中无可用成员',
    ])
  })

  it('goes through the settings of every client', () => {
    const { yaml, report } = share(`x-base: &base {server: vps.example.com, server_port: 443}
mihomo:
  external-controller: 0.0.0.0:9090
  secret: hunter2
  tcp-concurrent: true
  proxies+:
    - {name: M, type: ss, server: 1.2.3.4, port: 443, cipher: none, password: x}
  +rules: ["DOMAIN,a.com,M", "DOMAIN,b.com,选择"]
  proxy-providers:
    直连: {type: http, url: https://sub.example.com/link}
sing-box:
  experimental:
    clash_api: {external_controller: "127.0.0.1:9090", secret: hunter2}
  inbounds+:
    - {type: mixed, tag: lan, users: [{username: me, password: hunter2}]}
    - {type: tun, tag: tun-in, mtu: 9000}
  endpoints:
    - {type: wireguard, tag: 家, private_key: hunter2, peers: [{address: home.example.com}]}
  outbounds+:
    - {<<: *base, type: trojan, tag: S, password: hunter2}
    - {type: selector, tag: 甲, outbounds: [S, DIRECT], default: S}
    - {type: selector, tag: 乙, outbounds: [S]}
  dns:
    servers:
      - {type: https, tag: d, server: dns.nextdns.io, path: /abc123, detour: S}
  route:
    rules:
      - {domain_suffix: [corp.example], outbound: 家}
      - {protocol: dns, action: hijack-dns}
    final: S
dae:
  global: {lan_interface: auto}
  node: {a: "ss://YWVzOmh1bnRlcjI@1.2.3.4:443"}
  subscription: [https://sub.example.com/dae]
proxy-groups:
  - {name: 选择, type: select, proxies: [M, DIRECT], use: [直连], sing-box: {default: S}}
  - {name: 自动, type: url-test, use: [直连]}
`)
    expect(yaml).toBe(`mihomo:
  external-controller: 0.0.0.0:9090
  tcp-concurrent: true
  +rules: ["DOMAIN,b.com,选择"]
sing-box:
  experimental:
    clash_api: {external_controller: "127.0.0.1:9090"}
  inbounds+:
    - {type: tun, tag: tun-in, mtu: 9000}
  outbounds+:
    - {type: selector, tag: 甲, outbounds: [DIRECT]}
    - {type: selector, tag: 乙}
  dns:
    servers:
      - {type: https, tag: d, server: dns.nextdns.io, path: /abc123}
  route:
    rules:
      - {protocol: dns, action: hijack-dns}
dae:
  global: {lan_interface: auto}
proxy-groups:
  - {name: 选择, type: select, proxies: [DIRECT]}
  - {name: 自动, type: url-test}
`)
    expect(report).toEqual({
      nodes: ['M', '家', 'S'],
      named: [],
      slots: [],
      ruleSets: [],
      removed: [
        'mihomo 中的 secret（控制接口密码）',
        'mihomo 中的 直连（订阅地址）',
        'sing-box 中的 secret',
        'sing-box 中的 inbounds+',
        'dae 中的 node（节点链接）',
        'dae 中的 subscription（订阅地址）',
      ],
      checks: [
        '策略组「自动」在分享副本中无可用成员',
        'mihomo 中引用节点「M」的规则已从分享副本中移除',
        '策略组「乙」在分享副本中无可用成员',
        '「d」的前置代理「S」已从分享副本中移除',
        'sing-box 中引用节点「家」的规则已从分享副本中移除',
        'sing-box 中引用节点「S」的规则已从分享副本中移除',
        '控制接口 0.0.0.0:9090 对外开放，副本已移除访问密钥，接收方需重新设置',
        'DNS「https://dns.nextdns.io/abc123」可能包含私人 DNS 标识',
      ],
    })
  })

  it('leaves no node behind that DNS, downloads or rules in other places go through', () => {
    const { yaml, report } = share(
      `dns:
  nameserver: ["https://1.1.1.1/dns-query#HK&h3=true", "tls://8.8.8.8#HK", "tls://9.9.9.9#甲"]
rule-providers:
  geo: {type: http, behavior: domain, url: https://example.com/geo.txt, proxy: HK}
sub-rules:
  auth: ["DOMAIN,a.com,HK"]
`,
      'HK',
    )
    expect(yaml).toBe(`dns:
  nameserver: ["https://1.1.1.1/dns-query#h3=true", "tls://8.8.8.8", "tls://9.9.9.9#甲"]
rule-providers:
  geo: {type: http, behavior: domain, url: https://example.com/geo.txt}
sub-rules:
  auth: ["DOMAIN,a.com,HK"]
`)
    expect(report.named).toEqual(['HK'])
    expect(report.checks).toEqual([
      'DNS「https://1.1.1.1/dns-query#HK&h3=true」的出站「HK」已从分享副本中移除',
      'DNS「tls://8.8.8.8#HK」的出站「HK」已从分享副本中移除',
      '「geo」的前置代理「HK」已从分享副本中移除',
      '规则引用的节点「HK」未包含在分享副本中：「DOMAIN,a.com,HK」',
    ])
  })

  it('takes the DNS server of a network out with the node that is in it', () => {
    const { yaml, report } = share(
      `dns:
  nameserver: ["ts://home", "tls://8.8.8.8", "ts://office"]
  nameserver-policy: {+.home.test: ts://home, +.a.test: ["ts://home#disable-ipv6=true", 1.1.1.1]}
`,
      'home',
    )
    expect(yaml).toBe(`dns:
  nameserver: ["tls://8.8.8.8", "ts://office"]
  nameserver-policy: {+.a.test: [1.1.1.1]}
`)
    expect(report.named).toEqual(['home'])
    expect(report.checks).toEqual([
      '节点「home」所在网络的 DNS「ts://home」已从分享副本中移除',
      '节点「home」所在网络的 DNS「ts://home#disable-ipv6=true」已从分享副本中移除',
    ])
  })

  it('takes what sing-box has for a network out with the node that is in it', () => {
    const { yaml, report } = share(
      `sing-box:
  dns:
    servers+:
      - {type: tailscale, tag: names, endpoint: home}
      - {type: tailscale, tag: work, endpoint: office}
  route:
    +rules:
      - {preferred_by: home, action: sniff}
      - {preferred_by: [home, office], outbound: DIRECT}
`,
      'home',
    )
    expect(yaml).toBe(`sing-box:
  dns:
    servers+:
      - {type: tailscale, tag: work, endpoint: office}
  route:
    +rules:
      - {preferred_by: [office], outbound: DIRECT}
`)
    expect(report.named).toEqual(['home'])
    expect(report.checks).toEqual([
      '节点「home」所在网络的 DNS「names」已从分享副本中移除',
      'sing-box 中引用节点「home」的规则已从分享副本中移除',
    ])
  })

  it('takes logins out of links, and points at what may be a token', () => {
    const { yaml, report } = share(`x-note: 4f9d2c7be81a4f6d9c0b
rule-providers:
  a:
    type: http
    behavior: domain
    url: https://me:hunter2@example.com/a.txt
    header: {User-Agent: [mihomo], X-Access: [letmein], X-Api-Key: [hunter2]}
  # 备用 https://example.com/9f8e7d6c5b4a39281706f5e4/a.txt
  b: {type: http, behavior: domain, url: https://example.com/9f8e7d6c5b4a39281706f5e4/b.txt}
# password: hunter2
rules:
  # {"type":"trojan","password":"hunter4"}
  - MATCH,DIRECT # 密码：hunter3
`)
    expect(yaml).toContain('    url: https://example.com/a.txt\n')
    expect(yaml).toContain('    header: {User-Agent: [mihomo], X-Access: [letmein]}\n')
    expect(report.removed).toEqual([
      'rule-providers 中的 url（账号和密码）',
      'rule-providers 中的 X-Api-Key',
    ])
    expect(report.checks).toEqual([
      'x-note 可能是令牌或密钥，请检查',
      'rule-providers 中的 X-Access 可能是令牌或密钥，请检查',
      '第 8、9 行的链接可能包含令牌，请检查',
      '第 10、12、13 行的注释可能包含密码或密钥，请检查',
    ])
  })
})

describe('private DNS servers', () => {
  it('tells personal addresses from public ones', () => {
    for (const server of [
      'https://dns.alidns.com/dns-query',
      'https://doh.pub/dns-query',
      'tls://dns.google',
      'https://dns.cloudflare.com/dns-query#PROXY',
      '223.5.5.5',
      'system',
      'dhcp://en0',
    ]) {
      expect(privateDNS(server), server).toBeNull()
    }
    for (const server of [
      'https://dns.nextdns.io/abc123',
      'tls://abc123.dns.nextdns.io',
      'https://d.adguard-dns.com/dns-query/abc123',
      'https://abc.cloudflare-gateway.com/dns-query',
      'https://1.1.1.1/dns-query#ecs=1.2.3.0/24',
    ]) {
      expect(privateDNS(server), server).not.toBeNull()
    }
  })
})
