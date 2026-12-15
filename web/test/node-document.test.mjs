import assert from 'node:assert/strict'
import test from 'node:test'

import { parse } from 'yaml'

import { readNodes, updateNodes } from '../src/components/node-document.ts'

test('renaming a local entry keeps its dependent exit, comments and unrelated settings', () => {
  const result = edit(
    `proxies:
  - {type: socks5, name: Front, server: first.example, port: 1080}
  - {type: socks5, name: Other, server: other.example, port: 1080, dialer-proxy: DIRECT}
  - {type: socks5, name: Exit, server: exit.example, port: 1080, dialer-proxy: Front} # keep
`,
    { index: 0, fields: { name: 'Entry' } },
  )
  const nodes = parse(result).proxies
  assert.equal(nodes[0].name, 'Entry')
  assert.equal(nodes[1]['dialer-proxy'], 'DIRECT')
  assert.equal(nodes[2]['dialer-proxy'], 'Entry')
  assert.match(result, /# keep/)
})

function edit(text, change) {
  const state = readNodes(text)
  assert.equal(state.kind, 'editable')
  return updateNodes(state, change)
}

test('a form edit preserves unrelated YAML, comments and nested protocol options', () => {
  const text = `# client defaults
mixed-port: 7890
dns: {enable: true}
proxies:
  - name: Tokyo
    type: vless
    server: one.example # endpoint
    port: 443
    network: ws
    ws-opts: {path: /chat, headers: {Host: cdn.example, X-Client: app}}
    smux: {enabled: true}
  - {name: Office, type: socks5, server: two.example, port: 1080}
`
  const result = edit(text, {
    index: 0,
    fields: { server: 'new.example', 'ws-opts.headers.Host': 'new-cdn.example', udp: false },
  })
  const expected = parse(text)
  expected.proxies[0].server = 'new.example'
  expected.proxies[0]['ws-opts'].headers.Host = 'new-cdn.example'
  expected.proxies[0].udp = false
  assert.deepEqual(parse(result), expected)
  assert.match(result, /# client defaults/)
  assert.match(result, /# endpoint/)
  const cleared = edit(result, { index: 0, fields: { 'ws-opts.headers.Host': undefined } })
  assert.deepEqual(parse(cleared).proxies[0]['ws-opts'], {
    path: '/chat',
    headers: { 'X-Client': 'app' },
  })
})

test('single nodes stay single until adding a second, and lists keep the surviving node', () => {
  const node = 'name: One\ntype: trojan\nserver: a.example\nport: 443\npassword: fixture-only\n'
  const changed = edit(node, { index: 0, fields: { port: 8443 } })
  assert.equal(parse(changed).port, 8443)
  const added = edit(changed, { add: true })
  const named = edit(added, { index: 1, fields: { name: 'Two', server: 'b.example' } })
  const remaining = edit(named, { remove: 0 })
  assert.deepEqual(parse(remaining), [
    { name: 'Two', type: 'vless', uuid: '', server: 'b.example', port: 443 },
  ])
  assert.deepEqual(parse(edit(named, { remove: 1 })), [parse(changed)])
})

test('incomplete, ambiguous or duplicate YAML is identified without exposing the input', () => {
  for (const raw of [
    'proxies: [',
    'type: ss\ntype: trojan',
    'proxies:\n  - name: A',
    'type: ss\n---\ntype: vless',
    'password: fixture-private\nproxies: *missing',
  ]) {
    const state = readNodes(raw)
    assert.equal(state.kind, 'invalid')
    assert.doesNotMatch(state.message, /fixture-private/)
  }
})

test('raw links, base64 and YAML-only protocols stay available for import', () => {
  const links = 'trojan://fixture@one.example:443#A\ntrojan://fixture@two.example:443#B'
  assert.equal(readNodes(links).kind, 'raw')
  assert.equal(readNodes(Buffer.from(links).toString('base64')).kind, 'raw')
  assert.equal(readNodes('name: Other\ntype: future').kind, 'yaml')
})
