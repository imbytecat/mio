import { isMap, isScalar, isSeq, type Scalar, type YAMLMap, type YAMLSeq } from 'yaml'

import { mapOf, plainKey, seqOf } from './config'
import { rerouted, ruleTexts, splitRule, type Path } from './rules'
import { originsOf, type Shared } from './yaml/anchors'
import { takeFrom } from './yaml/comments'
import type { Doc } from './yaml/doc'
import { keyOf, renameKeys, setScalar, str } from './yaml/values'

// A config names its outbounds in many places: as members of groups, in rules,
// as dialers, beside DNS servers and where a listener sends what comes in.
// This is all there is to know about them, so names are found, changed and
// taken out in the same places. The server checks the same ones:
// references.yaml has every one, for the tests of both.

/** A value of a config, and where it is. */
interface Value {
  node: Scalar
  path: Path
  /** What it is in, from the top: each list or mapping, with the item of it. */
  trail: [YAMLMap | YAMLSeq, unknown][]
}

/** Every value of a config. */
function valuesOf(doc: Doc): Value[] {
  const out: Value[] = []
  const walk = (node: unknown, path: Path, trail: Value['trail']) => {
    if (isScalar(node)) out.push({ node, path, trail })
    else if (isSeq(node))
      node.items.forEach((item, i) => walk(item, [...path, i], [...trail, [node, item]]))
    else if (isMap(node))
      for (const pair of node.items)
        walk(pair.value, [...path, keyOf(pair.key)], [...trail, [node, pair]])
  }
  walk(doc.contents, [], [])
  return out
}

/** Takes a value out, and what that leaves empty. */
function takeOut({ trail }: Value) {
  for (const [from, item] of trail.toReversed())
    if (!takeFrom(from, (other: unknown) => other === item)) return
}

// ---------------------------------------------------------------------------
// Values that name an outbound

/** What an outbound is named for. */
type Role =
  /** A group has it as a member, or for one, and goes on without it. */
  | 'member'
  | 'rule'
  /** Something connects through it. */
  | 'way'
  /** A DNS server is dialed through it. */
  | 'server'
  /** The DNS server of the network this very node is in, which no other knows. */
  | 'network'

/** How a value names an outbound. */
interface Naming {
  name: string
  as: Role
  /** The value with another one in its place, or, for '', without any: '' when nothing is left. */
  naming: (to: string) => string
  /** What is wrong with a name that does not fit beside what else is in the value. */
  unfit?: string
}

/** Reads a value of some kind. The name is '' when there is none in it. */
type Read = (text: string) => Naming

const itself =
  (as: Role): Read =>
  (name) => ({ name, as, naming: (to) => to })

const asMember = itself('member')
const asWay = itself('way')

const inRule: Read = (text) => {
  const { type, outbound } = splitRule(text)
  return {
    // One that hands over to sub-rules names these.
    name: type === 'SUB-RULE' ? '' : outbound,
    as: 'rule',
    naming: (to) => rerouted(text, to),
    unfit: '已被规则使用，名称不能包含英文逗号',
  }
}

/** A tunnel in one line: "tcp/udp,127.0.0.1:6553,1.1.1.1:53,name". */
const inTunnel: Read = (text) => {
  const parts = text.split(',')
  return {
    name: parts.length === 4 ? parts[3]!.trim() : '',
    as: 'way',
    naming: (to) => [...parts.slice(0, 3), ...(to ? [to] : [])].join(','),
    unfit: '已被 tunnels 使用，名称不能包含英文逗号',
  }
}

/** What an address has behind its "#": parameters, and the outbound among them. */
const besides = (server: string): string[] => {
  const at = server.indexOf('#')
  return at < 0 ? [] : server.slice(at + 1).split('&')
}

/**
 * The outbound a DNS server is dialed through, named after a "#" beside
 * parameters, as in "https://1.1.1.1/dns-query#name&h3=true"; '' for none.
 */
const serverOutbound = (server: string): string =>
  besides(server).findLast((part) => part !== '' && !part.includes('=')) ?? ''

