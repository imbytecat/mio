import { describe, expect, it } from 'vitest'

import {
  dayLabel,
  describeField,
  describeFields,
  filterLogs,
  formatLogTime,
  formatLogTimestamp,
  mergeLogs,
  sameDay,
} from './logs'
import type { LogEntry, LogLevel } from './types'

function entry(
  seq: number,
  level: LogLevel,
  msg: string,
  attrs: [string, string][] = [],
): LogEntry {
  return { seq, time: seq, level, msg, attrs: attrs.map(([key, value]) => ({ key, value })) }
}

describe('mergeLogs', () => {
  const a = entry(1, 'info', 'a')
  const b = entry(2, 'info', 'b')
  const c = entry(3, 'warn', 'c')

  it('appends only what is newer', () => {
    expect(mergeLogs([a, b], [b, c])).toEqual([a, b, c])
    expect(mergeLogs([], [a, b])).toEqual([a, b])
  })

  it('returns the same list when nothing is new', () => {
    const prev = [a, b]
    expect(mergeLogs(prev, [])).toBe(prev)
    expect(mergeLogs(prev, [a])).toBe(prev)
  })

  it('keeps the newest entries', () => {
    expect(mergeLogs([a, b], [c], 2)).toEqual([b, c])
  })
})

describe('filterLogs', () => {
  const entries = [
    entry(1, 'debug', 'HTTP 请求', [['path', '/api/mio.v1.ConfigService/Inspect']]),
    entry(2, 'info', '订阅下载成功', [
      ['kind', 'proxy'],
      ['source', 'https://sub.example.com'],
    ]),
    entry(3, 'warn', '登录失败：密码不正确', [['ip', '203.0.113.9']]),
    entry(4, 'error', '请求出错', [['status', '500']]),
  ]
  const seqs = (list: LogEntry[]) => list.map((e) => e.seq)

  it('shows the newest first, from a level up', () => {
    expect(seqs(filterLogs(entries, 'all', ''))).toEqual([4, 3, 2, 1])
    expect(seqs(filterLogs(entries, 'info', ''))).toEqual([4, 3, 2])
    expect(seqs(filterLogs(entries, 'warn', ''))).toEqual([4, 3])
    expect(seqs(filterLogs(entries, 'error', ''))).toEqual([4])
  })

  it('searches messages, fields and their readable form', () => {
    expect(seqs(filterLogs(entries, 'all', 'SUB.example'))).toEqual([2])
    expect(seqs(filterLogs(entries, 'all', '订阅 来源'))).toEqual([2])
    expect(seqs(filterLogs(entries, 'all', '203.0.113.9'))).toEqual([3])
    expect(seqs(filterLogs(entries, 'all', '错误'))).toEqual([4])
    expect(seqs(filterLogs(entries, 'warn', 'inspect'))).toEqual([])
    expect(seqs(filterLogs(entries, 'all', '  '))).toEqual([4, 3, 2, 1])
  })
})

describe('describeField', () => {
  it('labels and formats known fields', () => {
    expect(describeField({ key: 'bytes', value: '1536' })).toEqual({
      key: 'bytes',
      label: '大小',
      value: '1.5 KB',
      mono: false,
    })
    expect(describeField({ key: 'source', value: 'https://sub.example.com' }).mono).toBe(true)
    expect(describeField({ key: 'version', value: '3' }).value).toBe('第 3 版')
    expect(describeField({ key: 'version', value: 'v4.1.0' }).value).toBe('v4.1.0')
    expect(describeField({ key: 'kind', value: 'rule' }).value).toBe('规则集')
    expect(describeField({ key: 'format', value: 'links' }).value).toBe('节点链接')
    expect(describeField({ key: 'profile', value: '家里' })).toEqual({
      key: 'profile',
      label: '配置',
      value: '家里',
      mono: false,
    })
    expect(describeField({ key: 'ua', value: 'clash-verge/v2.0 (Windows)' }).mono).toBe(false)
  })

  it('keeps unknown fields as they are', () => {
    expect(describeField({ key: 'req.id', value: 'x' })).toEqual({
      key: 'req.id',
      label: 'req.id',
      value: 'x',
      mono: true,
    })
  })
})

describe('describeFields', () => {
  const fields = (attrs: [string, string][]) =>
    describeFields(attrs.map(([key, value]) => ({ key, value }))).map((f) => [
      f.label,
      f.value,
      f.id,
    ])

  it('puts an ID with the name it belongs to', () => {
    expect(
      fields([
        ['device', '手机'],
        ['device_id', 'd1'],
        ['ip', '127.0.0.1'],
      ]),
    ).toEqual([
      ['设备', '手机', 'd1'],
      ['IP', '127.0.0.1', undefined],
    ])
    expect(fields([['profile_id', 'p1']])).toEqual([['配置 ID', 'p1', undefined]])
  })
})

describe('log times', () => {
  const now = new Date(2026, 11, 16, 9, 30).getTime()

  it('formats local times', () => {
    const t = new Date(2026, 11, 16, 8, 5, 7, 42).getTime()
    expect(formatLogTime(t)).toBe('08:05:07')
    expect(formatLogTimestamp(t)).toBe('2026-12-16 08:05:07.042')
  })

  it('names days', () => {
    expect(dayLabel(new Date(2026, 11, 16, 0, 1).getTime(), now)).toBe('今天')
    expect(dayLabel(new Date(2026, 11, 15, 23, 59).getTime(), now)).toBe('昨天')
    expect(dayLabel(new Date(2026, 11, 1).getTime(), now)).toBe('12月1日')
    expect(dayLabel(new Date(2025, 11, 31).getTime(), now)).toBe('2025年12月31日')
    expect(dayLabel(new Date(2027, 0, 1).getTime(), new Date(2027, 0, 2).getTime())).toBe('昨天')
    expect(sameDay(now, new Date(2026, 11, 16, 23, 59).getTime())).toBe(true)
    expect(sameDay(now, new Date(2026, 11, 17).getTime())).toBe(false)
  })
})
