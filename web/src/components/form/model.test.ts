import { describe, expect, it } from 'vitest'

import { mapOf } from '@/lib/config'
import { edit, parseDoc } from '@/lib/yaml/doc'

import {
  ensureMapAt,
  itemsOf,
  optionOf,
  readAt,
  splitItems,
  writeAt,
  writeEntry,
  writeListAt,
  type Path,
} from './model'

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

  it('leaves what is commented out, and what is said behind the value', () => {
    const off = `dns:
  nameserver:
    # - 223.5.5.5
  # 备用
  fallback: 8.8.8.8 # 谷歌
  proxy-server-nameserver: # 以后
`
    const set = (text: string, key: string, items: string[]) =>
      edit(text, (doc) => writeListAt(doc, ['dns', key], items))!
    const one = set(off, 'nameserver', ['1.1.1.1'])
    expect(one).toBe(off.replace('    # - 223', '    - 1.1.1.1\n    # - 223'))
    expect(set(one, 'nameserver', [])).toBe(off)
    expect(set(off, 'fallback', ['8.8.8.8', '1.1.1.1'])).toContain(
      '  # 备用\n  fallback: [ 8.8.8.8, 1.1.1.1 ] # 谷歌\n',
    )
    expect(set(off, 'proxy-server-nameserver', ['1.1.1.1'])).toContain(
      '  proxy-server-nameserver: [ 1.1.1.1 ] # 以后\n',
    )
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

  it('keeps what is said about the value', () => {
    const text = 'hosts:\n  a.lan: 1.1.1.1 # 路由器\n  # b.lan: 2.2.2.2\n'
    const two = edit(text, (doc) =>
      writeEntry(doc, ensureMapAt(doc, ['hosts']), 'a.lan', ['1.1.1.1', '3.3.3.3']),
    )
    expect(two).toBe(text.replace('1.1.1.1', '[ 1.1.1.1, 3.3.3.3 ]'))
    expect(edit(text, (doc) => writeAt(doc, ['hosts', 'a.lan'], undefined))).toBe(
      'hosts:\n  # b.lan: 2.2.2.2\n',
    )
  })

  it('keeps a list a list', () => {
    const out = edit('dns:\n  nameserver-policy:\n    geosite:cn:\n      - 223.5.5.5\n', (doc) => {
      const map = mapOf(doc, 'dns')!.get('nameserver-policy', true)
      writeEntry(doc, map as never, 'geosite:cn', ['119.29.29.29'])
    })!
    expect(out).toContain('geosite:cn:\n      - 119.29.29.29')
  })
})

describe('what a removal leaves empty', () => {
  const set = (text: string, path: Path, v: unknown) => edit(text, (doc) => writeAt(doc, path, v))!

  it('goes, unless it has comments', () => {
    const sniff = ['sniffer', 'sniff', 'HTTP', 'override-destination']
    const out = set(set(base, sniff, true), ['tun', 'mtu'], 1400)
    const one = set(out, sniff, undefined)
    expect(one).not.toContain('sniff')
    expect(set(one, ['tun', 'mtu'], undefined)).toBe(base)

    const noted = 'sniffer:\n  # 旁路由\n  sniff:\n    HTTP:\n      ports: 80\n'
    const left = set(noted, ['sniffer', 'sniff', 'HTTP', 'ports'], undefined)
    expect(left).toContain('# 旁路由')
    expect(left).not.toContain('HTTP')
  })

  it('stays when it is one of a list', () => {
    const text = 'proxy-groups:\n  - {name: Auto, type: url-test}\n'
    const hidden = ['proxy-groups', 0, 'hidden']
    const out = set(text, hidden, true)
    expect(out).toBe('proxy-groups:\n  - {name: Auto, type: url-test, hidden: true}\n')
    expect(readAt(parseDoc(out), hidden)).toBe(true)
    expect(set(out, hidden, undefined)).toBe(text)
    expect(set('proxy-groups:\n  - {hidden: true}\n', hidden, undefined)).toBe(
      'proxy-groups:\n  - {}\n',
    )
  })
})

describe('optionOf', () => {
  it('reads a word in any case', () => {
    const options = [{ value: 'strict' }, { value: 'off' }]
    expect(optionOf(options, 'Strict')?.value).toBe('strict')
    expect(optionOf(options, 'other')).toBeUndefined()
  })
})

describe('splitItems', () => {
  it('parts what is typed or pasted by lines and commas', () => {
    expect(splitItems(' a.com, +.lan，b.com\n\n c.com ,\r\n', true)).toEqual([
      'a.com',
      '+.lan',
      'b.com',
      'c.com',
    ])
    expect(splitItems('DOMAIN,a.com,real-ip\nMATCH,fake-ip', false)).toEqual([
      'DOMAIN,a.com,real-ip',
      'MATCH,fake-ip',
    ])
  })

  it('leaves several sets in one entry together', () => {
    for (const one of ['rule-set:a,b', 'geosite:cn,category-ads@cn', 'RULE-SET:a,b,c'])
      expect(splitItems(one, true)).toEqual([one])
    expect(splitItems('+.lan, geosite:cn,google, rule-set:a', true)).toEqual([
      '+.lan',
      'geosite:cn,google',
      'rule-set:a',
    ])
  })
})

describe('the outbound behind an address', () => {
  it('may have a Chinese comma in its name', () => {
    expect(splitItems('1.1.1.1#香港，日本, 8.8.8.8#代理', true)).toEqual([
      '1.1.1.1#香港，日本',
      '8.8.8.8#代理',
    ])
    for (const one of [
      'tls://1.1.1.1#甲，乙，丙',
      'https://a.b/dns-query#你好，世界&ecs=1.2.3.0/24',
    ])
      expect(splitItems(one, true)).toEqual([one])
  })

  it('ends where another address starts', () => {
    expect(splitItems('1.1.1.1#代理，8.8.8.8，tls://9.9.9.9#香港，日本', true)).toEqual([
      '1.1.1.1#代理',
      '8.8.8.8',
      'tls://9.9.9.9#香港，日本',
    ])
  })
})

describe('itemsOf', () => {
  it('keeps the place of each text', () => {
    expect(itemsOf(['', 'a', null, 1])).toEqual([
      { text: 'a', at: 1 },
      { text: '1', at: 3 },
    ])
    expect(itemsOf('a')).toEqual([{ text: 'a', at: 0 }])
    expect(itemsOf(undefined)).toEqual([])
  })
})
