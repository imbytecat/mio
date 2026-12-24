import type { SystemInfo } from './types'
import { formatBytes, formatTime } from './utils'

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

export function systemStats(info: SystemInfo): [string, string][] {
  return [
    ['运行时长', formatUptime(info.uptime)],
    ['Go 堆内存', formatBytes(info.heapBytes)],
    ['Go 协程数', String(info.goroutines)],
    ['数据库大小', formatBytes(info.dbBytes)],
  ]
}

export function systemEnvironment(info: SystemInfo): [string, string][] {
  return [
    ['部署方式', info.deployment === 'docker' ? 'Docker' : '独立程序'],
    ['启动时间', formatTime(info.started)],
    ['操作系统', systems[info.os] ?? info.os],
    ['CPU 架构', info.arch],
    ['逻辑处理器', String(info.cpus)],
    ['Go 版本', info.goVersion],
    ['SQLite 版本', info.sqlite],
    ['构建提交', info.revision?.slice(0, 7) || '—'],
  ]
}

// Keep the clipboard summary limited to the details visible on this page.
export function systemSummary(info: SystemInfo): string {
  return [
    `Mio ${info.version} (${channelLabel[info.channel]})`,
    ...[...systemEnvironment(info), ...systemStats(info)].map(
      ([name, value]) => name + '  ' + value,
    ),
  ].join('\n')
}
