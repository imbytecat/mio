import { isMap, isSeq, type YAMLMap } from 'yaml'

import { syncItems, writeAt, type Path } from '@/components/form/model'
import {
  forces,
  renames as renamesNodes,
  SETTABLE,
  type Processing,
  type Provider,
} from '@/components/library/model'
import { findKeyed } from '@/lib/config'
import { singledOut } from '@/lib/patterns'
import type { Rename, Settable } from '@/lib/types'
import type { Doc } from '@/lib/yaml/doc'
import { asBool, keyOf, newItem, str } from '@/lib/yaml/values'

/** What a profile does with the nodes of a source, on top of the library. */
export interface Refinement extends Processing {
  /** What the nodes connect through; '' for nothing. */
  dialer: string
  /** Settings for the nodes that have no field here. An edit can only take them out. */
  more: string[]
}

/** What to change; everything else stays as it is written. */
export type RefinementEdits = Partial<Refinement>

const TEXTS = {
  filter: ['filter'],
  excludeFilter: ['exclude-filter'],
  excludeType: ['exclude-type'],
  dialer: ['dialer-proxy'],
  prefix: ['override', 'additional-prefix'],
  suffix: ['override', 'additional-suffix'],
} satisfies Partial<Record<keyof Refinement, Path>>
const TEXT_KEYS = Object.keys(TEXTS) as (keyof typeof TEXTS)[]
/** What there are fields for in `override`. */
const OVERRIDES = new Set<string>([
  ...SETTABLE.map(({ key }) => key),
  'additional-prefix',
  'additional-suffix',
  'proxy-name',
])

const moreIn = (override: unknown): string[] =>
  isMap(override)
    ? override.items.map(({ key }) => keyOf(key)).filter((key) => !OVERRIDES.has(key))
    : []

/** The spaces around these are part of them. */
const VERBATIM = new Set<keyof Refinement>(['prefix', 'suffix'])

const readRename = (item: YAMLMap): Rename => ({
  pattern: str(item.get('pattern')),
  target: str(item.get('target')),
})

export function refinement(provider?: Provider): Refinement {
  const at = (path: Path) => provider?.node.getIn(path)
  const renames = at(['override', 'proxy-name'])
  const forced = (key: Settable) => asBool(at(['override', key]))
  const texts = Object.fromEntries(TEXT_KEYS.map((key) => [key, str(at(TEXTS[key]))]))
  return {
    ...(texts as Record<keyof typeof TEXTS, string>),
    renames: isSeq(renames) ? renames.items.filter((item) => isMap(item)).map(readRename) : [],
    set: Object.fromEntries(SETTABLE.map(({ key }) => [key, forced(key)])),
    more: moreIn(at(['override'])),
  }
}

/** What a profile sets for the nodes itself, in a few words; '' for nothing. */
export function settingsText(r: Refinement): string {
  const { single, others } = singledOut(r.excludeFilter)
  return [
    (r.filter || r.excludeType || others.length > 0) && '筛选',
    single.length > 0 && `停用 ${single.length} 个节点`,
    renamesNodes(r) && '改名',
    (forces(r) || r.more.length > 0) && '参数',
    r.dialer && '前置代理',
  ]
    .filter(Boolean)
    .join('、')
}

export function setRefinement(d: Doc, provider: string, edits: RefinementEdits) {
  const at = ['proxy-providers', provider]
  for (const key of TEXT_KEYS) {
    const text = edits[key]
    if (text !== undefined)
      writeAt(d, [...at, ...TEXTS[key]], VERBATIM.has(key) ? text : text.trim())
  }
  for (const [key, on] of Object.entries(edits.set ?? {})) writeAt(d, [...at, 'override', key], on)
  if (edits.renames) writeRenames(d, [...at, 'override', 'proxy-name'], edits.renames)
  if (edits.more)
    for (const key of moreIn(findKeyed(d, 'proxy-providers', provider)?.node.get('override')))
      if (!edits.more.includes(key)) writeAt(d, [...at, 'override', key], undefined)
}

function writeRenames(d: Doc, path: Path, renames: Rename[]) {
  const rules = renames.filter((r) => r.pattern)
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
