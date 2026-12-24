import {
  isMap,
  isNode,
  isScalar,
  isSeq,
  visit,
  type Scalar,
  type YAMLMap,
  type YAMLSeq,
} from 'yaml'

import { allRules, readRules, ruleTexts, ruleType, splitRule, withTarget, type Path } from './rules'
import {
  keyedItems,
  keyOf,
  namedItems,
  section,
  seqOf,
  setScalar,
  setValue,
  str,
  type Doc,
} from './yaml'

export interface Reference {
  /** Where, in words: "规则 #12", "策略组 节点选择 的成员" … */
  where: string
  path: Path
  /** The text of the rule, if it is one. */
  rule?: string
  /** The group it is in, if it is in one. */
  group?: string
}

const DNS_LISTS = [
  'nameserver',
  'fallback',
  'default-nameserver',
  'proxy-server-nameserver',
  'direct-nameserver',
]

/**
 * The outbound a DNS server is dialed through, named after a "#" beside
 * parameters, as in "https://1.1.1.1/dns-query#name&h3=true"; '' for none.
 */
export function serverOutbound(server: string): string {
  const at = server.indexOf('#')
  if (at < 0) return ''
  const parts = server.slice(at + 1).split('&')
  return parts.findLast((p) => p !== '' && !p.includes('=')) ?? ''
}

/** A DNS server that has an outbound, dialed through another one, or directly for ''. */
export function withOutbound(server: string, to: string): string {
  const from = serverOutbound(server)
  const at = server.indexOf('#')
  const parts = server.slice(at + 1).split('&')
  const kept = parts.map((p) => (p === from ? to : p)).filter(Boolean)
  return server.slice(0, at) + (kept.length > 0 ? `#${kept.join('&')}` : '')
}

function eachNameserver(doc: Doc, fn: (node: Scalar, server: string, outbound: string) => void) {
  const dns = section(doc, 'dns')
  if (!isMap(dns)) return
  const visit = (node: unknown) => {
    if (isScalar(node) && typeof node.value === 'string') {
      const outbound = serverOutbound(node.value)
      if (outbound) fn(node, node.value.slice(0, node.value.indexOf('#')), outbound)
    } else if (isSeq(node)) {
      node.items.forEach(visit)
    }
  }
  for (const key of DNS_LISTS) visit(dns.get(key, true))
  const policy = dns.get('nameserver-policy', true)
  if (isMap(policy)) policy.items.forEach((p) => visit(p.value))
}

/** A key as Mihomo writes it: the others use _, and + and ! say how to merge a value. */
export const plainKey = (key: unknown) =>
  keyOf(key)
    .toLowerCase()
    .replaceAll('_', '-')
    .replace(/^\+(?=[a-z])|[+!]$/g, '')

/** Settings of single clients that name outbounds. */
const NAMES_OUTBOUND =
  /^(proxy|proxies|outbounds?|final|default|(.+-)?detour|dialer-proxy|empty-fallback|default-selected)$/

/** An outbound that the section of a client names, and where. */
interface Named {
  client: string
  /** The keys that lead there in the section. */
  keys: string[]
  name: string
  rename: (to: string) => void
  /** Takes it out, and what that leaves empty. */
  remove: () => void
}

/**
 * The outbounds that sections of clients name: those of the profile, or those
 * of a group. The one of dae has names of its own for them.
 */
function namedByClients(owner: unknown): Named[] {
  const out: Named[] = []
  let client = ''
  /** Goes through the pairs of a mapping, or the items of a list. */
  const each = <T>(of: { items: T[] }, drop: () => void, fn: (item: T, drop: () => void) => void) =>
    of.items.forEach((item) =>
      fn(item, () => {
        of.items = of.items.filter((other) => other !== item)
        if (of.items.length === 0) drop()
      }),
    )
  const walk = (value: unknown, path: string[], remove: () => void) => {
    if (isMap(value)) each(value, remove, (p, drop) => walk(p.value, [...path, keyOf(p.key)], drop))
    else if (isSeq(value)) each(value, remove, (item, drop) => walk(item, path, drop))
    if (!isScalar(value)) return
    const text = str(value)
    const key = plainKey(path.at(-1))
    const dns = path.some((k) => plainKey(k) === 'dns')
    const add = (name: string, renamed: (to: string) => string) => {
      const rename = (to: string) => setScalar(value, renamed(to))
      if (name) out.push({ client, keys: path, name, rename, remove })
    }
    if (key === 'rules' || path.includes('sub-rules'))
      add(splitRule(text).target, (to) => withTarget(text, to))
    else if (dns && text.includes('#')) add(serverOutbound(text), (to) => withOutbound(text, to))
    // The final one of DNS is a server.
    else if (NAMES_OUTBOUND.test(key) && !(dns && key === 'final')) add(text, (to) => to)
  }
  if (!isMap(owner)) return out
  for (client of ['mihomo', 'sing-box'])
    walk(owner.get(client, true), [], () => owner.delete(client))
  return out
}

