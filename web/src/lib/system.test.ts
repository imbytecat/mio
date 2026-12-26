import { describe, expect, it } from 'vitest'

import { formatUptime, systemEnvironment, systemSummary } from './system'
import type { SystemInfo } from './types'

const info: SystemInfo = {
  version: '5.0.0',
  channel: 'stable',
  deployment: 'docker',
  canInstall: false,
  revision: '03e6112c02a56e2',
  os: 'linux',
  arch: 'arm64',
  cpus: 2,
  goVersion: '1.27.4',
  sqlite: '3.54.1',
  started: 1700000000,
  uptime: 3661,
  heapBytes: 2 ** 20,
  goroutines: 20,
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

  it('uses native system names and retains other supported platforms', () => {
    const env = (os: string) => Object.fromEntries(systemEnvironment({ ...info, os }))
    expect(env('darwin')['操作系统']).toBe('macOS')
    expect(env('freebsd')['操作系统']).toBe('freebsd')
  })
})
