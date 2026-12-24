import { isMap, isSeq, type YAMLMap } from 'yaml'

import { syncItems, writeAt, type Path } from '@/components/form/model'
import { SETTABLE, type Provider } from '@/components/library/model'
import type { Rename, Settable } from '@/lib/types'
import { newItem, str, type Doc } from '@/lib/yaml'

/** What a profile does with the nodes of a source, on top of the library. */
export interface Refinement {
  filter: string
  exclude: string
  types: string
  prefix: string
  suffix: string
  rename: Rename[]
  /** undefined keeps what each node has. */
  set: Record<Settable, boolean | undefined>
}

/** What to change; everything else stays as it is written. */
export type RefinementEdits = Partial<Omit<Refinement, 'set'>> & {
  set?: Partial<Refinement['set']>
}

const TEXTS = {
  filter: ['filter'],
  exclude: ['exclude-filter'],
  types: ['exclude-type'],
  prefix: ['override', 'additional-prefix'],
  suffix: ['override', 'additional-suffix'],
} satisfies Partial<Record<keyof Refinement, Path>>

const readRename = (item: YAMLMap): Rename => ({
  pattern: str(item.get('pattern')),
  target: str(item.get('target')),
})

export function refinement(provider?: Provider): Refinement {
  const at = (path: Path) => provider?.node.getIn(path)
  const rename = at(['override', 'proxy-name'])
  const forced = (key: Settable) => {
    const value = at(['override', key])
    return typeof value === 'boolean' ? value : undefined
  }
  return {
    filter: str(at(TEXTS.filter)),
    exclude: str(at(TEXTS.exclude)),
    types: str(at(TEXTS.types)),
    prefix: str(at(TEXTS.prefix)),
    suffix: str(at(TEXTS.suffix)),
    rename: isSeq(rename) ? rename.items.filter((item) => isMap(item)).map(readRename) : [],
    set: Object.fromEntries(SETTABLE.map(({ key }) => [key, forced(key)])) as Refinement['set'],
  }
}

/** What there is with edits made to it. */
export const refined = (was: Refinement, edits: RefinementEdits): Refinement => ({
  ...was,
  ...edits,
  set: { ...was.set, ...edits.set },
})

export function describe(f: Refinement) {
  const parts = []
  if (f.filter || f.exclude || f.types) parts.push('已筛选')
  if (f.prefix || f.suffix || f.rename.length) parts.push('已重命名')
  if (Object.values(f.set).some((v) => v !== undefined)) parts.push('已覆盖参数')
  return parts.join(' · ')
}

export function setRefinement(d: Doc, name: string, edits: RefinementEdits) {
  const write = (path: Path, v: unknown) => writeAt(d, ['proxy-providers', name, ...path], v)
  const { filter, exclude, types, prefix, suffix, rename, set = {} } = edits
  if (filter !== undefined) write(TEXTS.filter, filter.trim())
  if (exclude !== undefined) write(TEXTS.exclude, exclude.trim())
  if (types !== undefined) write(TEXTS.types, types.trim())
  if (prefix !== undefined) write(TEXTS.prefix, prefix)
  if (suffix !== undefined) write(TEXTS.suffix, suffix)
  for (const [key, on] of Object.entries(set)) write(['override', key], on)
  if (rename) writeRenames(d, ['proxy-providers', name, 'override', 'proxy-name'], rename)
}

function writeRenames(d: Doc, path: Path, rename: Rename[]) {
  const rules = rename.filter((r) => r.pattern)
  const list = d.getIn(path)
  if (!isSeq(list) || rules.length === 0) return writeAt(d, path, rules)
  const says = (r: Rename | YAMLMap) => {
    const { pattern, target } = isMap(r) ? readRename(r) : r
    return JSON.stringify([pattern, target])
  }
  syncItems(list, rules, isMap, says, ({ pattern, target }, over) => {
    if (!over) return newItem(d, list, { pattern, target })
    over.set('pattern', pattern)
    over.set('target', target)
    return over
  })
}

/** A literal name in Mihomo's backtick-separated regexp list. */
export function exactPattern(name: string) {
  return '^' + name.replace(/[.*+?^\x24{}()|[\]\\]/g, '\\$&').replaceAll('\x60', '\\x60') + '$'
}
