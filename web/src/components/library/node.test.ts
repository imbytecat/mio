import { describe, expect, it } from 'vitest'
import { parse, stringify } from 'yaml'

import { parseDoc, root } from '@/lib/yaml/doc'

import {
  address,
  blankNode,
  checkNode,
  placeIn,
  PROTOCOLS,
  settingIn,
  summarize,
  typeLabel,
  withType,
} from './node'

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
      if (type === 'wireguard')
        Object.assign(n, { 'private-key': 'x', 'public-key': 'y', ip: '10.0.0.2' })
      expect(wrong(stringify(n)), type).toBe('')
      expect(wrong(stringify({ ...n, port: 65536 }))).toBe('端口范围为 1 到 65535')
    }
  })

  it('asks for the keys a protocol cannot do without', () => {
    const node = (type: string) => blankNode(type, 'test', 'us.example.net')
    expect(wrong(blankNode('ss'))).toBe('请填写服务器域名或 IP')
    for (const server of ['https://a.example', 'a.example/x', 'a b'])
      expect(wrong(blankNode('ss', '', server))).toMatch(/^服务器仅支持域名或 IP/)
    for (const type of ['ss', 'trojan', 'anytls']) expect(wrong(node(type))).toBe('请填写密码')
    for (const type of ['vmess', 'vless', 'tuic']) expect(wrong(node(type))).toBe('请填写 UUID')
    for (const type of ['http', 'socks5', 'hysteria2', 'naive']) expect(wrong(node(type))).toBe('')
    expect(wrong(node('ss').replace('aes-128-gcm', 'none'))).toBe('')
    expect(wrong(node('tuic') + 'token: x\n')).toBe('')
    expect(wrong(node('hysteria2').replace('port: 443', 'ports: 443-8443'))).toBe('')
    const wireguard = 'type: wireguard\nserver: a.example\nport: 51820\nprivate-key: x\n'
    expect(wrong(node('wireguard'))).toBe('请填写私钥')
    expect(wrong(wireguard)).toBe('请填写服务器公钥')
    expect(wrong(`${wireguard}public-key: y\n`)).toBe('请填写本机地址')
    expect(wrong(`${wireguard}public-key: y\nipv6: fd00::2\n`)).toBe('')
    expect(wrong('name: w\ntype: wireguard\npeers: [{server: a.example}]\n')).toBe('')
  })

  it('wants the rest of REALITY gone with its key', () => {
    const vless = (reality: object) =>
      stringify({
        type: 'vless',
        server: 'a.example',
        port: 443,
        uuid: 'x',
        'reality-opts': reality,
      })
    for (const rest of [{ 'short-id': 'ab' }, { 'support-x25519mlkem768': true }]) {
      expect(checkNode(vless(rest))).toHaveProperty('at', 'reality-opts.public-key')
      expect(wrong(vless({ 'public-key': 'x', ...rest }))).toBe('')
    }
    expect(wrong(vless({}))).toBe('')
    // The server takes this for none.
    expect(wrong(vless({ public_key: '', 'short-id': 'ab' }))).toBe('')
  })

  it('says what is missing', () => {
    expect(wrong('- a')).toBe('应为键值映射，例如 name: 香港')
    expect(wrong('name: a')).toBe('请填写节点类型，例如 type: ss')
    expect(wrong('name: a\ntype: nope')).toBe('暂不支持节点类型 nope')
    expect(checkNode('type: direct')).toEqual({ error: '请填写节点名称', at: 'name' })
    expect(checkNode(blankNode('ss'))).toHaveProperty('at', 'server')
    expect(wrong('name: a\ntype: ss\nserver: [b\n')).toMatch(/^YAML 格式有误：/)
  })

  it('leaves the rest to the server', () => {
    expect(checkNode('name: d\ntype: direct')).toHaveProperty('name', 'd')
    expect(checkNode('name: w\ntype: ssh')).toHaveProperty('name', 'w')
    expect(checkNode('type: http\nserver: b.example\nport: 1')).toHaveProperty('name', 'b.example')
  })
})

it('finds settings by the names a node has for them, as the server does', () => {
  const { contents } = parseDoc(
    'Type: SS\nserver: a.example\nSERVER: b.example\nskip_cert_verify: true\nws_opts: {headers: {host: c.example}}\n',
  )
  expect(settingIn(contents, 'type')).toBe('SS')
  expect(settingIn(contents, 'server')).toBe('a.example')
  expect(settingIn(contents, 'skip-cert-verify')).toBe(true)
  expect(settingIn(contents, 'ws-opts.headers.Host')).toBe('c.example')
  expect(settingIn(contents, 'ws-opts.path')).toBeUndefined()
  expect(settingIn(undefined, 'name')).toBeUndefined()
  // Those it does not have get the usual ones.
  expect(placeIn(contents, 'ws-opts.path')).toEqual(['ws_opts', 'path'])
  expect(placeIn(contents, 'grpc-opts.grpc-service-name')).toEqual([
    'grpc-opts',
    'grpc-service-name',
  ])
  expect(wrong('Type: ss\nServer: a.example\nPort: 443\nPassword: x\n')).toBe('')
  expect(
    parse(withType(['Type: ss\nServer: a.example\nPort: 8388\nPassword: x\n'], 'trojan')),
  ).toMatchObject({ server: 'a.example', port: 8388, password: 'x' })
})

