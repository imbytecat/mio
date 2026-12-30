import { SHARED_AS } from './library'
import type { LogEntry, LogField, LogLevel } from './types'
import { formatBytes } from './utils'

/** How many entries the page keeps, as many as Mio does. */
export const KEEP = 1000

export const LEVEL_LABEL: Record<LogLevel, string> = {
  debug: '调试',
  info: '信息',
  warn: '警告',
  error: '错误',
}

const RANK: Record<LogLevel, number> = { debug: 0, info: 1, warn: 2, error: 3 }

/** Show entries at this level and above, or all of them. */
export type LevelFilter = LogLevel | 'all'

/** Appends the entries newer than what prev has and keeps the newest keep. */
export function mergeLogs(prev: LogEntry[], next: LogEntry[], keep = KEEP): LogEntry[] {
  const last = prev.at(-1)?.seq ?? 0
  const fresh = next.filter((e) => e.seq > last)
  if (fresh.length === 0) return prev
  const all = prev.concat(fresh)
  return all.length > keep ? all.slice(all.length - keep) : all
}

const searchCache = new WeakMap<LogEntry, string>()

function searchText(e: LogEntry): string {
  let text = searchCache.get(e)
  if (text === undefined) {
    const parts = [e.msg, LEVEL_LABEL[e.level]]
    for (const a of e.attrs) {
      const f = describeField(a)
      parts.push(a.key, f.label, a.value, f.value)
    }
    text = parts.join('\n').toLowerCase()
    searchCache.set(e, text)
  }
  return text
}

/** The entries at min or above containing every word of query, newest first. */
export function filterLogs(entries: LogEntry[], min: LevelFilter, query: string): LogEntry[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  const rank = min === 'all' ? 0 : RANK[min]
  const out: LogEntry[] = []
  for (let i = entries.length - 1; i >= 0; i--) {
    const e = entries[i]!
    if (RANK[e.level] < rank) continue
    if (words.length > 0) {
      const text = searchText(e)
      if (!words.every((w) => text.includes(w))) continue
    }
    out.push(e)
  }
  return out
}

const LABELS: Record<string, string> = {
  profile: '配置',
  profile_id: '配置 ID',
  profiles: '配置数',
  device: '设备',
  device_id: '设备 ID',
  devices: '设备数',
  share: '分享',
  share_id: '分享 ID',
  shares: '分享数',
  version: '版本',
  restored: '恢复自',
  note: '说明',
  from: '来源方式',
  kind: '类型',
  name: '名称',
  was: '原名称',
  key: 'ID',
  key_was: '原 ID',
  source: '来源',
  source_id: '来源 ID',
  sources: '来源数',
  origin: '地址',
  ruleset: '规则集',
  ruleset_id: '规则集 ID',
  rulesets: '规则集数',
  usage: '流量信息来源',
  created: '新建',
  reused: '沿用已有',
  status: '状态码',
  bytes: '大小',
  duration: '耗时',
  error: '原因',
  stack: '调用栈',
  total: '总数',
  failed: '失败',
  count: '数量',
  omitted: '另外省略',
  ip: 'IP',
  client: '客户端',
  browser: '浏览器',
  by: '操作来源',
  method: '方法',
  procedure: 'RPC 方法',
  tool: '工具',
  agent: 'Agent',
  agent_id: 'Agent ID',
  success: '成功',
  code: '错误代码',
  output: '程序输出',
  path: '路径',
  listen: '监听',
  url: '网址',
  data: '数据目录',
  format: '格式',
  backup: '备份文件',
  log_level: '日志级别',
}

const VALUES: Record<string, Record<string, string>> = {
  kind: { proxy: '节点来源', rule: '规则集', geo: 'GEO 数据库', config: '配置' },
  format: SHARED_AS,
  success: { true: '是', false: '否' },
  from: { template: '模板', yaml: '粘贴 YAML', url: '通过链接导入', copy: '复制' },
  log_level: LEVEL_LABEL,
}

export interface FieldView {
  key: string
  label: string
  value: string
  /** A technical value, such as an address, best read in monospace. */
  mono: boolean
  /** The ID of what the value is the name of. */
  id?: string | undefined
}

/** A field as people read it: a Chinese label and a formatted value. */
export function describeField({ key, value }: LogField): FieldView {
  let shown = VALUES[key]?.[value] ?? value
  if (key === 'bytes' && /^\d+$/.test(value)) shown = formatBytes(Number(value))
  else if ((key === 'version' || key === 'restored') && /^\d+$/.test(value))
    shown = `第 ${value} 版`
  return { key, label: LABELS[key] ?? key, value: shown, mono: /^[\x21-\x7e]+$/.test(shown) }
}

/** The fields of an entry as people read them. An ID goes with its name, if that is there. */
export function describeFields(attrs: LogField[]): FieldView[] {
  const values = new Map(attrs.map((a) => [a.key, a.value]))
  return attrs
    .filter((a) => !a.key.endsWith('_id') || !values.has(a.key.slice(0, -'_id'.length)))
    .map((a) => ({ ...describeField(a), id: values.get(`${a.key}_id`) }))
}

const pad = (n: number, width = 2) => String(n).padStart(width, '0')

/** "10:42:07", in local time. */
export function formatLogTime(ms: number): string {
  const d = new Date(ms)
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

/** "2026-12-16 10:42:07.123", in local time. */
export function formatLogTimestamp(ms: number): string {
  const d = new Date(ms)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${formatLogTime(ms)}.${pad(d.getMilliseconds(), 3)}`
}

/** Whether two times fall on the same local day. */
export function sameDay(a: number | Date, b: number | Date): boolean {
  return new Date(a).toDateString() === new Date(b).toDateString()
}

/** "今天", "昨天", "12月14日", or with the year when it is not this year. */
export function dayLabel(ms: number, now = Date.now()): string {
  const d = new Date(ms)
  const today = new Date(now)
  if (sameDay(ms, now)) return '今天'
  const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1)
  if (sameDay(d, yesterday)) return '昨天'
  const date = `${d.getMonth() + 1}月${d.getDate()}日`
  return d.getFullYear() === today.getFullYear() ? date : `${d.getFullYear()}年${date}`
}
