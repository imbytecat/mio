import { isMap, isNode, isSeq, visit } from 'yaml'

import { ensureMap, keyedItems, mapOf, plainKey } from './config'
import { ruleTexts, splitRule } from './rules'
import type { RuleSet } from './types'
import { uniqueName } from './utils'
import { takeFrom } from './yaml/comments'
import { root, type Doc } from './yaml/doc'
import { keyOf, str, strList } from './yaml/values'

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

/** What is in each pair of parentheses of a text, those inside others included. */
function inParentheses(text: string): string[] {
  const out: string[] = []
  const open: number[] = []
  for (let i = 0; i < text.length; i++) {
    if (text[i] === '(') open.push(i)
    else if (text[i] === ')' && open.length > 0) out.push(text.slice(open.pop()! + 1, i))
  }
  return out
}

/** The sets a rule matches on: its own, or those of the conditions it puts together. */
export const setsIn = (rule: string): string[] =>
  /rule-set/i.test(rule)
    ? [rule, ...inParentheses(rule)]
        .map(splitRule)
        .flatMap(({ type, payload }) => (type === 'RULE-SET' && payload ? [payload] : []))
    : []

/** Settings of TUN, and of listeners for it, that hold names of rule sets. */
const SET_KEYS = /^route-(exclude-)?address-set$/

/**
 * The rule-providers something refers to: rules, those turned off
 * included, and settings that match on sets, such as the DNS policy and the
 * fake-ip filter. Mirrors the server's Config.ruleSetRefs.
 */
export function ruleSetNamesInUse(doc: Doc): Set<string> {
  const used = new Set<string>()
  const read = (text: string) => {
    for (const name of setsIn(text)) used.add(name)
    if (/^rule-set:/i.test(text))
      for (const name of text.slice('rule-set:'.length).split(',')) used.add(name.trim())
  }
  const readRules = (list: unknown) =>
    ruleTexts(isSeq(list) ? list.items : [])
      .map(str)
      .forEach(read)
  for (const { key, value } of root(doc).items) {
    const section = keyOf(key)
    if (section === 'rules') readRules(value)
    else if (section === 'sub-rules') {
      if (isMap(value)) for (const list of value.items) readRules(list.value)
    } else if (section !== 'rule-providers' && isNode(value))
      visit(value, {
        Scalar: (_, node) => read(str(node)),
        Pair: (_, pair) => {
          if (!SET_KEYS.test(plainKey(pair.key))) return
          for (const name of strList(pair.value)) if (name) used.add(name)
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
  const count = map.items.length
  const isBare = takeFrom(map, (pair) => {
    const name = keyOf(pair.key)
    return library.has(name) && before.has(name) && !used.has(name)
  })
  if (count > 0 && isBare) root(d).delete('rule-providers')
}
