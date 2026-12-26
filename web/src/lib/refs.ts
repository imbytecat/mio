import {
  isCollection,
  isMap,
  isPair,
  isScalar,
  isSeq,
  Scalar,
  type Pair,
  type YAMLMap,
  type YAMLSeq,
} from 'yaml'

import { CLIENT_SECTIONS, CLIENTS, namedItems, plainKey, seqOf } from './config'
import { rerouted, ruleTexts, ruleType, splitRule, type Path } from './rules'
import { takeFrom } from './yaml/comments'
import { root, type Doc } from './yaml/doc'
import { keyOf, setScalar, setValue, str } from './yaml/values'

// A config names its outbounds in many places: as members of groups, in rules,
// as dialers and beside DNS servers, and wherever clients have
// settings for one in their sections. This is all there is to know about
// them, so names are found, changed and taken out in the same places. The
// server checks the same ones: references.yaml has every one, for the tests
// of both.

/** The sections of a profile that entries are in, unlike blocks that only hold anchors. */
export const SECTIONS: ReadonlySet<string> = new Set([
  'proxies',
  'proxy-providers',
  'proxy-groups',
  'rule-providers',
  'rules',
  'dns',
])

/** What a part of a config is in, from the top: each list or mapping, with the item of it. */
type Trail = [YAMLMap | YAMLSeq, unknown][]

/** Takes something out, and what that leaves empty. */
function takeOut(trail: Trail) {
  for (const [from, item] of trail.toReversed())
    if (!takeFrom(from, (other: unknown) => other === item)) return
}

/** A value of a config, and where it is. */
interface Value {
  node: Scalar
  path: Path
  trail: Trail
  /** The keys down to it, from the top of the config it belongs to, which may be that of a client. */
  keys: string[]
  /** The client whose config it belongs to; '' for the profile's own. */
  client: string
  /**
   * It is in a block that only holds anchors, as in `x-base: &base {…}`. An
   * edit to every entry that names something goes for what they share too,
   * so they go on sharing it.
   */
  shared: boolean
  /** It is anchored, alone or in a list, and may be used as anything. */
  anchored: boolean
}

/** Every value of a config. */
function valuesOf(doc: Doc): Value[] {
  const out: Value[] = []
  const walk = (node: unknown, at: Omit<Value, 'node'>) => {
    const { path, trail, keys, client, shared } = at
    if (isScalar(node)) {
      out.push({ ...at, node, anchored: at.anchored || Boolean(node.anchor) })
    } else if (isSeq(node)) {
      const anchored = Boolean(node.anchor)
      node.items.forEach((item, i) =>
        walk(item, { ...at, path: [...path, i], trail: [...trail, [node, item]], anchored }),
      )
    } else if (isMap(node)) {
      const top = path.length === 0
      const entry = shared || (path[0] === 'proxy-groups' && path.length === 2)
      for (const pair of node.items) {
        const key = keyOf(pair.key)
        const section = (top || entry) && CLIENT_SECTIONS.includes(key)
        walk(pair.value, {
          path: [...path, key],
          trail: [...trail, [node, pair]],
          keys: section ? [] : [...keys, plainKey(key)],
          client: section ? key : client,
          shared: top ? !section && !SECTIONS.has(key) : shared,
          anchored: false,
        })
      }
    }
  }
  walk(doc.contents, {
    path: [],
    trail: [],
    keys: [],
    client: '',
    shared: false,
    anchored: false,
  })
  return out
}

// ---------------------------------------------------------------------------
// Values that name an outbound

/** The outbound a value names. */
interface Naming {
  name: string
  /** The value with another one in its place. */
  naming: (to: string) => string
  /** Of a value that has more in it than the name: what is wrong with a name that would not fit. */
  part?: string
  /** It is about that very one, and no other does as well. */
  itself?: boolean
}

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

/**
 * The DNS server of a network, which is asked through the node that is in it:
 * "ts://name". Mihomo reads the name as the host of an address.
 */
