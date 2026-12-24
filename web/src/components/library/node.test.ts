import { describe, expect, it } from 'vitest'
import { parse, stringify } from 'yaml'

import { address, blankNode, checkNode, PROTOCOLS, typeLabel } from './node'

const wrong = (text: string) => {
  const check = checkNode(text)
  return 'error' in check ? check.error : ''
}

describe('a node as typed', () => {
  it('starts with defaults specific to each protocol', () => {
    for (const type of PROTOCOLS) {
      const n = parse(blankNode(type, 'Paris', 'edge.example.net', 8080))
      expect(n).toMatchObject({ type, server: 'edge.example.net', port: 8080 })
      if ('uuid' in n) n.uuid = 'e47a7af0-0b71-4543-9797-60f8dd0e5a11'
      if ('password' in n) n.password = 'test value'
      expect(wrong(stringify(n)), type).toBe('')
      expect(wrong(stringify({ ...n, port: 65536 }))).toBe('端口范围为 1 到 65535')
    }
  })

  it('asks for the keys a protocol cannot do without', () => {
    const node = (type: string) => blankNode(type, 'test', 'us.example.net')
    expect(wrong(blankNode('ss'))).toBe('请填写服务器域名或 IP')
    for (const type of ['ss', 'trojan', 'anytls']) expect(wrong(node(type))).toBe('请填写密码')
    for (const type of ['vmess', 'vless', 'tuic']) expect(wrong(node(type))).toBe('请填写 UUID')
    for (const type of ['http', 'socks5', 'hysteria2']) expect(wrong(node(type))).toBe('')
    expect(wrong(node('ss').replace('aes-128-gcm', 'none'))).toBe('')
    expect(wrong(node('tuic') + 'token: x\n')).toBe('')
    expect(wrong(node('hysteria2').replace('port: 443', 'ports: 443-8443'))).toBe('')
  })

  it('says what is missing', () => {
    expect(wrong('- a')).toBe('应为键值映射，例如 name: 香港')
    expect(wrong('name: a')).toBe('请填写节点类型，例如 type: ss')
    expect(wrong('name: a\ntype: nope')).toBe('不支持节点类型「nope」')
    expect(wrong('type: direct')).toBe('请填写节点名称')
    expect(wrong('name: a\ntype: ss\nserver: [b\n')).toMatch(/^YAML 格式有误：/)
  })

  it('leaves the rest to the server', () => {
    expect(checkNode('name: d\ntype: direct')).toHaveProperty('name', 'd')
    expect(checkNode('name: w\ntype: wireguard')).toHaveProperty('name', 'w')
    expect(checkNode('type: http\nserver: b.example\nport: 1')).toHaveProperty('name', 'b.example')
  })
})

describe('a node in a list', () => {
  it('has an address', () => {
    expect(address('a.com', 443)).toBe('a.com:443')
    expect(address('2001:db8::1', '443')).toBe('[2001:db8::1]:443')
    expect(address('a.com')).toBe('a.com')
    expect(address(undefined, 1)).toBe('')
  })

  it('names its type', () => {
    expect(typeLabel('Hysteria2')).toBe('Hysteria2')
    expect(typeLabel('ss')).toBe('Shadowsocks')
    expect(typeLabel('nope')).toBe('nope')
  })
})
