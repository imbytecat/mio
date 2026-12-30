import { describe, expect, it } from 'vitest'

import {
  formatHeaders,
  isForeign,
  joined,
  nameFromURL,
  parseHeaders,
  subscriptionsIn,
  usageView,
  validProxy,
} from './subscription'

describe('the links of subscriptions', () => {
  const link = 'https://sub.example.com/link/a?clash=1'

  it('are all there is in a text, one per line', () => {
    expect(subscriptionsIn(` ${link}\n`)).toEqual([link])
    expect(subscriptionsIn(`${link}\r\n\nhttp://b.example/x\n${link}`)).toEqual([
      link,
      'http://b.example/x',
    ])
    for (const text of ['', 'https://', `${link}\nss://a@b.example:1`, 'proxies: []'])
      expect(subscriptionsIn(text)).toEqual([])
  })

  it('join those there are, and make room for anything else', () => {
    const other = 'https://b.example/sub'
    expect(joined(link, other)).toBe(`${link}\n${other}`)
    expect(joined(`${link}\n${other}`, link)).toBe(`${link}\n${other}`)
    expect(joined('', link)).toBe(link)
    expect(joined(link, 'ss://a@b.example:1')).toBe('ss://a@b.example:1')
    expect(joined('ss://a@b.example:1', link)).toBe(link)
  })

  it('are told from those of proxies, as the server does', () => {
    for (const proxy of [
      'http://hp.example.com:8080',
      'https://user:pw@hp.example.com:443/?peer=sni.example.com#P',
      'http://[2001:db8::1]:8080/#香港',
    ])
      expect(subscriptionsIn(proxy)).toEqual([])
    for (const sub of [
      'https://sub.example.com',
      'https://sub.example.com:2096/?token=a',
      'http://192.168.1.2:25500/sub',
      'https://user:pw@sub.example.com/x',
    ])
      expect(subscriptionsIn(sub)).toEqual([sub])
  })
})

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
  it('are written one per line', () => {
    const headers = { 'User-Agent': ['clash.meta'], Accept: ['a', 'b'] }
    const text = formatHeaders(headers)
    expect(text).toBe('User-Agent: clash.meta\nAccept: a\nAccept: b')
    expect(parseHeaders(text)).toEqual({ headers })
    expect(formatHeaders()).toBe('')
  })
  it('need a name and a colon', () => {
    expect(parseHeaders('no colon')).toEqual({ error: '“no colon”应使用“名称: 值”格式' })
    expect(parseHeaders('bad name: x')).toEqual({ error: '“bad name”不是有效的请求头名称' })
    expect(parseHeaders('\n  \n')).toEqual({ headers: {} })
  })
})

describe('downloads', () => {
  it('takes proxies the way the server does', () => {
    for (const ok of [
      'http://127.0.0.1:7890',
      'socks5://u:p@h:1080',
      '192.168.1.2:7890',
      'proxy.lan:8080',
    ])
      expect(validProxy(ok)).toBe(true)
    for (const bad of ['ftp://h:21', '127.0.0.1', 'http://', 'http://h/path'])
      expect(validProxy(bad)).toBe(false)
  })

  it('tells what is no subscription, but may have nodes for a script', () => {
    const state = { status: 'error' as const, count: 0, fetched: 1 }
    expect(isForeign(state)).toBe(true)
    // There is nothing at all, a subscription without a node, or what was there before.
    expect(isForeign({ ...state, fetched: 0 })).toBe(false)
    expect(isForeign({ ...state, format: 'Mihomo' })).toBe(false)
    expect(isForeign({ ...state, status: 'stale' })).toBe(false)
  })
})

describe('usageView', () => {
  const now = Date.UTC(2026, 0, 1)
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
