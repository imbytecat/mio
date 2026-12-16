import { describe, expect, it } from 'vitest'

import { edit, mapOf, parseDoc } from '@/lib/yaml'

import { ensureMapAt, readAt, writeAt, writeEntry, writeListAt } from './model'
import { checkIPServer, checkPort, checkServer, isCIDR, isExposed, serverHost } from './validate'

const base = `# 配置
mixed-port: 7890
dns:
  enable: true
  nameserver:
    - https://doh.pub/dns-query # 腾讯
    - "tls://223.5.5.5:853"
  fake-ip-filter: ['+.lan', '*.local']
proxies: []
rules:
  - MATCH,DIRECT
`

describe('writeAt', () => {
  it('puts a new general key with the general keys', () => {
    const out = edit(base, (doc) => writeAt(doc, ['allow-lan'], true))!
    expect(out).toContain('mixed-port: 7890\nallow-lan: true\ndns:')
  })

  it('puts a new block before the proxy sections', () => {
    const out = edit(base, (doc) => writeAt(doc, ['tun', 'enable'], true))!
    expect(out).toMatch(/tun:\n {2}enable: true\nproxies: \[\]/)
  })

  it('removes a key and the mapping it leaves empty', () => {
    const added = edit(base, (doc) => writeAt(doc, ['profile', 'store-selected'], false))!
    expect(added).toContain('profile:\n  store-selected: false')
    const out = edit(added, (doc) => writeAt(doc, ['profile', 'store-selected'], undefined))!
    expect(out).not.toContain('profile')
  })

  it('keeps comments and unrelated keys', () => {
    const out = edit(base, (doc) => writeAt(doc, ['dns', 'ipv6'], false))!
    expect(out).toContain('# 配置')
    expect(out).toContain('# 腾讯')
    expect(out).toContain('  ipv6: false')
    expect(out).toContain('rules:\n  - MATCH,DIRECT')
  })

  it('preserves legacy keys during unrelated changes and writes canonical DNS modes', () => {
    const legacy =
      'dns:\n  enable: true\n  enhanced-mode: redir-host\n  fallback-filter:\n    geosite: [private] # legacy\n'
    const out = edit(legacy, (doc) => {
      writeAt(doc, ['dns', 'enhanced-mode'], 'fake-ip')
      writeAt(doc, ['dns', 'fake-ip-filter-mode'], 'whitelist')
      writeAt(doc, ['dns', 'fallback-filter', 'geoip-code'], 'JP')
    })!
    expect(out).toContain('    geosite: [private] # legacy')
    expect(out).toContain('enhanced-mode: fake-ip')
    expect(out).toContain('fake-ip-filter-mode: whitelist')
    expect(out).not.toContain('Fake IP')
    const clean = edit(base, (d) => writeAt(d, ['dns', 'fallback-filter', 'geoip-code'], 'CN'))
    expect(clean).not.toContain('geosite:')
  })

  it('fills an empty block', () => {
    const out = edit('dns:\nrules: []\n', (doc) => writeAt(doc, ['dns', 'enable'], true))!
    expect(out).toBe('dns:\n  enable: true\nrules: []\n')
  })
})

describe('writeListAt', () => {
  it('keeps item comments and quoting when reordering', () => {
    const out = edit(base, (doc) =>
      writeListAt(doc, ['dns', 'nameserver'], ['tls://223.5.5.5:853', 'https://doh.pub/dns-query']),
    )!
    expect(out).toContain(
      '  nameserver:\n    - "tls://223.5.5.5:853"\n    - https://doh.pub/dns-query # 腾讯\n',
    )
  })

  it('keeps the comment of an item edited in place', () => {
    const out = edit(base, (doc) =>
      writeListAt(
        doc,
        ['dns', 'nameserver'],
        ['https://dns.alidns.com/dns-query', 'tls://223.5.5.5:853'],
      ),
    )!
    expect(out).toContain('- https://dns.alidns.com/dns-query # 腾讯')
  })

  it('keeps a flow list flow and quotes new items like the others', () => {
    const out = edit(base, (doc) =>
      writeListAt(doc, ['dns', 'fake-ip-filter'], ['+.lan', '*.local', '+.home']),
    )!
    expect(out).toContain("fake-ip-filter: ['+.lan', '*.local', '+.home']")
  })

  it('writes a new short list inline, next to its siblings', () => {
    const out = edit('tun:\n  enable: true\n', (doc) =>
      writeListAt(doc, ['tun', 'dns-hijack'], ['any:53']),
    )!
    expect(out).toBe('tun:\n  enable: true\n  dns-hijack: [ any:53 ]\n')
    expect(readAt(parseDoc(out), ['tun', 'dns-hijack'])).toEqual(['any:53'])
  })

  it('places a new top-level list with the general keys', () => {
    const out = edit(base, (doc) => writeListAt(doc, ['authentication'], ['a:b']))!
    expect(out.indexOf('authentication')).toBeLessThan(out.indexOf('dns:'))
  })

  it('removes the key for an empty list', () => {
    const out = edit(base, (doc) => writeListAt(doc, ['dns', 'fake-ip-filter'], []))!
    expect(out).not.toContain('fake-ip-filter')
  })

  it('writes numbers as numbers', () => {
    const out = edit('sniffer:\n  enable: true\n', (doc) =>
      writeListAt(doc, ['sniffer', 'sniff', 'HTTP', 'ports'], [80, '8080-8880']),
    )!
    expect(out).toContain('sniff:\n    HTTP:\n      ports: [ 80, 8080-8880 ]')
  })
})

