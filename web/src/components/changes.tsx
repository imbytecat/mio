import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { isMap, isSeq, isPair, isScalar } from 'yaml'

import { providersOf } from '@/components/library/model'
import { queries } from '@/lib/query'
import { allRules, groupsOf, readRules, splitRule } from '@/lib/rules'
import { librarySets } from '@/lib/rulesets'
import { firstFew, formatCount } from '@/lib/utils'
import { parseDoc } from '@/lib/yaml/doc'
import { str } from '@/lib/yaml/values'

/** Stands for the groups of `rules`, whose rules are counted by themselves. */
const RULE_GROUPS = 'rules/groups'

const labels: Record<string, string> = {
  'proxy-providers': '节点来源',
  proxies: '节点',
  'proxy-groups': '策略组',
  rules: '分流规则',
  [RULE_GROUPS]: '规则分组',
  'rule-providers': '规则集',
  'sub-rules': '子规则',
}

/** Sections that are one thing, however many settings they have. */
const settings: Record<string, string> = {
  dns: 'DNS 设置',
  tun: 'TUN 设置',
  sniffer: '域名嗅探设置',
  hosts: 'Hosts 设置',
}

type Item = { id: string; signature: string }

function snapshot(text: string) {
  const doc = parseDoc(text)
  const result = new Map<string, Item[]>()
  let layout = ''
  if (isMap(doc.contents)) {
    for (const { key, value } of doc.contents.items) {
      if (str(key) === 'rules' && isSeq(value)) {
        const entries = readRules(value)
        result.set(
          'rules',
          allRules(entries).map(({ raw, note, disabled }) => {
            const { type, payload } = splitRule(raw)
            return { id: `${type},${payload}`, signature: JSON.stringify([raw, note, disabled]) }
          }),
        )
        result.set(
          RULE_GROUPS,
          groupsOf(entries).map(({ name, note, disabled }) => ({
            id: name,
            signature: JSON.stringify([name, note, disabled]),
          })),
        )
        layout = entries.map((e) => (e.kind === 'group' ? e.rules.length : '-')).join()
        continue
      }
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
  return { result, layout }
}

export function changes(before: string, after: string) {
  if (before === after) return []
  const { result: a, layout: grouped } = snapshot(before)
  const { result: b, layout: regrouped } = snapshot(after)
  const summary: string[] = []
  let other = 0
  for (const key of new Set([...a.keys(), ...b.keys()])) {
    const prev = a.get(key) ?? []
    const next = b.get(key) ?? []
    const label = Object.hasOwn(labels, key) ? labels[key] : undefined
    // A list with nothing in it is as good as none.
    if (
      (label || a.has(key) === b.has(key)) &&
      prev.length === next.length &&
      prev.every((v, i) => v.signature === next[i]?.signature)
    )
      continue
    if (Object.hasOwn(settings, key)) {
      summary.push(settings[key]!)
      continue
    }
    if (!label) {
      other++
      continue
    }
    if (!before) {
      summary.push(formatCount(next.length) + ' 项' + label)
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
      added ? '新增 ' + formatCount(added) : '',
      modified ? '修改 ' + formatCount(modified) : '',
      removed ? '移除 ' + formatCount(removed) : '',
    ].filter(Boolean)
    summary.push(label + ' · ' + (changes.join('，') || '顺序调整'))
  }
  // Rules that only went into or out of a group are the same, in the same order.
  if (before && grouped !== regrouped && !summary.some((s) => s.startsWith(labels.rules!)))
    summary.push(labels.rules + ' · 分组调整')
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
  const sources = useQuery(queries.sources)
  const sets = useQuery(queries.ruleSets)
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
  const updated = resources
    .filter((s) => Math.max(s.updated, s.state.changed ?? 0) > at)
    .map((s) => s.name)
  if (!resources.length) return null
  return (
    <p className="text-xs leading-relaxed text-muted-foreground">
      {updated.length > 0 ? (
        <span title={updated.join('、')}>发布后已更新：{firstFew(updated, '项')}</span>
      ) : (
        '共享资源始终使用最新内容'
      )}
      。恢复草稿只还原配置文件。
    </p>
  )
}
