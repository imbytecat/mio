import { describe, expect, it } from 'vitest'

import { edit, parseDoc, seqOf } from '@/lib/yaml'

import {
  address,
  checkProxyYAML,
  defaultProviderGroups,
  formatHeaders,
  groupInfos,
  itemText,
  looksLikeSubscription,
  nameFromURL,
  parseHeaders,
  setUse,
  usageView,
} from './helpers'

describe('nameFromURL', () => {
  it('takes the site label', () => {
    expect(nameFromURL('https://sub.example.com/api/v1/client/subscribe?token=x')).toBe('example')
    expect(nameFromURL('https://www.flyairport.co.uk/link/abc')).toBe('flyairport')
    expect(nameFromURL('https://api.dy.cdn.speedcat.net/s/abc')).toBe('speedcat')
    expect(nameFromURL('https://localhost:8080/x')).toBe('localhost')
  })
  it('falls back for IPs and bad input', () => {
    expect(nameFromURL('http://1.2.3.4:8080/sub')).toBe('订阅')
    expect(nameFromURL('http://[2001:db8::1]/sub')).toBe('订阅')
    expect(nameFromURL('not a url')).toBe('')
  })
})

describe('headers', () => {
  it('round-trips Mihomo header maps', () => {
    const text = formatHeaders({ 'User-Agent': ['clash.meta'], Accept: ['a', 'b'] })
    expect(text).toBe('User-Agent: clash.meta\nAccept: a\nAccept: b')
    expect(parseHeaders(text)).toEqual({
      headers: { 'User-Agent': ['clash.meta'], Accept: ['a', 'b'] },
    })
  })
  it('accepts single values and skips nested ones', () => {
    expect(formatHeaders({ UA: 'x', Bad: [{ a: 1 }] })).toBe('UA: x')
    expect(formatHeaders(null)).toBe('')
  })
  it('rejects malformed lines', () => {
    expect(parseHeaders('no colon')).toHaveProperty('error')
    expect(parseHeaders('bad name: x')).toHaveProperty('error')
    expect(parseHeaders('\n  \n')).toEqual({ headers: {} })
  })
})

describe('checkProxyYAML', () => {
  it('accepts a complete node', () => {
    const r = checkProxyYAML('name: hk\ntype: trojan\nserver: a.com\nport: 443\npassword: x\n')
    expect(r).toHaveProperty('name', 'hk')
  })
  it('explains what is missing', () => {
    expect(checkProxyYAML('- a')).toHaveProperty('error')
    expect(checkProxyYAML('type: ss\nserver: a\nport: 1')).toEqual({ error: '缺少 name' })
    expect(checkProxyYAML('name: a\ntype: nope')).toHaveProperty(
      'error',
      'Mihomo 不认识类型「nope」',
    )
    expect(checkProxyYAML('name: a\ntype: ss\nport: 1')).toEqual({ error: '缺少 server' })
    expect(checkProxyYAML('name: a\ntype: ss\nserver: b\nport: 70000')).toHaveProperty('error')
  })
  it('lets serverless types through', () => {
    expect(checkProxyYAML('name: d\ntype: direct')).toHaveProperty('name', 'd')
  })
  it('points at the line of a syntax error', () => {
    const r = checkProxyYAML('name: a\ntype: ss\nserver: [b\n')
    expect(r).toHaveProperty('error')
    expect(r).toHaveProperty('line')
  })
})

describe('usageView', () => {
  const now = Date.UTC(2026, 0, 1) // 2026-01-01
  it('sums traffic and counts days left', () => {
    const expire = now / 1000 + 10 * 86400
    expect(usageView({ upload: 1, download: 3, total: 8, expire }, now)).toEqual({
      used: 4,
      total: 8,
      ratio: 0.5,
      expire,
      daysLeft: 10,
    })
  })
  it('handles missing totals and expiry', () => {
    expect(usageView({ upload: 0, download: 0, total: 0, expire: 0 }, now)).toBeNull()
    expect(usageView({ upload: 5, download: 0, total: 0, expire: 0 }, now)).toMatchObject({
      ratio: null,
      daysLeft: null,
    })
    expect(usageView(undefined, now)).toBeNull()
  })
  it('goes negative once expired', () => {
    const r = usageView({ upload: 0, download: 0, total: 1, expire: now / 1000 - 2 * 86400 }, now)
    expect(r?.daysLeft).toBe(-2)
  })
})

const profile = `proxies:
  - {name: a, type: ss, server: x, port: 1, cipher: aes-128-gcm, password: p}
proxy-groups:
  - {name: 选择, type: select, proxies: [a], use: [sub]}
  - name: 自动
    type: url-test
    proxies:
      - a
  - {name: 全部, type: select, include-all: true}
`

describe('groups', () => {
  it('reads members and include-all', () => {
    const groups = groupInfos(parseDoc(profile))
    expect(groups.map((g) => [g.name, g.use, g.allProviders])).toEqual([
      ['选择', ['sub'], false],
      ['自动', [], false],
      ['全部', [], true],
    ])
  })
  it('suggests groups for new providers', () => {
    const groups = groupInfos(parseDoc(profile))
    expect(defaultProviderGroups(groups)).toEqual(['选择'])
    expect(defaultProviderGroups([])).toEqual([])
  })
  it('adds and removes providers in the group style', () => {
    const out = edit(profile, (d) => {
      const groups = seqOf(d, 'proxy-groups')!.items as Parameters<typeof setUse>[1][]
      setUse(d, groups[0]!, 'more', true)
      setUse(d, groups[1]!, 'more', true)
    })
    // Tight flow style as written, block style next to a block list.
    expect(out).toContain('- {name: 选择, type: select, proxies: [a], use: [sub, more]}')
    expect(out).toContain('    use:\n      - more\n')
    const removed = edit(profile, (d) => {
      const groups = seqOf(d, 'proxy-groups')!.items as Parameters<typeof setUse>[1][]
      setUse(d, groups[0]!, 'sub', false)
    })
    expect(removed).toContain('- {name: 选择, type: select, proxies: [a]}')
  })
})

describe('itemText', () => {
  it('prints one item as block YAML without the comment above it', () => {
    const text = `proxies:\n  # 备用\n  - {name: a, type: vmess, server: x, port: 1, ws-opts: {path: /}}\n`
    const doc = parseDoc(text)
    const item = seqOf(doc, 'proxies')!.items[0] as Parameters<typeof itemText>[0]
    expect(itemText(item, text)).toBe(
      'name: a\ntype: vmess\nserver: x\nport: 1\nws-opts: {path: /}\n',
    )
  })
})

describe('small helpers', () => {
  it('formats addresses', () => {
    expect(address('a.com', 443)).toBe('a.com:443')
    expect(address('2001:db8::1', '443')).toBe('[2001:db8::1]:443')
    expect(address(undefined, 1)).toBe('')
  })
  it('recognises a pasted subscription link', () => {
    expect(looksLikeSubscription('  https://a.com/sub?t=1 \n')).toBe('https://a.com/sub?t=1')
    expect(looksLikeSubscription('vless://x@y:1')).toBeNull()
    expect(looksLikeSubscription('https://a.com\nhttps://b.com')).toBeNull()
  })
})