const OF_NETWORK = /^(\s*(?:ts|tailscale|et|easytier):\/\/)([^\s/?#@:%\\^`{|}]+)((?:[/?#].*)?)$/is

/** The node whose network a DNS server is of; '' for one of none. */
export const serverNode = (server: string): string => OF_NETWORK.exec(server)?.[2] ?? ''

/** A DNS server that has an outbound, dialed through another one, or directly for ''. */
export function withOutbound(server: string, to: string): string {
  const from = serverOutbound(server)
  const at = server.indexOf('#')
  const parts = server.slice(at + 1).split('&')
  const kept = parts.map((p) => (p === from ? to : p)).filter(Boolean)
  return server.slice(0, at) + (kept.length > 0 ? `#${kept.join('&')}` : '')
}

const inName = (text: string): Naming => ({ name: text, naming: (to) => to })

const inServer = (text: string): Naming[] => {
  const [, scheme = '', node, more = ''] = OF_NETWORK.exec(text) ?? []
  if (node) {
    return [
      {
        name: node,
        naming: (to) => scheme + to + more,
        part: 'DNS 服务器的地址里有它，名称不能包含空格和 / ? # @ : % 等符号',
        itself: true,
      },
    ]
  }
  if (!text.includes('#')) return []
  return [
    {
      name: serverOutbound(text),
      naming: (to) => withOutbound(text, to),
      part: 'DNS 服务器以它为出口，名称不能包含 & 和 =',
    },
  ]
}

const inRule = (text: string): Naming => {
  const { type, outbound } = splitRule(text)
  // Mihomo's rule for a list of others names that list.
  return {
    name: type === 'SUB-RULE' ? '' : outbound,
    naming: (to) => rerouted(text, to),
    part: '规则以它为出口，名称不能包含英文逗号',
  }
}

/** A tunnel of Mihomo in one line: "tcp/udp,127.0.0.1:6553,1.1.1.1:53,name". */
const inTunnel = (text: string): Naming => {
  const parts = text.split(',')
  return {
    name: parts.length === 4 ? parts[3]!.trim() : '',
    naming: (to) => [...parts.slice(0, 3), to].join(','),
    part: 'tunnels 以它为出口，名称不能包含英文逗号',
  }
}

/** What a line of dae has in front of an outbound, "pname(sshd) && l4proto(tcp) -> must_", and behind. */
const AIMED = /^((?:'[^']*'|"[^"]*"|[^'"#])*?->)?([\t\n\f\r ]*)(must_)?(.*)$/s

/**
 * A line of dae with the outbound at its end, or that by itself:
 * "pname(sshd) -> must_name(mark: 1) # note". Names of the profile can have in
 * them what ends one for dae, so those are looked for first. The server's Aim.
 */
const inLine = (text: string, known: ReadonlySet<string>): Naming => {
  const [, arrow = '', blank = '', must = '', behind = ''] = AIMED.exec(text) ?? []
  const cut = (end: number) => behind.slice(0, end).replace(/[\t\n\r ]+$/, '')
  const naming = (sign: string, name: string): Naming => ({
    name,
    naming: (to) => arrow + blank + sign + to + text.slice((arrow + blank + sign + name).length),
    part: 'dae 的规则以它为出口，名称不能是 rules 或 must_rules',
  })
  const first = behind.search(/[(#]/)
  const plain = cut(first < 0 ? behind.length : first)
  // Has dae go by its rules, and is no outbound.
  if (must + plain === 'must_rules') return naming(must, '')
  let end = behind.length
  while (end > 0) {
    const name = cut(end)
    if (must && known.has(must + name)) return naming('', must + name)
    if (known.has(name)) return naming(must, name)
    end = Math.max(behind.lastIndexOf('(', end - 1), behind.lastIndexOf('#', end - 1))
  }
  return naming(must, plain)
}

const OUTBOUNDS = ['proxy-groups', 'proxies'] as const

/** Settings of a profile that hold the name of an outbound, and of clients. */
const NAMES = /^(proxies|default-selected|empty-fallback|dialer-proxy)$/
/** Sections whose entries say what to download them through. */
const PROVIDERS = /^(proxy|rule)-providers$/
/** Settings with keys of their own for what someone names: hosts, users of a listener, headers. */
const NAMED = /^(hosts|predefined|users|headers?)$/
const CLIENT_NAMES =
  /^(proxy|proxies|outbounds?|final|default|(.+-)?detour|dialer-proxy|empty-fallback|default-selected)$/
/** Those of sing-box for the network that a node joins, which no other one does as well. */
const NETWORKS = /^(endpoint|verify-client-endpoint|preferred-by)$/

/** What a value names: one outbound at most, unless only its use would tell. known are those there are. */
function namings(
  { node, keys, client, shared, anchored }: Value,
  known: ReadonlySet<string>,
): Naming[] {
  const text = str(node)
  const [section] = keys
  const key = keys.at(-1) ?? ''
  if (shared && !client) {
    const network = NETWORKS.test(key)
    const named = anchored || network || CLIENT_NAMES.test(key)
    const out: Naming[] = named ? [{ ...inName(text), itself: network }] : []
    out.push(...inServer(text))
    if (ruleType(splitRule(text).type)) out.push(inRule(text))
    return out
  }
  if (client === 'dae') {
    const aims = section === 'routing' && keys.length === 2 && /^(rules|fallback)$/.test(key)
    return aims ? [inLine(text, known)] : []
  }
  if (section === 'sub-rules' || (section === 'rules' && /^rules?$/.test(key)))
    return [inRule(text)]
  if (key === 'tunnels') return [inTunnel(text)]
  if (section === 'dns' && client !== 'sing-box') return inServer(text)
  // Of DNS, these are servers, and inbounds hand over to one another.
  if (section === 'inbounds' || (section === 'dns' && /^(final|preferred-by)$/.test(key))) return []
  if (client && keys.slice(0, -1).some((key) => NAMED.test(key))) return []
  if (client && NETWORKS.test(key)) return [{ ...inName(text), itself: true }]
  const download = PROVIDERS.test(section ?? '') && key === 'proxy'
  return download || (client ? CLIENT_NAMES : NAMES).test(key) ? [inName(text)] : []
}

type Use = Value & Naming

/** Whether a config has an outbound itself, not from a provider. */
const has = (doc: Doc, name: string) =>
  OUTBOUNDS.some((key) => namedItems(doc, key).some((n) => n.name === name))

/** Every place that names an outbound, or that one. */
function usesOf(doc: Doc, name?: string): Use[] {
  const known = new Set(OUTBOUNDS.flatMap((key) => namedItems(doc, key).map((n) => n.name)))
  if (name !== undefined) known.add(name)
  return valuesOf(doc).flatMap((value) =>
    namings(value, known)
      .filter((n) => n.name !== '' && (name === undefined || n.name === name))
      .map((naming) => ({ ...value, ...naming })),
  )
}

/**
 * Why some place that names an outbound cannot name one called `to` instead,
 * or null: a rule and a DNS server have signs that part the name from what is
 * beside it.
 */
export const misfit = (doc: Doc, name: string, to: string): string | null =>
  usesOf(doc, name).find(
    (use) =>
      !namings({ ...use, node: new Scalar(use.naming(to)) }, new Set([to])).some(
        (n) => n.name === to,
      ),
  )?.part ?? null

/** Every outbound a config names. */
export const outboundsInUse = (doc: Doc): Set<string> =>
  new Set(usesOf(doc).flatMap(({ name, shared }) => (shared ? [] : [name])))

// ---------------------------------------------------------------------------
// Saying where

export interface Reference {
  /** Where, in words: "规则 #12", "策略组「节点选择」的成员" … */
  where: string
  path: Path
  node: Scalar
  /** The text of the rule, if it is one. */
  rule?: string
  /** The group it is in, if it is in one. */
  group?: string
}

const IN_GROUP: Record<string, string> = {
  proxies: '成员',
  'default-selected': '默认成员',
  'empty-fallback': '备用出口',
}

/** Places that send traffic to, or dial through, an outbound. */
export function referencesTo(doc: Doc, name: string): Reference[] {
  const numbers = new Map(ruleTexts(seqOf(doc, 'rules')?.items ?? []).map((n, i) => [n, i + 1]))
  const nameAt = (path: Path) => str(doc.getIn([...path, 'name']))
  const keysOf = (path: Path) => path.filter((key) => typeof key === 'string').join('.')

  return usesOf(doc, name).flatMap(({ path, node, shared }): Reference[] => {
    if (shared) return []
    const [section, at, key = ''] = path
    const text = str(node)
    const here = { path, node }
    switch (section) {
      case 'proxy-groups': {
        const group = nameAt(path.slice(0, 2))
        const what = IN_GROUP[key] ?? ` ${key} 部分的 ${keysOf(path.slice(3))}`
        return [{ ...here, where: `策略组「${group}」的${what}`, group }]
      }
      case 'proxies':
        return [{ ...here, where: `节点「${nameAt(path.slice(0, 2))}」的前置代理` }]
      case 'proxy-providers':
      case 'rule-providers': {
        const of = key === 'payload' ? `中节点「${nameAt(path.slice(0, 4))}」` : ''
        return [{ ...here, where: `「${at}」${of}的${key === 'proxy' ? '下载出口' : '前置代理'}` }]
      }
      case 'rules':
        return [{ ...here, where: `规则 #${numbers.get(node)}`, rule: text }]
      case 'dns':
        return [{ ...here, where: `DNS 服务器「${text.replace(/#.*/s, '')}」` }]
      default:
        return [{ ...here, where: `${section} 部分的 ${keysOf(path.slice(1))}` }]
    }
  })
}

// ---------------------------------------------------------------------------
// Editing

/**
 * Where sections of clients change an outbound: under its name, or in an entry
 * of a list. Groups of dae go by names alone, also those of its own.
 */
function changesOf(doc: Doc, name: string) {
  const top = root(doc)
  const lists = CLIENTS.flatMap(({ id, lists, by }) => {
    const section = top.items.find((p) => keyOf(p.key) === id)
    const own = isMap(section?.value) ? section.value : undefined
    return (own?.items ?? []).flatMap((list) =>
      (lists.includes(plainKey(list.key)) || (id === 'dae' && plainKey(list.key) === 'group')) &&
      isCollection(list.value)
        ? [
            {
              id,
              by,
              value: list.value,
              trail: [
                [top, section],
                [own, list],
              ] as Trail,
            },
          ]
        : [],
    )
  })
  return lists.flatMap(({ id, by, value, trail }) => {
    return (value.items as (Pair | YAMLMap)[]).flatMap((item) => {
      const node = isPair(item) ? item.key : isMap(item) ? item.get(by, true) : undefined
      if (!isScalar(node) || str(node) !== name) return []
      // One with a type is an outbound of the client's own.
      const own = id === 'dae' ? !has(doc, name) : isMap(item) && item.has('type')
      return [{ node, own, list: value, trail: [...trail, [value, item]] as Trail }]
    })
  })
}

const rename = ({ node, naming }: Use, to: string) => setScalar(node, naming(to))

/** Renames a group or proxy and every reference to it. */
export function renameOutbound(doc: Doc, from: string, to: string) {
  if (from === to) return
  for (const use of usesOf(doc, from)) rename(use, to)
  const changes = changesOf(doc, from)
  // What was changed of the new name was for nothing until now, and a mapping
  // cannot have it twice.
  for (const { own, list, trail } of changesOf(doc, to))
    if (!own || (isMap(list) && changes.some((c) => c.list === list))) takeOut(trail)
  for (const { node } of changes) setScalar(node, to)
  for (const key of OUTBOUNDS) {
    for (const { name, node } of namedItems(doc, key))
      if (name === from) setValue(doc, node, 'name', to)
  }
}

/** Whether a group has it as a member, or for one; what groups share included. */
const isInGroup = ({ path, keys, shared, part }: Use) =>
  path[0] === 'proxy-groups' || (shared && !part && keys.at(-1) !== 'dialer-proxy')

/**
 * Lets go of an outbound that is about to go: groups do without it, and what
 * else names it uses another one, if there is one to use.
 */
export function replaceOutbound(doc: Doc, from: string, to: string) {
  for (const use of usesOf(doc, from)) {
    if (isInGroup(use)) takeOut(use.trail)
    else if (to && !use.itself) rename(use, to)
  }
  for (const { own, trail } of changesOf(doc, from)) if (!own) takeOut(trail)
}

/** Takes a provider out of every group's `use`. */
export function removeProviderUse(doc: Doc, name: string) {
  for (const { node, trail, keys, client, shared, anchored } of valuesOf(doc)) {
    if (client || str(node) !== name) continue
    if (keys.at(-1) === 'use' || (shared && anchored)) takeOut(trail)
  }
}
