import { describe, expect, it } from 'vitest'

import { findKeyed, findNamed, mapOf } from '../config'
import { renameOutbound } from '../refs'
import { edit, parseDoc, root } from './doc'
import { num, setValue, str } from './values'

const NODE = (key: string, value: string) => `proxies:
  - name: a
    ${key}: ${value}
`

/** Changes something else in the node. */
const touch = (text: string) =>
  edit(text, (d) => setValue(d, findNamed(d, 'proxies', 'a')!.node, 'udp', true))

describe('numbers', () => {
  it('are written as they were read', () => {
    const numbers =
      '0 -0 7 +7 0123 0o17 0x1F 1.0 .5 5. 1.50 -1.25 12e45678 1e3 .inf .nan ' +
      '12345678901234567890 3.14159265358979323846'
    for (const written of numbers.split(' ')) {
      const text = NODE('password', written)
      expect(touch(text), written).toBe(`${text}    udp: true\n`)
      expect(str(findNamed(parseDoc(text), 'proxies', 'a')!.node.get('password'))).toBe(written)
    }
  })

  it('count as numbers all the same, as the server reads them', () => {
    const port = (written: string) =>
      num(findNamed(parseDoc(NODE('port', written)), 'proxies', 'a')!.node.get('port', true))
    for (const written of ['443', '+443', '443.0', '0x1BB', '4.43e2', '0673', '4_43', '"0443"'])
      expect(port(written), written).toBe(443)
    expect(['0443', '-010', '08', '1_000', 'x', '~'].map(port)).toEqual([
      291,
      -8,
      8,
      1000,
      null,
      null,
    ])
  })

  it('are written plainly once changed', () => {
    for (const written of ['0x1F', '1e3', '0123', '1.50', '"80"']) {
      const out = edit(NODE('port', written), (d) =>
        setValue(d, findNamed(d, 'proxies', 'a')!.node, 'port', 8080),
      )
      expect(out).toBe(NODE('port', '8080'))
    }
  })

  it('are told from texts that look like them', () => {
    const set = (written: string, password: string) =>
      edit(NODE('password', written), (d) =>
        setValue(d, findNamed(d, 'proxies', 'a')!.node, 'password', password),
      )
    // Typed again, it is no change. Anything else is text, as it was typed.
    expect(set('0123', '0123')).toBe(NODE('password', '0123'))
    expect(set('0123', '0124')).toBe(NODE('password', '"0124"'))
    expect(set('abc', '0123')).toBe(NODE('password', '"0123"'))
    expect(set('"0123"', '0124')).toBe(NODE('password', '"0124"'))
    expect(touch(NODE('password', '"0123"'))).toBe(`${NODE('password', '"0123"')}    udp: true\n`)
  })
})

describe('names that look like something else', () => {
  const text = `proxy-providers:
  001: {type: http, url: "mio://sources/a"}
  123: {type: http, url: "mio://sources/b"}
  true: {type: http, url: "mio://sources/c"}
  ~: {type: http, url: "mio://sources/d"}
  1e3: {type: http, url: "mio://sources/e"}
`
  it('are found and removed like any other', () => {
    for (const name of ['001', '123', 'true', '~', '1e3']) {
      expect(findKeyed(parseDoc(text), 'proxy-providers', name)?.name).toBe(name)
      const out = edit(text, (d) => mapOf(d, 'proxy-providers')!.delete(name))
      const line = text.split('\n').find((l) => l.startsWith(`  ${name}:`))!
      expect(out).toBe(text.replace(`${line}\n`, ''))
    }
  })

  it('stay as they are written', () => {
    expect(edit(text, (d) => setValue(d, root(d), 'mode', 'rule'))).toBe(`${text}mode: rule\n`)
  })

  it('are followed wherever they are used', () => {
    for (const name of ['True', 'FALSE', '0123', '1e3']) {
      const uses = (to: string, rule = to) => `proxy-groups:
  - {name: ${to}, type: select, proxies: [DIRECT]}
  - {name: b, type: select, proxies: [${to}]}
rules:
  - MATCH,${rule}
`
      const out = edit(uses(name), (d, shared) => renameOutbound(d, shared, name, '新'))
      expect(out, name).toBe(uses('新'))
    }
  })
})
