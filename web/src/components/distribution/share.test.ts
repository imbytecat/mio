import { describe, expect, it } from 'vitest'
import { parse } from 'yaml'

import type { Source } from '@/lib/types'

import { privateDNS, shareable } from './share'

const library: Source[] = [
  {
    id: 'abcdefghij',
    name: '机场',
    kind: 'subscription',
    url: 'https://sub.example.com/link?token=LIBRARYTOKEN',
    created: 0,
    updated: 0,
    users: [],
    state: { status: 'ok', count: 3 },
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
  广告: {type: http, behavior: domain, url: "https://example.com/ads.txt?key=abc"}
rules:
  - DOMAIN,nas.example.com,家里
  - RULE-SET,广告,REJECT
  - MATCH,节点选择
`

describe('sharing a profile', () => {
  const shared = shareable(config, library)!
  const out = parse(shared.yaml) as Record<string, unknown>

  it('leaves out what is the sender’s alone', () => {
    for (const secret of [
      'hunter2',
      'user:pass',
      'SUBTOKEN',
      'LIBRARYTOKEN',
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
    expect(shared.report.slots).toEqual([
      { name: '机场', kind: 'subscription' },
      { name: '直连', kind: 'subscription' },
      { name: '自建', kind: 'nodes' },
      { name: '空位', kind: null },
    ])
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
      'DOMAIN,nas.example.com,家里',
      'RULE-SET,广告,REJECT',
      'MATCH,节点选择',
    ])
    expect(shared.report.checks).toEqual([
      '策略组「家」只有直接写在配置里的节点，分享后是空的',
      '规则「DOMAIN,nas.example.com,家里」用的节点「家里」分享后就没有了',
      '控制接口 0.0.0.0:9090 对外开放，去掉 secret 后没有密码，提醒对方自己设一个',
      'DNS「https://dns.nextdns.io/abc123」可能是你的私人 DNS 地址',
      'DNS「quic://abc123.dns.nextdns.io」可能是你的私人 DNS 地址',
      'DNS「https://1.1.1.1/dns-query#ecs=114.114.114.0/24」带着 ECS 子网，可能暴露你的大致位置',
      'hosts 里有 1 条自定义解析（nas.home），确认没有家里、公司或你自己服务器的地址',
      `第 ${shared.yaml.split('\n').findIndex((l) => l.includes('ads.txt')) + 1} 行的链接带参数或账号，确认里面没有令牌`,
    ])
  })

  it('needs YAML that parses', () => {
    expect(shareable('proxies: [', library)).toBeNull()
  })

  it('leaves a profile without anything private as it is', () => {
    const plain = 'mixed-port: 7890\nrules:\n  - MATCH,DIRECT # 全部直连\n'
    expect(shareable(plain, library)).toEqual({
      yaml: plain,
      report: { nodes: [], slots: [], removed: [], checks: [] },
    })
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
