import { isMap, isNode, isScalar, isSeq, visit, type Scalar } from 'yaml'

import { ensureMap, keyedItems, mapOf, plainKey } from './config'
import { newID } from './ident'
import { ruleTexts } from './rules'
import type { RuleSet } from './types'
import { originsOf, type Shared } from './yaml/anchors'
import { takeFrom } from './yaml/comments'
import { root, type Doc } from './yaml/doc'
import { keyOf, renameKeys, setScalar, str } from './yaml/values'

// A profile's rules match on sets of the rule library through rule-providers
// whose url is mio://rulesets/<id>, and whose key is the ID people gave the set.
// The panel keeps those entries itself: one for every set something refers to.

const SCHEME = 'mio://rulesets/'

export const ruleSetRef = (id: string) => SCHEME + id

/** The set of the library a rule-provider url refers to, or null. */
export function ruleSetIdOf(url: string): string | null {
  if (!url.startsWith(SCHEME)) return null
  const id = url.slice(SCHEME.length)
  return id && !/[/?#]/.test(id) ? id : null
}

/** The keys a profile has sets of the library under, with the set of each. */
export function librarySets(doc: Doc): Map<string, string> {
  const out = new Map<string, string>()
  for (const { key, node } of keyedItems(doc, 'rule-providers')) {
    const id = str(node.get('type')) === 'http' ? ruleSetIdOf(str(node.get('url'))) : null
    if (id) out.set(key, id)
  }
  return out
}

/** The library's sets by the keys the profile has them under, for what lists rules. */
export function setsByKey(doc: Doc, library: RuleSet[] | undefined): Map<string, RuleSet> {
  const byId = new Map((library ?? []).map((s) => [s.id, s]))
  const out = new Map<string, RuleSet>()
  for (const [key, id] of librarySets(doc)) {
    const set = byId.get(id)
    if (set) out.set(key, set)
  }
  return out
}

/** What becomes of the key of a set, wherever something matches on it. */
type Keys = (key: string) => string

/** A rule that matches on other sets: its own, or those of the conditions it puts together. */
function withSets(rule: string, keys: Keys): string {
  const put = (_: string, before: string, key: string) => `${before}RULE-SET,${keys(key)}`
  return rule
    .replaceAll(/^\s+|(?<=[(,])\s+|\s+(?=[),]|$)/g, '')
    .replace(/^()rule-set,([^,]*)/i, put)
    // A condition ends with its parenthesis. The key may have some too, in pairs.
    .replace(/(\()rule-set,((?:\([^(),]*\)|[^(),])*)/gi, put)
}

/** The sets a rule matches on. */
export function setsIn(rule: string): string[] {
  const out: string[] = []
  if (/rule-set/i.test(rule))
    withSets(rule, (key) => {
      if (key) out.push(key)
      return key
    })
  return out
}

/** A text of a config that names sets. */
interface Use {
  node: Scalar
  /** The sets it names. */
  sets: string[]
  /** The text with others in their place. */
  naming: (keys: Keys) => string
}

/** Settings of TUN, and of listeners for it, that list rule sets. */
const SET_KEYS = /^route-(exclude-)?address-set$/

/**
 * All that matches on rule-providers: rules, those turned off included, and
 * settings, such as the DNS policy and the fake-ip filter. Mirrors the server's
 * Config.ruleSetRefs.
 */
function usesOf(doc: Doc): Use[] {
  const out: Use[] = []
  const add = (node: unknown, sets: string[], naming: Use['naming']) => {
    if (isScalar(node) && sets.length > 0) out.push({ node, sets, naming })
  }
  const inRule = (node: unknown) => {
    const text = str(node)
    add(node, setsIn(text), (keys) => withSets(text, keys))
  }
  const inSetting = (node: unknown) => {
    const list = /^rule-set:(.*)/is.exec(str(node))?.[1]
    if (list === undefined) return inRule(node)
    const sets = list.split(',').map((key) => key.trim())
    add(node, sets, (keys) => `rule-set:${sets.map(keys).join(',')}`)
  }
  const inRules = (list: unknown) => ruleTexts(isSeq(list) ? list.items : []).forEach(inRule)
  for (const { key, value } of isMap(doc.contents) ? doc.contents.items : []) {
    const section = keyOf(key)
    if (section === 'rules') inRules(value)
    else if (section === 'sub-rules') {
      if (isMap(value)) for (const list of value.items) inRules(list.value)
    } else if (section !== 'rule-providers' && isNode(value))
      visit(value, {
        Scalar: (_, node) => inSetting(node),
        Pair: (_, pair) => {
          if (!SET_KEYS.test(plainKey(pair.key))) return undefined
          for (const node of isSeq(pair.value) ? pair.value.items : [pair.value])
            add(node, [str(node)].filter(Boolean), (keys) => keys(str(node)))
          return visit.SKIP
        },
      })
  }
  return out
}

/** The rule-providers something matches on. */
export const ruleSetsInUse = (doc: Doc): Set<string> =>
  new Set(usesOf(doc).flatMap(({ sets }) => sets))

/** Gives rule-providers other keys by those they have, and has everything match on them by these. */
export function renameRuleSets(doc: Doc, shared: Shared, keys: Map<string, string>) {
  for (const { node, sets, naming } of usesOf(doc)) {
    if (!sets.some((key) => keys.has(key))) continue
    const text = naming((key) => keys.get(key) ?? key)
    for (const one of [node, ...originsOf(shared, node)]) if (isScalar(one)) setScalar(one, text)
  }
  renameKeys(mapOf(doc, 'rule-providers'), keys)
}

/** The key the profile has a set of the library under, adding a rule-provider for it when there is none. */
export function ruleSetKey(d: Doc, set: Pick<RuleSet, 'id' | 'key'>): string {
  for (const [key, id] of librarySets(d)) if (id === set.id) return key
  const map = ensureMap(d, 'rule-providers')
  const key = newID(
    keyedItems(d, 'rule-providers').map((p) => p.key),
    set.key,
  )
  map.set(key, d.createNode({ type: 'http', url: ruleSetRef(set.id) }, { flow: true }))
  return key
}

/**
 * Removes the rule-providers of library sets nothing refers to anymore. One
 * nothing referred to before is someone's own business.
 */
export function pruneRuleSets(d: Doc, before: Set<string>) {
  const map = mapOf(d, 'rule-providers')
  if (!map) return
  const library = librarySets(d)
  const used = ruleSetsInUse(d)
  const count = map.items.length
  const isBare = takeFrom(map, (pair) => {
    const key = keyOf(pair.key)
    return library.has(key) && before.has(key) && !used.has(key)
  })
  if (count > 0 && isBare) root(d).delete('rule-providers')
}
