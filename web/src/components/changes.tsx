import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { isMap, isSeq, isPair, isScalar } from 'yaml'

import { providersOf } from '@/components/library/model'
import { api } from '@/lib/api'
import { librarySets } from '@/lib/rulesets'
import { parseDoc, str } from '@/lib/yaml'

const labels: Record<string, string> = {
  'proxy-providers': '节点来源',
  proxies: '节点',
  'proxy-groups': '策略组',
  rules: '分流规则',
  'rule-providers': '规则集',
  dns: 'DNS',
  tun: 'TUN',
  hosts: 'Hosts',
}

function snapshot(text: string) {
  const doc = parseDoc(text)
  const result = new Map<string, { id: string; signature: string }[]>()
  if (isMap(doc.contents)) {
    for (const { key, value } of doc.contents.items) {
      const items = isSeq(value) ? value.items : isMap(value) ? value.items : [value]
      result.set(
        str(key),
        items.map((x) => {
          const id = isPair(x) ? str(x.key) : isMap(x) ? str(x.get('name')) : ''
          const value = isScalar(x) ? JSON.stringify(x.value) : String(x)
          return { id, signature: JSON.stringify([id, value]) }
        }),
      )
    }
  }
  return result
}

export function changes(before: string, after: string) {
  if (before === after) return []
  const a = snapshot(before)
  const b = snapshot(after)
  const summary = []
  let other = 0
  for (const key of new Set([...a.keys(), ...b.keys()])) {
    const prev = a.get(key) ?? []
    const next = b.get(key) ?? []
    if (
      a.has(key) === b.has(key) &&
      prev.length === next.length &&
      prev.every((v, i) => v.signature === next[i]?.signature)
    )
      continue
    const label = Object.hasOwn(labels, key) ? labels[key] : undefined
    if (!label) {
      other++
      continue
    }
    if (['dns', 'tun', 'hosts'].includes(key)) {
      summary.push(label + ' 设置')
      continue
    }
    if (!before) {
      summary.push(next.length + ' 项' + label)
      continue
    }
    const remaining = new Map<string, number>()
    for (const { signature } of prev) remaining.set(signature, (remaining.get(signature) ?? 0) + 1)
    const missing: string[] = []
    for (const { signature, id } of next) {
      const count = remaining.get(signature) ?? 0
      if (count > 0) remaining.set(signature, count - 1)
      else missing.push(id)
    }
    const names = new Set(
      prev.filter((item) => item.id && remaining.get(item.signature)).map((item) => item.id),
    )
    const modified = missing.filter((id) => names.delete(id)).length
    const added = missing.length - modified
    const removed = prev.length - next.length + added
    const changes = [
      added ? '新增 ' + added : '',
      modified ? '修改 ' + modified : '',
      removed ? '移除 ' + removed : '',
    ].filter(Boolean)
    summary.push(label + ' · ' + (changes.join('，') || '顺序调整'))
  }
  if (other) summary.push('其他设置 · ' + other + ' 项')
  return summary.length ? summary : ['格式或注释']
}

export function Changes({ before, after }: { before: string; after: string }) {
  const items = useMemo(() => changes(before, after), [before, after])
  return (
    <div className="flex flex-wrap gap-2">
      {items.map((item) => (
        <span key={item} className="rounded-md bg-muted px-2.5 py-1.5 text-[13px]">
          {item}
        </span>
      ))}
    </div>
  )
}

/** A published version pins profile text, but follows its shared resources. */
export function ResourceUpdates({ text, at }: { text: string; at: number }) {
  const sources = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  const sets = useQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets })
  const ids = useMemo(() => {
    const doc = parseDoc(text)
    return {
      sources: new Set(providersOf(doc).map((p) => p.id)),
      sets: new Set(librarySets(doc).values()),
    }
  }, [text])
  const resources = [
    ...(sources.data ?? []).filter((s) => ids.sources.has(s.id)),
    ...(sets.data ?? []).filter((s) => ids.sets.has(s.id)),
  ]
  const updated = resources.filter((s) => Math.max(s.updated, s.state.fetched ?? 0) > at)
  if (!resources.length) return null
  return (
    <p className="text-xs leading-relaxed text-muted-foreground">
      {updated.length
        ? '发布后已更新 · ' + updated.map((s) => s.name).join('、')
        : '共享资源始终使用最新内容'}
      。恢复草稿只还原配置文件。
    </p>
  )
}
