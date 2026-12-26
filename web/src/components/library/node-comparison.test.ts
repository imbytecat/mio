import { describe, it, expect } from 'vitest'

import type { PreviewNode } from '@/lib/types'

import { comparisonRows } from './node-comparison'

describe('node comparison', () => {
  const nodes: PreviewNode[] = [
    {
      index: 3,
      type: 'ss',
      provider: 'sub',
      name: 'New name (2)',
      original: 'Old D',
      server: 'sample.example.net',
    },
    { index: 0, type: 'http', provider: 'sub', name: 'A' },
    { index: 1, type: 'http', provider: 'sub', name: 'B', dropped: 'filter' },
    { index: 2, type: 'vmess', provider: 'sub', name: 'C', dropped: 'exclude' },
  ]
  it('keeps the source order for comparison and the device order for retained nodes', () => {
    expect(comparisonRows(nodes, 'all', '').map((n) => n.index)).toEqual([0, 1, 2, 3])
    expect(comparisonRows(nodes, 'kept', '').map((n) => n.index)).toEqual([3, 0])
    expect(comparisonRows(nodes, 'dropped', '').map((n) => n.index)).toEqual([1, 2])
    expect(comparisonRows(nodes, 'renamed', '').map((n) => n.index)).toEqual([3])
  })
  it('searches original and output names, protocol labels and servers within each view', () => {
    for (const q of [
      ' OLD D ',
      'New name (2)',
      'ShadowSocks',
      'example.net',
      'old D Shadowsocks (2)',
    ])
      expect(comparisonRows(nodes, 'all', q)).toEqual([nodes[0]])
    expect(comparisonRows(nodes, 'dropped', 'HTTP')).toEqual([nodes[2]])
    expect(comparisonRows(nodes, 'renamed', 'HTTP')).toEqual([])
  })
  it('retains individually addressable rows beyond the original preview limits', () => {
    const list = Array.from({ length: 503 }, (_, index) => ({
      index,
      type: 'ss',
      provider: 'sub',
      name: 'Node ' + index,
    }))
    expect(comparisonRows(list, 'all', '')).toHaveLength(503)
    expect(comparisonRows(list, 'all', 'Node 502')).toEqual([list.at(-1)])
  })
})
