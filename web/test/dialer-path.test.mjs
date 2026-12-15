import assert from 'node:assert/strict'
import test from 'node:test'

import { connectionPath } from '../src/components/dialer-path.ts'

const exit = { name: 'Exit', via: 'Front' }
const nodes = new Map([
  ['Exit', exit],
  ['Home', { name: 'Home', via: '' }],
  ['Middle', { name: 'Middle', via: 'Home' }],
])
const groups = new Map([
  [
    'Front',
    {
      name: 'Front',
      type: 'select',
      automatic: false,
      proxies: ['Fast', 'DIRECT', 'Middle', 'REJECT'],
    },
  ],
  [
    'Fast',
    {
      name: 'Fast',
      type: 'url-test',
      automatic: true,
      mode: '自动测速',
      proxies: ['Home', 'Middle'],
    },
  ],
])

test('select is a choice, not a chain, and automatic selection stays unresolved', () => {
  const path = connectionPath(exit, nodes, groups, new Map())
  assert.deepEqual(path.hops, [
    { kind: 'automatic', name: 'Fast', mode: '自动测速' },
    { kind: 'exit', name: 'Exit' },
  ])
  assert.deepEqual(
    path.choices.map((c) => c.member),
    ['Fast', ''],
  )
  const manual = connectionPath(exit, nodes, groups, new Map([['Front', 'Middle']]))
  assert.deepEqual(
    manual.hops.map((h) => h.name),
    ['Home', 'Middle', 'Exit'],
  )
  const simulated = connectionPath(exit, nodes, groups, new Map([['Fast', 'Home']]))
  assert.deepEqual(
    simulated.hops.map((h) => h.name),
    ['Home', 'Exit'],
  )
})

test('DIRECT bypasses the first hop without bypassing the selected exit', () => {
  const direct = connectionPath(exit, nodes, groups, new Map([['Front', 'DIRECT']]))
  assert.deepEqual(direct.hops, [{ name: 'Exit', kind: 'exit' }])
  assert.equal(direct.direct, true)
  assert.equal(connectionPath(nodes.get('Home'), nodes, groups, new Map()).hops[0].name, 'Home')
})

test('unavailable, blocked or cyclic paths do not invent working routes', () => {
  assert.match(connectionPath(exit, nodes, new Map(), new Map()).issue, /未包含/)
  assert.match(connectionPath(exit, nodes, groups, new Map([['Front', 'REJECT']])).issue, /阻止/)
  const loop = new Map([['Front', { name: 'Front', type: 'select', proxies: ['Exit'] }]])
  assert.match(connectionPath(exit, nodes, loop, new Map()).issue, /循环/)
})
