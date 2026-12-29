import { describe, expect, it } from 'vitest'

import {
  downloadHint,
  formatHeaders,
  isPage,
  nameFromURL,
  parseHeaders,
  usageView,
  validProxy,
} from './subscription'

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

  it('explains failed downloads', () => {
    const [direct, through] = [
      { proxy: false, saved: true },
      { proxy: true, saved: true },
    ]
    expect(downloadHint('服务器返回 HTTP 403', direct)).toContain('下载设置')
    expect(downloadHint('服务器返回 HTTP 403', through)).toContain('代理 IP')
    expect(downloadHint('服务器返回 HTTP 404', direct)).toContain('失效')
    expect(downloadHint('服务器返回 HTTP 502', direct)).toContain('自动重试')
    expect(downloadHint('服务器返回 HTTP 502', { proxy: false, saved: false })).toContain(
      '请稍后重试',
    )
    expect(downloadHint('无法连接：connection refused', direct)).toContain('下载设置')
    expect(downloadHint('通过代理无法连接：connection refused', through)).toContain('代理服务状态')
    expect(downloadHint('服务器未返回内容', direct)).toBeNull()
    expect(downloadHint(undefined, direct)).toBeNull()
  })

  it('says how to get nodes from what is no subscription, unless it was one before', () => {
    for (const [error, page] of [
      ['内容是网页，不是订阅，请检查地址', true],
      ['无法识别订阅的格式', false],
      ['订阅内容缺少 proxies 字段', false],
    ] as const) {
      expect(isPage(error)).toBe(page)
      expect(downloadHint(error, { proxy: false, saved: false })).toContain('解析脚本')
      expect(downloadHint(error, { proxy: false, saved: true })).toBeNull()
    }
    expect(isPage(undefined)).toBe(false)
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
