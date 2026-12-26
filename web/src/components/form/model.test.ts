import { describe, expect, it } from 'vitest'

import { edit, mapOf } from '@/lib/config'
import { parseDoc } from '@/lib/yaml/doc'

import {
  ensureMapAt,
  itemsOf,
  optionOf,
  ownSetting,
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
    // The section of a client says something else with nothing than with an empty list.
    const own = 'sing-box:\n  dns:\n    rules:\n      - a\n      # - b\n'
    const none = edit(own, (doc) => writeListAt(doc, ['sing-box', 'dns', 'rules'], []))!
    expect(parseDoc(none).toJSON()).toEqual({ 'sing-box': { dns: { rules: [] } } })
    expect(none).toContain('# - b')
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

describe('the section of a client', () => {
  const mtu = ['sing-box', 'inbounds', 'tun-in', 'mtu']
  const set = (text: string, path: Path, v: unknown) => edit(text, (doc) => writeAt(doc, path, v))!

  it('goes to the end, parted from the others like they are', () => {
    const out = set(base, ['dae', 'global', 'dial_mode'], 'domain+')
    expect(out).toBe(`${base}dae:\n  global:\n    dial_mode: domain+\n`)
    // In front of the ones that come after it.
    expect(set(out, mtu, 1400)).toContain(
      '  - MATCH,DIRECT\nsing-box:\n  inbounds:\n    tun-in:\n      mtu: 1400\ndae:\n',
    )
    const spaced = 'mode: rule\n\ndns:\n  enable: true\n\nrules:\n  - MATCH,DIRECT\n'
    expect(set(spaced, ['mihomo', 'unified-delay'], true)).toBe(
      `${spaced}\nmihomo:\n  unified-delay: true\n`,
    )
  })

  it('goes with its last setting, unless it has comments', () => {
    const out = set(set(base, mtu, 1400), ['sing-box', 'route', 'find_process'], true)
    const one = set(out, mtu, undefined)
    expect(one).toBe(`${base}sing-box:\n  route:\n    find_process: true\n`)
    expect(set(one, ['sing-box', 'route', 'find_process'], undefined)).toBe(base)

    const noted = 'dae:\n  # 旁路由\n  global:\n    dial_mode: ip\n'
    const left = set(noted, ['dae', 'global', 'dial_mode'], undefined)
    expect(left).toContain('# 旁路由')
    expect(left).not.toContain('global')
  })

  const list = `sing-box:
  inbounds:
    - {tag: mine, type: http}
    - tag: tun-in # TUN
      mtu: 1400
`

  it('may have a list where the form has a mapping by tag', () => {
    expect(readAt(parseDoc(list), mtu)).toBe(1400)
    expect(set(list, [...mtu.slice(0, -1), 'udp_timeout'], '5m')).toBe(
      `${list}      udp_timeout: 5m\n`,
    )
    // An entry with nothing but its name says nothing.
    expect(set(list, mtu, undefined)).toBe(
      'sing-box:\n  inbounds:\n    - {tag: mine, type: http}\n',
    )
    expect(set(list, ['sing-box', 'inbounds', 'mixed-in', 'listen_port'], 7890)).toBe(
      `${list}    - tag: mixed-in\n      listen_port: 7890\n`,
    )
  })

  it('stays inside a group written on one line', () => {
    const text = 'proxy-groups:\n  - {name: Auto, type: url-test}\n'
    const hidden = ['proxy-groups', 0, 'mihomo', 'hidden']
    const out = set(text, hidden, true)
    expect(out).toBe('proxy-groups:\n  - {name: Auto, type: url-test, mihomo: {hidden: true}}\n')
    expect(set(out, hidden, undefined)).toBe(text)
  })
})

describe('ownSetting', () => {
  const state = (text: string, path: string, kind: 'switch' | 'text' | 'list' = 'text') =>
    ownSetting(parseDoc(text), ['sing-box'], { path: path.split('.'), kind }).state

  it('tells what is not set', () => {
    expect(state('mode: rule\n', 'log.level')).toBe('unset')
    expect(state('sing-box:\n', 'log.level')).toBe('unset')
    expect(state('sing-box: {log: {output: a}}\n', 'log.level')).toBe('unset')
    expect(state('sing-box: {inbounds: [{tag: a}]}\n', 'inbounds.tun-in.mtu')).toBe('unset')
  })

  it('reads values that fit the form, in mappings and lists by tag', () => {
    expect(state('sing-box: {log: {level: warn}}\n', 'log.level')).toBe('set')
    expect(state('sing-box: {ntp: {enabled: "true"}}\n', 'ntp.enabled', 'switch')).toBe('set')
    expect(state('sing-box: {a: [b, c]}\n', 'a', 'list')).toBe('set')
    // One value is as good as a list of one.
    expect(state('sing-box: {a: b}\n', 'a', 'list')).toBe('set')
    expect(state('sing-box: {inbounds: {tun-in: {mtu: 9}}}\n', 'inbounds.tun-in.mtu')).toBe('set')
    expect(state('sing-box: {inbounds: [{tag: tun-in, mtu: 9}]}\n', 'inbounds.tun-in.mtu')).toBe(
      'set',
    )
  })

  it('leaves to YAML what a form cannot say', () => {
    // Another kind of value.
    expect(state('sing-box: {log: {level: [warn]}}\n', 'log.level')).toBe('other')
    expect(state('sing-box: {ntp: {enabled: maybe}}\n', 'ntp.enabled', 'switch')).toBe('other')
    expect(state('sing-box: {a: [{b: c}]}\n', 'a', 'list')).toBe('other')
    // Something else where the way to it leads.
    expect(state('sing-box: 3\n', 'log.level')).toBe('other')
    expect(state('sing-box: {log: 3}\n', 'log.level')).toBe('other')
    expect(state('sing-box: {inbounds: []}\n', 'inbounds.tun-in.mtu')).toBe('other')
    // Taken away, or going over what is generated in another way.
    expect(state('sing-box: {log: {level: null}}\n', 'log.level')).toBe('other')
    expect(state('sing-box: {log: null}\n', 'log.level')).toBe('other')
    expect(state('sing-box: {log!: {level: warn}}\n', 'log.level')).toBe('other')
    expect(state('sing-box: {a+: [b]}\n', 'a', 'list')).toBe('other')
    expect(state('sing-box: {+a: [b]}\n', 'a', 'list')).toBe('other')
  })
})

describe('optionOf', () => {
  const options = [{ value: 'strict' }, { value: 'off' }]
  it('reads a common setting in any case', () => {
    expect(optionOf(options, 'Strict')?.value).toBe('strict')
    expect(optionOf(options, 'other')).toBeUndefined()
  })
  it('reads the setting of a client as that does', () => {
    const own = { also: { none: 'off' }, anyCase: false }
    expect(optionOf(options, 'strict', own)?.value).toBe('strict')
    expect(optionOf(options, 'Strict', own)).toBeUndefined()
    expect(optionOf(options, 'none', own)?.value).toBe('off')
    expect(optionOf(options, 'NONE', { also: {}, anyCase: true })).toBeUndefined()
    expect(optionOf(options, 'OFF', { also: {}, anyCase: true })?.value).toBe('off')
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