it('knows what other apps call some settings', () => {
  const at = (text: string, setting: string) => placeIn(parseDoc(text).contents, setting)
  expect(at('{type: hysteria2, auth: x}', 'password')).toEqual(['auth'])
  expect(at('{type: hysteria2, auth: x, Password: y}', 'password')).toEqual(['Password'])
  expect(at('{type: hysteria2}', 'password')).toEqual(['password'])
  expect(at('{type: wireguard, keepalive: 25}', 'persistent-keepalive')).toEqual(['keepalive'])
  // It is another setting there, or none at all.
  expect(at('{type: anytls, auth: x}', 'password')).toEqual(['password'])
})

it('starts with nothing that is not there to see', () => {
  const blank = { name: '', server: '', port: 443, uuid: '', password: '' }
  expect(parse(blankNode('tuic'))).toEqual({ ...blank, type: 'tuic' })
})

it('has a switch for UDP only where that makes a difference', () => {
  const switched = (type: string) => 'udp' in parse(blankNode(type))
  expect(PROTOCOLS.filter((type) => !switched(type))).toEqual([
    'hysteria2',
    'tuic',
    'naive',
    'http',
  ])
})

describe('a node that becomes one of another type', () => {
  const ss = `# 家里\nname: A\ntype: ss\nserver: a.example\nport: 8388\ncipher: aes-256-gcm\npassword: "0123"\n`

  it('is the same server', () => {
    expect(parse(withType([ss], 'trojan'))).toEqual({
      ...parse(blankNode('trojan')),
      name: 'A',
      server: 'a.example',
      port: 8388,
      password: '0123',
    })
    expect(parse(withType([ss], 'vless'))).toMatchObject({ server: 'a.example', uuid: '' })
    expect(parse(withType([ss], 'vless'))).not.toHaveProperty('password')
    const http = 'type: http\nusername: me\n'
    expect(parse(withType([blankNode('ss'), http], 'http'))).toMatchObject({ username: 'me' })
  })

  it('has the usual port of its type, unless another one was chosen', () => {
    const port = (text: string) => parse(text).port
    const wireguard = withType([blankNode('ss')], 'wireguard')
    expect(port(wireguard)).toBe(51820)
    expect(port(withType([wireguard, blankNode('ss')], 'ss'))).toBe(443)
    expect(port(withType([ss], 'wireguard'))).toBe(8388)
    expect(port(withType([ss.replace('8388', '443')], 'trojan'))).toBe(443)
    // It was changed to the usual one.
    expect(port(withType([withType([ss], 'trojan').replace('8388', '443'), ss], 'ss'))).toBe(443)
  })

  it('has what was only written for a type again, on the server there is now', () => {
    const trojan = withType([ss], 'trojan')
      .replace('a.example', 'b.example')
      .replace('0123', '4567')
    expect(withType([trojan, ss], 'ss')).toBe(
      ss.replace('a.example', 'b.example').replace('0123', '4567'),
    )
  })

  it('has what was written before a type without it', () => {
    const vmess = withType([ss], 'vmess')
    for (const type of ['ss', 'trojan', 'http'])
      expect(parse(withType([vmess, ss], type))).toMatchObject({ type, password: '0123' })
  })

  it('does not have again what was taken out since', () => {
    const http = 'type: http\nserver: a.example\nusername: me\n'
    const without = parse(withType(['type: socks5\nserver: a.example\n', http], 'http'))
    expect(without).toEqual({ type: 'http', server: 'a.example' })
    // Shadowsocks never had one.
    expect(parse(withType([ss, http], 'http'))).toMatchObject({ username: 'me' })
  })
})

describe('a node in a list', () => {
  it('says whether it is on, in any way there is to write that', () => {
    for (const written of ['disabled: true', 'Disabled: true', 'disabled: "true"'])
      expect(summarize(root(parseDoc(`{name: a, ${written}}`))).disabled, written).toBe(true)
    for (const written of ['disabled: false', 'port: 1'])
      expect(summarize(root(parseDoc(`{name: a, ${written}}`))).disabled, written).toBe(false)
  })

  it('has an address', () => {
    expect(address('a.com', 443)).toBe('a.com:443')
    expect(address('2001:db8::1', '443')).toBe('[2001:db8::1]:443')
    expect(address('a.com')).toBe('a.com')
    expect(address('a.com', 0)).toBe('a.com')
    expect(address(undefined, 1)).toBe('')
  })

  it('names its type', () => {
    expect(typeLabel('Hysteria2')).toBe('Hysteria2')
    expect(typeLabel('ss')).toBe('Shadowsocks')
    expect(typeLabel('nope')).toBe('nope')
  })
})
