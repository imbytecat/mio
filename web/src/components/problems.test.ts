import { afterEach, describe, expect, it } from 'vitest'

import { parseDoc } from '@/lib/yaml/doc'
import { useEditor } from '@/store/editor'

import { intentFor, onItsPage } from './problems'

afterEach(() => useEditor.setState({ text: '', inspection: null }))

describe('onItsPage', () => {
  it('leaves out the name of the group', () => {
    const doc = parseDoc('proxy-groups: [{name: 甲}, {name: 自动}]\nproxies: [{name: 甲}]\n')
    const said = (message: string, path: (string | number)[]) =>
      onItsPage(doc, [{ level: 'error', path, line: 1, message }])[0]?.message
    expect(said('策略组“自动”没有成员：添加 proxies', ['proxy-groups', 1])).toBe(
      '没有成员：添加 proxies',
    )
    expect(said('策略组“自动”的 timeout 应为整数', ['proxy-groups', 1, 'timeout'])).toBe(
      'timeout 应为整数',
    )
    expect(said('策略组循环引用：自动 → 自动', ['proxy-groups', 1])).toBe(
      '策略组循环引用：自动 → 自动',
    )
    expect(said('策略组“甲”', ['proxy-groups', 0])).toBe('策略组“甲”')
    expect(said('策略组“甲”无效', ['proxies', 0])).toBe('策略组“甲”无效')
  })
})

describe('intentFor', () => {
  it('leads to the row of a setting', () => {
    const path = ['dns', 'nameserver', 1]
    expect(intentFor({ path, line: 4 })).toEqual({ kind: 'setting', path, line: 4 })
    expect(intentFor({ path: ['mode'] })).toEqual({ kind: 'setting', path: ['mode'] })
  })

  it('leaves what the page offers to move to the page', () => {
    expect(intentFor({ path: ['geox-url'], line: 4, fix: 'adopt' })).toBeUndefined()
  })

  it('leads to the line of what no page edits', () => {
    expect(intentFor({ path: [], line: 3 })).toEqual({ kind: 'line', line: 3 })
    expect(intentFor({ path: [] })).toBeUndefined()
    expect(intentFor({ path: ['sub-rules', 'a', 0], line: 9 })).toEqual({ kind: 'line', line: 9 })
  })

  it('leads to groups, nodes, sources and rules by what names them', () => {
    const node = { provider: '', type: 'ss' }
    const found = { diagnostics: [], providers: {}, ruleSets: {}, off: [], groups: {} }
    useEditor.setState({
      text: 'proxies: [{name: 甲, type: ss}, "ss://a"]\nproxy-groups: [{name: A}, {name: B}, {}, 丙]\n',
      inspection: {
        ...found,
        nodes: ['甲', '乙'].map((name, index) => ({ ...node, name, index })),
      },
    })
    const path = ['proxy-groups', 1, 'proxies', 0]
    expect(intentFor({ path, line: 2 })).toEqual({ kind: 'group', name: 'B', path, line: 2 })
    const nameless = ['proxy-groups', 2, 'name']
    expect(intentFor({ path: nameless })).toEqual({ kind: 'group', name: '', path: nameless })
    expect(intentFor({ path: ['proxy-groups', 3], line: 2 })).toEqual({ kind: 'line', line: 2 })
    expect(intentFor({ path: ['proxies', 0] })).toEqual({ kind: 'proxy', name: '甲' })
    expect(intentFor({ path: ['proxies', 1] })).toEqual({ kind: 'proxy', name: '乙' })
    expect(intentFor({ path: ['proxies', 2] })).toEqual({ kind: 'proxy', name: '' })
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
