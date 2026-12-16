import { it, describe, expect } from 'vitest'
import { parse, stringify } from 'yaml'

import { blankNode, manualError } from './node-fields'

describe('single node form', () => {
  it('starts with defaults specific to each protocol', () => {
    for (const type of [
      'ss',
      'vmess',
      'vless',
      'tuic',
      'trojan',
      'anytls',
      'hysteria2',
      'http',
      'socks5',
    ]) {
      const n = parse(blankNode(type, 'Paris', 'edge.example.net', 8080))
      expect(n.server).toBe('edge.example.net')
      expect(n.port).toBe(8080)
      if ('uuid' in n) n.uuid = 'e47a7af0-0b71-4543-9797-60f8dd0e5a11'
      if ('password' in n) n.password = 'test value'
      expect(manualError(stringify(n)), type).toBe('')
      expect(manualError(stringify({ ...n, port: 65536 }))).toContain('端口')
    }
  })
  it('requires keys for authenticated protocols but allows HTTP without a password', () => {
    expect(manualError(blankNode('ss'))).toContain('服务器')
    expect(manualError(blankNode('ss', 'test', 'us.example.net'))).toContain('密码')
    expect(manualError(blankNode('vless', 'test', 'us.example.net'))).toContain('UUID')
    expect(manualError(blankNode('http', 'test', 'us.example.net'))).toBe('')
  })
})