/** A DNS server that has an outbound, dialed through another one, or directly for ''. */
function withOutbound(server: string, to: string): string {
  const from = serverOutbound(server)
  const kept = besides(server)
    .map((part) => (part === from ? to : part))
    .filter(Boolean)
  return server.replace(/#.*/s, '') + (kept.length > 0 ? `#${kept.join('&')}` : '')
}

/**
 * The DNS server of a network, which is asked through the node that is in it:
 * "ts://name". Mihomo reads the name as the host of an address.
 */
const OF_NETWORK = /^(\s*(?:ts|tailscale|et|easytier):\/\/)([^\s/?#@:%\\^`{|}]+)((?:[/?#].*)?)$/is

const inServer: Read = (text) => {
  const [, scheme = '', node, more = ''] = OF_NETWORK.exec(text) ?? []
  if (node)
    return {
      name: node,
      as: 'network',
      naming: (to) => to && scheme + to + more,
      unfit: '已被 DNS 服务器地址引用，名称不能包含空格和 / ? # @ : % 等符号',
    }
  return {
    name: serverOutbound(text),
    as: 'server',
    naming: (to) => withOutbound(text, to),
    unfit: '已被 DNS 服务器使用，名称不能包含 & 和 =',
  }
}

/** How the values at a place name an outbound; undefined where none is named. */
function readerAt([section, ...path]: Path): Read | undefined {
  const keys = path.filter((key) => typeof key === 'string').map(plainKey)
  const key = keys.at(-1) ?? ''
  switch (section) {
    case 'proxy-groups':
      return Object.hasOwn(IN_GROUP, key) ? asMember : undefined
    case 'rules':
    case 'sub-rules': {
      // An entry may have more to say than the rule.
      const inEntry = keys.length > (section === 'rules' ? 0 : 1)
      return !inEntry || /^rules?$/.test(key) ? inRule : undefined
    }
    case 'dns':
      return inServer
    case 'proxies':
    case 'ntp':
      return key === 'dialer-proxy' ? asWay : undefined
    case 'proxy-providers':
    case 'rule-providers':
      // Headers can be called anything.
      return key === 'dialer-proxy' || (key === 'proxy' && keys.length === 2) ? asWay : undefined
    case 'tunnels':
      return keys.length === 0 ? inTunnel : key === 'proxy' ? asWay : undefined
    case 'listeners':
      // At any depth, but users can be called anything too.
      return key === 'proxy' && !/\b(users|headers)\b/.test(keys.join()) ? asWay : undefined
  }
  return undefined
}

const IN_GROUP: Record<string, string> = {
  proxies: '成员',
  'default-selected': '默认成员',
  'empty-fallback': '备用策略',
}

interface Use extends Value, Naming {}

/** Every place that names an outbound, or the one of a name. */
const usesOf = (doc: Doc, name?: string): Use[] =>
  valuesOf(doc).flatMap((value) => {
    const said = readerAt(value.path)?.(str(value.node))
    return said?.name && (name === undefined || said.name === name) ? [{ ...value, ...said }] : []
  })

/** Every outbound a config names. */
export const outboundsInUse = (doc: Doc): Set<string> => new Set(usesOf(doc).map((u) => u.name))

/**
 * Why some place that names an outbound cannot name one called `to` instead,
 * or null: a rule and a DNS server have signs that part the name from what is
 * beside it.
 */
export const misfit = (doc: Doc, name: string, to: string): string | null =>
  usesOf(doc, name).find(({ path, naming }) => readerAt(path)?.(naming(to)).name !== to)?.unfit ??
  null

// ---------------------------------------------------------------------------
// Saying where

export interface Reference {
  /** Where, in words: "规则 #12", "策略组“节点选择”的成员" … */
  where: string
  path: Path
  node: Scalar
  /** The text of the rule, if it is one. */
  rule?: string
  /** The group it is in, if it is in one. */
  group?: string
}

/** Says where a use is. `nameOf` has what people call a proxy-provider by its key. */
function placesIn(doc: Doc, nameOf: (key: string) => string): (use: Use) => string {
  const lists = mapOf(doc, 'sub-rules')?.items.map((list) => list.value) ?? []
  const numbers = new Map(
    [seqOf(doc, 'rules'), ...lists].flatMap((list) =>
      ruleTexts(isSeq(list) ? list.items : []).map((node, i) => [node, i + 1] as const),
    ),
  )
  const nameAt = (path: Path) => str(doc.getIn([...path, 'name']))
  return ({ path, node }) => {
    const [section, at, key = ''] = path
    switch (section) {
      case 'proxy-groups':
        return `策略组“${nameAt(path.slice(0, 2))}”的${IN_GROUP[plainKey(key)]}`
      case 'proxies':
        return `节点“${nameAt(path.slice(0, 2))}”的前置代理`
      case 'proxy-providers':
      case 'rule-providers': {
        const name = section === 'proxy-providers' ? nameOf(String(at)) : at
        const of = key === 'payload' ? `中节点“${nameAt(path.slice(0, 4))}”` : ''
        return `“${name}”${of}的${key === 'proxy' ? '下载代理' : '前置代理'}`
      }
      case 'rules':
        return `规则 #${numbers.get(node)}`
      case 'sub-rules':
        return `子规则“${at}” #${numbers.get(node)}`
      case 'dns':
        return `DNS 服务器“${str(node).replace(/#.*/s, '')}”`
      case 'listeners':
        return `监听器“${nameAt(path.slice(0, 2))}”的策略`
      case 'tunnels':
        return `tunnels 第 ${Number(at) + 1} 项的策略`
      default:
        return `${section} 的前置代理`
    }
  }
}

/** Places that send traffic to, or dial through, an outbound. */
export function referencesTo(
  doc: Doc,
  name: string,
  nameOf: (key: string) => string = (key) => key,
): Reference[] {
  const place = placesIn(doc, nameOf)
  return usesOf(doc, name).map((use) => {
    const { path, node, as } = use
    return {
      where: place(use),
      path,
      node,
      ...(as === 'rule' && { rule: str(node) }),
      ...(as === 'member' && { group: str(doc.getIn([...path.slice(0, 2), 'name'])) }),
    }
  })
}

// ---------------------------------------------------------------------------
// Editing. What entries share through an anchor changes along with every one of
// them, so they go on sharing it.

/** Goes through values, and what each was written out from. */
function wherever<T extends Value>(
  doc: Doc,
  shared: Shared,
  values: T[],
  edit: (value: Value, of: T) => void,
) {
  const all = new Map<unknown, Value>(valuesOf(doc).map((value) => [value.node, value]))
  for (const value of values)
    for (const node of [value.node, ...originsOf(shared, value.node)]) {
      const found = all.get(node)
      if (found) edit(found, value)
    }
}

const rename = (doc: Doc, shared: Shared, uses: Use[], to: string) =>
  wherever(doc, shared, uses, ({ node }, { naming }) => setScalar(node, naming(to)))

/** Has places do without the outbound they name. One that is for nothing else goes itself. */
const letGo = (doc: Doc, shared: Shared, uses: Use[]) =>
  wherever(doc, shared, uses, (value, { naming }) => {
    const left = naming('')
    if (left) setScalar(value.node, left)
    else takeOut(value)
  })

/** Renames a group or proxy and every reference to it. */
export function renameOutbound(doc: Doc, shared: Shared, from: string, to: string) {
  if (from === to) return
  const names = valuesOf(doc).filter(
    ({ path: [section = '', , key], node }) =>
      /^(proxies|proxy-groups)$/.test(String(section)) && key === 'name' && str(node) === from,
  )
  wherever(doc, shared, names, ({ node }) => setScalar(node, to))
  rename(doc, shared, usesOf(doc, from), to)
}

/**
 * Lets go of an outbound that is about to go: groups do without it, and what
 * else names it uses another one, if there is one to use.
 */
export function replaceOutbound(doc: Doc, shared: Shared, from: string, to: string) {
  const { member = [], others = [] } = Object.groupBy(usesOf(doc, from), ({ as }) =>
    as === 'member' ? 'member' : 'others',
  )
  letGo(doc, shared, member)
  if (to)
    rename(
      doc,
      shared,
      others.filter(({ as }) => as !== 'network'),
      to,
    )
}

/** Where groups draw on providers. */
const providerUses = (doc: Doc): Value[] =>
  valuesOf(doc).filter(
    ({ path: [section, , key = ''] }) => section === 'proxy-groups' && plainKey(key) === 'use',
  )

/** Takes a provider out of every group's `use`. */
export const removeProviderUse = (doc: Doc, shared: Shared, key: string) =>
  wherever(
    doc,
    shared,
    providerUses(doc).filter(({ node }) => str(node) === key),
    takeOut,
  )

/** Gives providers other keys by those they have, and has groups draw on them by these. */
export function renameProviders(doc: Doc, shared: Shared, keys: Map<string, string>) {
  const uses = providerUses(doc).flatMap((use) => {
    const to = keys.get(str(use.node))
    return to === undefined ? [] : [{ ...use, to }]
  })
  wherever(doc, shared, uses, ({ node }, { to }) => setScalar(node, to))
  renameKeys(mapOf(doc, 'proxy-providers'), keys)
}
