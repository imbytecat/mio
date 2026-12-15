import { isMap, isNode, isSeq, visit } from 'yaml'

import { readRows } from './rules'
import type { RuleSet } from './types'
import { ensureMap, keyedItems, keyOf, mapOf, root, seqOf, str, uniqueName, type Doc } from './yaml'

// A profile's rules match on sets of the rule library through rule-providers
// whose url is mio://rulesets/<id>, under a name of the profile's own. The
// panel keeps those entries itself: one for every set something refers to.

const SCHEME = 'mio://rulesets/'

export const ruleSetRef = (id: string) => SCHEME + id

/** The set of the library a rule-provider url refers to, or null. */
export function ruleSetIdOf(url: string): string | null {
  if (!url.startsWith(SCHEME)) return null
  const id = url.slice(SCHEME.length)
  return id && !/[/?#]/.test(id) ? id : null
}

/** The profile's names for sets of the library, with the set each one uses. */
export function librarySets(doc: Doc): Map<string, string> {
  const out = new Map<string, string>()
  for (const { name, node } of keyedItems(doc, 'rule-providers')) {
    const id = str(node.get('type')) === 'http' ? ruleSetIdOf(str(node.get('url'))) : null
    if (id) out.set(name, id)
  }
  return out
}

/** The library's sets by the name the profile uses for them, for what lists rules. */
export function setsByName(doc: Doc, library: RuleSet[] | undefined): Map<string, RuleSet> {
  const byId = new Map((library ?? []).map((s) => [s.id, s]))
  const out = new Map<string, RuleSet>()
  for (const [name, id] of librarySets(doc)) {
    const set = byId.get(id)
    if (set) out.set(name, set)
  }
  return out
}

const RULE_SET = /(?:^|[(,])\s*RULE-SET\s*,\s*([^,()]+?)\s*(?=[,)]|$)/gi

/**
 * The rule-providers something refers to: rules, those turned off
 * included, and settings that match on sets, such as the DNS policy, the
 * fake-ip filter, the sniffer and the routes of tun. Mirrors the server's
 * Config.ruleSetRefs.
 */
export function ruleSetNamesInUse(doc: Doc): Set<string> {
  const used = new Set<string>()
  for (const row of readRows(seqOf(doc, 'rules'))) {
    if (row.kind !== 'rule') continue
    for (const m of row.raw.matchAll(RULE_SET)) used.add(m[1]!)
  }
  for (const pair of root(doc).items) {
    const key = keyOf(pair.key)
    if (key === 'rules' || key === 'rule-providers') continue
    if (key === 'tun' && isMap(pair.value)) {
      for (const k of ['route-address-set', 'route-exclude-address-set']) {
        const list = pair.value.get(k, true)
        if (isSeq(list)) list.items.forEach((item) => used.add(str(item)))
      }
      continue
    }
    if (!isNode(pair.value)) continue
    visit(pair.value, {
      Scalar(_, node) {
        const v = typeof node.value === 'string' ? node.value : ''
        if (!/^rule-set:/i.test(v)) return
        for (const name of v.slice('rule-set:'.length).split(',')) used.add(name.trim())
      },
    })
  }
  return used
}

/** The name the profile uses for a set of the library, adding a rule-provider for it when it has none. */
export function ruleSetName(d: Doc, set: Pick<RuleSet, 'id' | 'name'>): string {
  for (const [name, id] of librarySets(d)) if (id === set.id) return name
  const map = ensureMap(d, 'rule-providers')
  const name = uniqueName(
    set.name,
    keyedItems(d, 'rule-providers').map((p) => p.name),
  )
  map.set(name, d.createNode({ type: 'http', url: ruleSetRef(set.id) }, { flow: true }))
  return name
}

/** Removes the rule-providers of library sets nothing refers to anymore. */
export function pruneRuleSets(d: Doc) {
  const map = mapOf(d, 'rule-providers')
  if (!map) return
  const library = librarySets(d)
  if (library.size === 0) return
  const used = ruleSetNamesInUse(d)
  map.items = map.items.filter((pair) => {
    const name = keyOf(pair.key)
    return !library.has(name) || used.has(name)
  })
  if (map.items.length === 0) root(d).delete('rule-providers')
}