/** Nodes inside inline proxy-providers. */
function eachPayloadProxy(doc: Doc, fn: (provider: string, index: number, node: YAMLMap) => void) {
  for (const p of keyedItems(doc, 'proxy-providers')) {
    const payload = p.node.get('payload', true)
    if (!isSeq(payload)) continue
    payload.items.forEach((item, i) => {
      if (isMap(item)) fn(p.name, i, item)
    })
  }
}

/** The sections of a profile that entries are in, unlike blocks that only hold anchors. */
export const SECTIONS: ReadonlySet<string> = new Set([
  'proxies',
  'proxy-providers',
  'proxy-groups',
  'rule-providers',
  'rules',
  'dns',
])

/**
 * What entries share through anchors kept apart from them, as in
 * `x-base: &base {…}`. An edit to every entry that names something goes for
 * these too, so entries go on sharing them.
 */
export function anchored(doc: Doc) {
  const out: { maps: YAMLMap[]; lists: YAMLSeq[]; texts: Scalar[] } = {
    maps: [],
    lists: [],
    texts: [],
  }
  if (!isMap(doc.contents)) return out
  for (const { key, value } of doc.contents.items) {
    if (SECTIONS.has(keyOf(key)) || !isNode(value)) continue
    visit(value, {
      Map: (_, n) => {
        if (n.anchor) out.maps.push(n)
      },
      Seq: (_, n) => {
        if (n.anchor) out.lists.push(n)
      },
      Scalar: (_, n) => {
        if (n.anchor) out.texts.push(n)
      },
    })
  }
  return out
}

/** The mappings of groups, and those they share. */
function groupMaps(doc: Doc): YAMLMap[] {
  return [...namedItems(doc, 'proxy-groups').map((g) => g.node), ...anchored(doc).maps]
}

/** The lists groups have under a key, and those they share. */
function groupLists(doc: Doc, key: 'proxies' | 'use'): YAMLSeq[] {
  const own = groupMaps(doc).flatMap((g) => {
    const list = g.get(key, true)
    return isSeq(list) ? [list] : []
  })
  return [...own, ...anchored(doc).lists]
}

/** Places that send traffic to, or dial through, an outbound. */
export function referencesTo(doc: Doc, name: string): Reference[] {
  const out: Reference[] = []
  for (const g of namedItems(doc, 'proxy-groups')) {
    const add = (what: string, ...at: string[]) =>
      out.push({
        where: `策略组「${g.name}」的${what}`,
        path: ['proxy-groups', g.index, ...at],
        group: g.name,
      })
    const members = g.node.get('proxies', true)
    if (isSeq(members) && members.items.some((m) => str(m) === name)) add('成员', 'proxies')
    if (str(g.node.get('default-selected')) === name) add('默认成员', 'default-selected')
    if (str(g.node.get('empty-fallback')) === name) add('备用出口', 'empty-fallback')
    for (const n of namedByClients(g.node)) {
      if (n.name === name) add(` ${n.client} 部分的 ${n.keys.join('.')}`, n.client, ...n.keys)
    }
  }
  for (const p of namedItems(doc, 'proxies')) {
    if (str(p.node.get('dialer-proxy')) === name) {
      out.push({ where: `节点「${p.name}」的前置代理`, path: ['proxies', p.index] })
    }
  }
  eachPayloadProxy(doc, (provider, i, node) => {
    if (str(node.get('dialer-proxy')) === name) {
      out.push({
        where: `「${provider}」中节点「${str(node.get('name'))}」的前置代理`,
        path: ['proxy-providers', provider, 'payload', i],
      })
    }
  })
  for (const p of keyedItems(doc, 'proxy-providers')) {
    const override = p.node.get('override', true)
    if (
      str(p.node.get('dialer-proxy')) === name ||
      (isMap(override) && str(override.get('dialer-proxy')) === name)
    ) {
      out.push({ where: `「${p.name}」的前置代理`, path: ['proxy-providers', p.name] })
    }
  }
  for (const { raw, index, path } of allRules(readRules(seqOf(doc, 'rules')))) {
    if (splitRule(raw).target === name) out.push({ where: `规则 #${index + 1}`, path, rule: raw })
  }
  eachNameserver(doc, (_node, server, outbound) => {
    if (outbound === name) out.push({ where: `DNS 服务器 ${server}`, path: ['dns'] })
  })
  for (const { client, keys, name: named } of namedByClients(doc.contents)) {
    if (named === name)
      out.push({ where: `${client} 部分的 ${keys.join('.')}`, path: [client, ...keys] })
  }
  return out
}

