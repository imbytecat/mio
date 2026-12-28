import { describe, expect, it } from 'vitest'

import { formatUptime, newMajor, systemFacts, systemSummary } from './system'
import type { SystemInfo } from './types'

const info: SystemInfo = {
  version: '5.0.0',
  channel: 'stable',
  deployment: 'docker',
  canInstall: false,
  revision: '03e6112c02a56e2',
  os: 'linux',
  arch: 'arm64',
  uptime: 3661,
  memoryBytes: 2 ** 20,
  dbBytes: 2 ** 14,
  installing: '',
  installError: '',
}

describe('system information', () => {
  it('shows at most two duration units and handles a fresh restart', () => {
    expect(formatUptime(0)).toBe('0 秒')
    expect(formatUptime(59)).toBe('59 秒')
    expect(formatUptime(60)).toBe('1 分钟 0 秒')
    expect(formatUptime(3661)).toBe('1 小时 1 分钟')
    expect(formatUptime(90000)).toBe('1 天 1 小时')
  })

  it('copies only the displayed system information', () => {
    const data = { ...info, directory: '/private/path', password: 'secret' }
    const text = systemSummary(data)
    expect(text).toContain('Mio 5.0.0 (正式版)')
    expect(text).toContain('Docker')
    expect(text).toContain('03e6112')
    expect(text).toContain('1.0 MB')
    expect(text).not.toMatch(/private|secret|03e6112c/)
  })

  it('tells another major version from the rest', () => {
    expect(newMajor(info, '6.0.0')).toBe(6)
    expect(newMajor(info, '5.1.0')).toBeUndefined()
    expect(newMajor({ ...info, version: '9.4.1' }, '10.0.0')).toBe(10)
    // The next stable version may already be another one.
    const nightly: SystemInfo = {
      ...info,
      version: '5.0.1-nightly.20260101000000',
      channel: 'nightly',
    }
    expect(newMajor(nightly, '6.0.1-nightly.20260102000000')).toBeUndefined()
  })

  it('uses native system names and retains other supported platforms', () => {
    const system = (os: string) => Object.fromEntries(systemFacts({ ...info, os }))['操作系统']
    expect(system('darwin')).toBe('macOS arm64')
    expect(system('freebsd')).toBe('freebsd arm64')
  })
})