describe('writeEntry', () => {
  it('writes one value plainly and several as a list', () => {
    const one = edit('hosts:\n  a.lan: 1.1.1.1\n', (doc) => {
      const map = ensureMapAt(doc, ['hosts'])
      writeEntry(doc, map, 'b.lan', ['2.2.2.2'])
      writeEntry(doc, map, 'a.lan', ['1.1.1.1', '3.3.3.3'])
    })!
    expect(one).toContain('b.lan: 2.2.2.2')
    expect(one).toContain('a.lan: [ 1.1.1.1, 3.3.3.3 ]')
  })

  it('keeps a list a list', () => {
    const out = edit('dns:\n  nameserver-policy:\n    geosite:cn:\n      - 223.5.5.5\n', (doc) => {
      const map = mapOf(doc, 'dns')!.get('nameserver-policy', true)
      writeEntry(doc, map as never, 'geosite:cn', ['119.29.29.29'])
    })!
    expect(out).toContain('geosite:cn:\n      - 119.29.29.29')
  })
})

describe('validate', () => {
  it('reads server hosts', () => {
    expect(serverHost('tls://1.1.1.1:853')).toBe('1.1.1.1')
    expect(serverHost('https://[2400:3200::1]/dns-query')).toBe('2400:3200::1')
    expect(serverHost('2400:3200::1')).toBe('2400:3200::1')
    expect(serverHost('223.5.5.5:53')).toBe('223.5.5.5')
    expect(serverHost('https://doh.pub/dns-query#DIRECT')).toBe('doh.pub')
  })

  it('wants IP addresses for default-nameserver', () => {
    expect(checkIPServer('223.5.5.5')).toBeNull()
    expect(checkIPServer('tls://1.1.1.1:853')).toBeNull()
    expect(checkIPServer('system')).toBeNull()
    expect(checkIPServer('https://doh.pub/dns-query')).not.toBeNull()
  })

  it('knows the schemes Mihomo supports', () => {
    expect(checkServer('quic://dns.adguard.com')).toBeNull()
    expect(checkServer('system')).toBeNull()
    expect(checkServer('dhcp://en0')).toBeNull()
    expect(checkServer('h3://1.1.1.1')).not.toBeNull()
  })

  it('checks ports, ranges and networks', () => {
    expect(checkPort('443')).toBeNull()
    expect(checkPort('8080-8880')).toBeNull()
    expect(checkPort('70000')).not.toBeNull()
    expect(checkPort('9-1')).not.toBeNull()
    expect(isCIDR('198.18.0.1/16', 4)).toBe(true)
    expect(isCIDR('fc00::/7', 4)).toBe(false)
    expect(isCIDR('fc00::/7')).toBe(true)
    expect(isCIDR('10.0.0.0/33')).toBe(false)
  })

  it('tells local listeners from exposed ones', () => {
    expect(isExposed('127.0.0.1:9090')).toBe(false)
    expect(isExposed('[::1]:9090')).toBe(false)
    expect(isExposed('localhost:9090')).toBe(false)
    expect(isExposed(':9090')).toBe(true)
    expect(isExposed('0.0.0.0:9090')).toBe(true)
  })
})