/** Renames a group or proxy and every reference to it. */
export function renameOutbound(doc: Doc, from: string, to: string) {
  if (from === to) return
  const rename = (node: unknown) => {
    if (isScalar(node) && str(node) === from) setScalar(node, to)
  }
  for (const key of ['proxy-groups', 'proxies'] as const) {
    for (const { name, node } of namedItems(doc, key)) {
      if (name === from) setValue(doc, node, 'name', to)
    }
  }
  for (const members of groupLists(doc, 'proxies')) members.items.forEach(rename)
  for (const g of groupMaps(doc)) {
    rename(g.get('empty-fallback', true))
    rename(g.get('default-selected', true))
  }
  const { maps, texts } = anchored(doc)
  texts.forEach(rename)
  for (const p of namedItems(doc, 'proxies')) rename(p.node.get('dialer-proxy', true))
  eachPayloadProxy(doc, (_provider, _i, node) => rename(node.get('dialer-proxy', true)))
  for (const p of [...keyedItems(doc, 'proxy-providers').map((p) => p.node), ...maps]) {
    rename(p.get('dialer-proxy', true))
    const override = p.get('override', true)
    if (isMap(override)) rename(override.get('dialer-proxy', true))
  }
  retargetRules(doc, from, to)
  eachNameserver(doc, (node, _server, outbound) => {
    if (outbound === from) node.value = withOutbound(str(node), to)
  })
  for (const owner of [doc.contents, ...groupMaps(doc)]) {
    for (const n of namedByClients(owner)) if (n.name === from) n.rename(to)
  }
}

/** Points every rule that targets `from` at `to`, used before deleting a group. */
export function retargetRules(doc: Doc, from: string, to: string) {
  const { maps, lists, texts } = anchored(doc)
  const shared = ruleTexts([...texts, ...maps, ...lists.flatMap((l) => l.items)])
  const own = ruleTexts(seqOf(doc, 'rules')?.items ?? [])
  for (const text of [...own, ...shared.filter((t) => ruleType(splitRule(str(t)).type))]) {
    const raw = str(text)
    if (isScalar(text) && splitRule(raw).target === from) setScalar(text, withTarget(raw, to))
  }
}

/** Takes a name out of a list the groups have, and the lists that leaves empty. */
function removeListed(doc: Doc, key: 'proxies' | 'use', name: string) {
  for (const list of groupLists(doc, key)) list.items = list.items.filter((i) => str(i) !== name)
  for (const g of groupMaps(doc)) {
    const list = g.get(key, true)
    if (isSeq(list) && list.items.length === 0) g.delete(key)
  }
}

/** Takes a group or proxy out of the groups: their members, and what else they name. */
export function removeMember(doc: Doc, name: string) {
  removeListed(doc, 'proxies', name)
  for (const g of groupMaps(doc)) {
    for (const key of ['default-selected', 'empty-fallback'])
      if (str(g.get(key)) === name) g.delete(key)
    for (const n of namedByClients(g)) if (n.name === name) n.remove()
  }
}

/** Takes a provider out of every group's `use`. */
export const removeProviderUse = (doc: Doc, name: string) => removeListed(doc, 'use', name)
