import { describe, it, expect } from 'vitest'

import { clientLabel } from './client'
describe('client display', () => {
  it('uses reported fields only', () => {
    expect(clientLabel({ type: 'desktop', name: 'Chrome', version: '140', os: 'Windows' })).toBe(
      'Chrome 140 · Windows',
    )
    expect(clientLabel({ type: 'mobile', name: 'Safari', os: 'iOS' })).toBe('Safari · iOS')
    expect(clientLabel({ type: 'unknown', name: 'Mihomo', version: '1.19.35' })).toBe(
      'Mihomo 1.19.35',
    )
  })
  it('handles unknown clients and missing values', () => {
    expect(clientLabel(undefined)).toBe('未知客户端')
    expect(clientLabel({ type: 'unknown', version: '123', os: 'Linux' }, '未知浏览器')).toBe(
      '未知浏览器 · Linux',
    )
  })
})
