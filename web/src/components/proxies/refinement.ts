import { isMap, isSeq } from 'yaml'

import { SETTABLE, type Provider } from '@/components/library/model'
import type { Rename, Settable } from '@/lib/types'
import { findKeyed, setValue, str, type Doc } from '@/lib/yaml'

export interface Refinement {
  filter: string
  exclude: string
  types: string
  prefix: string
  suffix: string
  rename: Rename[]
  set: Partial<Record<Settable, boolean>>
}

export function refinement(provider?: Provider): Refinement {
  const v = provider?.node
  const raw = v?.get('override')
  const o = isMap(raw) ? raw : undefined
  const rename = o?.get('proxy-name')
  const set: Refinement['set'] = {}
  for (const { key } of SETTABLE) {
    const value = o?.get(key)
    if (typeof value === 'boolean') set[key] = value
  }
  return {
    filter: str(v?.get('filter')),
    exclude: str(v?.get('exclude-filter')),
    types: str(v?.get('exclude-type')),
    prefix: str(o?.get('additional-prefix')),
    suffix: str(o?.get('additional-suffix')),
    rename: isSeq(rename)
      ? rename.items
          .filter(isMap)
          .map((item) => ({ pattern: str(item.get('pattern')), target: str(item.get('target')) }))
      : [],
    set,
  }
}

export function describe(f: Refinement) {
  const parts = []
  if (f.filter || f.exclude || f.types) parts.push('已筛选')
  if (f.prefix || f.suffix || f.rename.length) parts.push('已重命名')
  if (Object.keys(f.set).length) parts.push('已覆盖参数')
  return parts.join(' · ')
}

export function setRefinement(d: Doc, name: string, f: Refinement) {
  const node = findKeyed(d, 'proxy-providers', name)?.node
  if (!node) return
  setValue(d, node, 'filter', f.filter.trim())
  setValue(d, node, 'exclude-filter', f.exclude.trim())
  setValue(d, node, 'exclude-type', f.types.trim())
  const prev = node.get('override')
  const o = isMap(prev) ? prev : d.createNode({}, { flow: node.flow ?? false })
  setValue(d, o, 'additional-prefix', f.prefix)
  setValue(d, o, 'additional-suffix', f.suffix)
  setValue(
    d,
    o,
    'proxy-name',
    f.rename.filter((r) => r.pattern),
  )
  for (const { key } of SETTABLE) setValue(d, o, key, f.set[key])
  if (o.items.length === 0) node.delete('override')
  else if (!isMap(prev)) node.set('override', o)
}

/** A literal name in Mihomo's backtick-separated regexp list. */
export function exactPattern(name: string) {
  return '^' + name.replace(/[.*+?^\x24{}()|[\]\\]/g, '\\$&').replaceAll('\x60', '\\x60') + '$'
}
