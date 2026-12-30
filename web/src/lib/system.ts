import type { SystemInfo } from './types'
import { formatBytes } from './utils'

export const REPOSITORY = 'https://github.com/imbytecat/mio'

export const channelLabel = {
  stable: '正式版',
  nightly: 'Nightly 版',
  prerelease: '预发布版',
  development: '开发版',
}

const systems: Record<string, string> = { darwin: 'macOS', linux: 'Linux', windows: 'Windows' }

export function formatUptime(seconds: number): string {
  const minutes = Math.floor(seconds / 60)
  const hours = Math.floor(minutes / 60)
  if (hours >= 24) return `${Math.floor(hours / 24)} 天 ${hours % 24} 小时`
  if (hours) return `${hours} 小时 ${minutes % 60} 分钟`
  if (minutes) return `${minutes} 分钟 ${seconds % 60} 秒`
  return `${seconds} 秒`
}

export function systemFacts(info: SystemInfo): [string, string][] {
  return [
    ['运行时长', formatUptime(info.uptime)],
    ['部署方式', info.deployment === 'docker' ? 'Docker' : '独立程序'],
    ['内存占用', formatBytes(info.memoryBytes)],
    ['操作系统', `${systems[info.os] ?? info.os} ${info.arch}`],
    ['数据库大小', formatBytes(info.dbBytes)],
    ['构建提交', info.revision?.slice(0, 7) || '—'],
  ]
}

/**
 * The major version an update leads to, if that is another one: what worked
 * before may work differently there.
 */
export function newMajor(info: SystemInfo, version: string): number | undefined {
  const next = Number.parseInt(version)
  return info.channel === 'stable' && next > Number.parseInt(info.version) ? next : undefined
}

/** What to send along with a problem: only what the page shows. */
export function systemSummary(info: SystemInfo): string {
  return [
    `Mio ${info.version} (${channelLabel[info.channel]})`,
    ...systemFacts(info).map(([name, value]) => name + '  ' + value),
  ].join('\n')
}
