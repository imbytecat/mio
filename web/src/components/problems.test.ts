import { afterEach, describe, expect, it } from 'vitest'

import { useEditor } from '@/store/editor'

import { intentFor } from './problems'

afterEach(() => useEditor.setState({ text: '' }))

describe('intentFor', () => {
  it('leads to the row of a setting', () => {
    const path = ['dns', 'nameserver', 1]
    expect(intentFor({ path, line: 4 })).toEqual({ kind: 'setting', path, line: 4 })
    expect(intentFor({ path: ['dae', 'global'] })).toEqual({
      kind: 'setting',
      path: ['dae', 'global'],
    })
  })

  it('leaves what the page offers to move to the page', () => {
    expect(intentFor({ path: ['sniffer', 'force-domain'], line: 4, fix: 'adopt' })).toBeUndefined()
  })

  it('leads to the line of what no page edits', () => {
    expect(intentFor({ path: [], line: 3 })).toEqual({ kind: 'line', line: 3 })
    expect(intentFor({ path: [] })).toBeUndefined()
  })

  it('leads to groups, nodes, sources and rules by what names them', () => {
    useEditor.setState({
      text: 'proxies: [{name: 甲, type: ss}]\nproxy-groups: [{name: A}, {name: B}, {}]\n',
    })
    expect(intentFor({ path: ['proxy-groups', 1, 'proxies', 0] })).toEqual({
      kind: 'group',
      name: 'B',
    })
    expect(intentFor({ path: ['proxy-groups', 2] })).toBeUndefined()
    expect(intentFor({ path: ['proxies', 0] })).toEqual({ kind: 'proxy', name: '甲' })
    expect(intentFor({ path: ['proxy-providers', 'sub', 'url'] })).toEqual({
      kind: 'proxy-provider',
      name: 'sub',
    })
    expect(intentFor({ path: ['rule-providers', 'ads'] })).toEqual({
      kind: 'rule-provider',
      name: 'ads',
    })
    expect(intentFor({ path: ['rules', 1, 'rules', 0] })).toEqual({
      kind: 'rule',
      at: ['rules', 1, 'rules', 0],
    })
  })
})
