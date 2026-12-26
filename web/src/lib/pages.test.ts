import { describe, expect, it } from 'vitest'

import { addressOf, pageAt } from './pages'

const label = (...path: (string | number)[]) => pageAt(addressOf(path))?.label

describe('addressOf', () => {
  it('leads from a part of the config to the page that edits it', () => {
    expect(label('proxies', 2)).toBe('节点')
    expect(label('proxy-providers', 'airport')).toBe('节点')
    expect(label('proxy-groups', 0, 'strategy')).toBe('策略组')
    expect(label('rules', 1, 'rules', 0)).toBe('分流规则')
    expect(label('rule-providers', 'ads', 'url')).toBe('分流规则')
    expect(label('dns', 'enhanced-mode')).toBe('DNS')
    expect(label('tun', 'enable')).toBe('通用设置')
    expect(label('mixed-port')).toBe('通用设置')
  })

  it('leads to the tab of a client for its section', () => {
    expect(addressOf(['sing-box', 'route'])).toBe('targets/sing-box')
    expect(label('dae')).toBe('客户端设置')
  })

  it('leads to the text for the config as a whole', () => {
    expect(label()).toBe('YAML 编辑器')
  })
})

describe('pageAt', () => {
  it('knows the overview, and pages with an address of their own below them', () => {
    expect(pageAt('')?.label).toBe('概览')
    expect(pageAt('targets/dae')?.label).toBe('客户端设置')
    expect(pageAt('nothing')).toBeUndefined()
  })
})
