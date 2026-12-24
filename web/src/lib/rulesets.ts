import { isNode, isSeq, visit } from 'yaml'

import { ruleTexts } from './rules'
import type { RuleSet } from './types'
import { ensureMap, keyedItems, keyOf, mapOf, root, str, uniqueName, type Doc } from './yaml'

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

/** Settings that hold names of rule sets: the routes of tun, and rules of sing-box. */
const SET_KEYS = /^(route-(exclude-)?address-set|rule_set)$/

/**
 * The rule-providers something refers to: rules, those turned off
 * included, settings that match on sets, such as the DNS policy and the
 * fake-ip filter, and the sections of clients. Mirrors the server's
 * Config.ruleSetRefs.
 */
export function ruleSetNamesInUse(doc: Doc): Set<string> {
  const used = new Set<string>()
  const read = (text: string) => {
    for (const m of text.matchAll(RULE_SET)) used.add(m[1]!)
    if (/^rule-set:/i.test(text))
      for (const name of text.slice('rule-set:'.length).split(',')) used.add(name.trim())
  }
  for (const { key, value } of root(doc).items) {
    if (keyOf(key) === 'rules')
      ruleTexts(isSeq(value) ? value.items : [])
        .map(str)
        .forEach(read)
    else if (keyOf(key) !== 'rule-providers' && isNode(value))
      visit(value, {
        Scalar: (_, node) => read(str(node)),
        Pair: (_, pair) => {
          if (!SET_KEYS.test(keyOf(pair.key))) return
          for (const name of isSeq(pair.value) ? pair.value.items : [pair.value])
            if (str(name)) used.add(str(name))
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

/**
 * Removes the rule-providers of library sets nothing refers to anymore. One
 * nothing referred to before is someone's own business.
 */
export function pruneRuleSets(d: Doc, before: Set<string>) {
  const map = mapOf(d, 'rule-providers')
  if (!map) return
  const library = librarySets(d)
  const used = ruleSetNamesInUse(d)
  map.items = map.items.filter((pair) => {
    const name = keyOf(pair.key)
    return !library.has(name) || !before.has(name) || used.has(name)
  })
  if (map.items.length === 0) root(d).delete('rule-providers')
}
