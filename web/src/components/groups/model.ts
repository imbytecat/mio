import { toast } from 'sonner'
import { isSeq, Scalar, type YAMLMap, type YAMLSeq } from 'yaml'

import { removeMember, retargetRules } from '@/lib/refs'
import {
  BUILTINS,
  bool,
  keyedItems,
  keyOf,
  move,
  namedItems,
  num,
  seqOf,
  setValue,
  str,
  strList,
  type Doc,
  type Named,
} from '@/lib/yaml'
import { apply } from '@/store/editor'

import type { MemberSpec } from './members'

export const GROUP_TYPES = ['select', 'url-test', 'fallback', 'load-balance'] as const
export type GroupType = (typeof GROUP_TYPES)[number]

export const TYPE_INFO: Record<GroupType, { label: string; hint: string }> = {
  select: { label: '手动选择', hint: '在客户端里手动挑一个成员来用。' },
  'url-test': { label: '自动测速', hint: '定时测延迟，自动用最快的成员。' },
  fallback: { label: '故障转移', hint: '按顺序用第一个能连通的成员，前面的不可用时才换下一个。' },
  'load-balance': { label: '负载均衡', hint: '把连接分散到所有可用的成员上。' },
}

export function isGroupType(t: string): t is GroupType {
  return (GROUP_TYPES as readonly string[]).includes(t)
}

export const STRATEGIES = [
  { value: 'consistent-hashing', label: '按目标固定', hint: '同一个网站总走同一个成员（默认）' },
  { value: 'round-robin', label: '轮流使用', hint: '每个连接换下一个成员' },
  {
    value: 'sticky-sessions',
    label: '按来源和目标固定',
    hint: '同一设备访问同一网站时走同一个成员',
  },
]

/** Keys of a group this page edits. Anything else is listed as "其他字段". */
const KNOWN_KEYS = new Set([
  'name',
  'type',
  'proxies',
  'use',
  'include-all',
  'include-all-proxies',
  'include-all-providers',
  'filter',
  'exclude-filter',
  'exclude-type',
  'empty-fallback',
  'url',
  'interval',
  'timeout',
  'lazy',
  'expected-status',
  'max-failed-times',
  'tolerance',
  'strategy',
  'hash-key',
  'default-selected',
  'disable-udp',
  'hidden',
  'icon',
])

/** Group keys Mihomo no longer honours, with what to do instead. */
export const REMOVED_KEYS: Record<string, string> = {
  'routing-mark': 'routing-mark 已不再支持写在策略组上，请设置在节点上',
  'interface-name': 'interface-name 已不再支持写在策略组上，请设置在节点上',
  'dialer-proxy': '策略组不能设置 dialer-proxy，请设置在节点上',
}

export interface GroupView extends MemberSpec {
  index: number
  name: string
  type: string
  url: string
  interval: number | null
  timeout: number | null
  /** Mihomo's default is true. */
  lazy: boolean
  expectedStatus: string
  maxFailedTimes: number | null
  tolerance: number | null
  strategy: string
  hashKey: string
  defaultSelected: string
  disableUdp: boolean
  hidden: boolean
  icon: string
  /** Keys present that Mihomo ignores or rejects on groups. */
  removed: string[]
  /** Other keys this page does not edit. */
  other: string[]
  node: YAMLMap
}

export function readGroup(g: Named): GroupView {
  const n = g.node
  const keys = n.items.map((p) => str(p.key))
  const lazy = n.get('lazy', true)
  return {
    index: g.index,
    name: g.name,
    type: str(n.get('type')),
    proxies: strList(n.get('proxies', true)),
    use: strList(n.get('use', true)),
    includeAll: bool(n.get('include-all', true)),
    includeAllProxies: bool(n.get('include-all-proxies', true)),
    includeAllProviders: bool(n.get('include-all-providers', true)),
    filter: str(n.get('filter')),
    excludeFilter: str(n.get('exclude-filter')),
    excludeType: str(n.get('exclude-type')),
    emptyFallback: str(n.get('empty-fallback')),
    url: str(n.get('url')),
    interval: num(n.get('interval', true)),
    timeout: num(n.get('timeout', true)),
    lazy: lazy === undefined ? true : bool(lazy),
    expectedStatus: str(n.get('expected-status')),
    maxFailedTimes: num(n.get('max-failed-times', true)),
    tolerance: num(n.get('tolerance', true)),
    strategy: str(n.get('strategy')),
    hashKey: str(n.get('hash-key')),
    defaultSelected: str(n.get('default-selected')),
    disableUdp: bool(n.get('disable-udp', true)),
    hidden: bool(n.get('hidden', true)),
    icon: str(n.get('icon')),
    removed: keys.filter((k) => k in REMOVED_KEYS),
    other: keys.filter((k) => !KNOWN_KEYS.has(k) && !(k in REMOVED_KEYS)),
    node: n,
  }
}

export function readGroups(doc: Doc): GroupView[] {
  return namedItems(doc, 'proxy-groups').map(readGroup)
}

/** Why a name cannot be used for a group, or null. */
export function nameProblem(doc: Doc, name: string, current: string | null): string | null {
  const n = name.trim()
  if (!n) return '请填写名称'
  if (n === current) return null
  if (n.includes(',')) return '名称里不能有逗号，规则会读错'
  if ((BUILTINS as readonly string[]).includes(n.toUpperCase())) return `${n} 是内置出口的名字`
  if (namedItems(doc, 'proxy-groups').some((g) => g.name === n)) return '已有同名的策略组'
  if (namedItems(doc, 'proxies').some((p) => p.name === n)) return '已有同名的节点'
  if (keyedItems(doc, 'proxy-providers').some((p) => p.name === n))
    return '与代理集合重名，Mihomo 会报错'
  return null
}

// ---------------------------------------------------------------------------
// Editing

/** The group at index, or the first one with the name when the list moved. */
export function findGroup(doc: Doc, index: number, name: string): Named | null {
  const items = namedItems(doc, 'proxy-groups')
  return (
    items.find((g) => g.index === index && g.name === name) ??
    items.find((g) => g.name === name) ??
    null
  )
}

/** Edits one group as one undo step. */
export function editGroup(
  ref: { index: number; name: string },
  label: string,
  fn: (doc: Doc, node: YAMLMap) => void,
): boolean {
  const ok = apply((doc) => {
    const g = findGroup(doc, ref.index, ref.name)
    if (g) fn(doc, g.node)
  }, label)
  if (!ok) toast.error('YAML 有语法错误，请先在 YAML 页修复')
  return ok
}

/**
 * Sets a flag, leaving it out when it has Mihomo's default value, unless the
 * user wrote it out already.
 */
export function setFlag(doc: Doc, node: YAMLMap, key: string, on: boolean, dflt = false) {
  if (on === dflt) {
    if (dflt && node.has(key)) setValue(doc, node, key, on)
    else node.delete(key)
    return
  }
  setValue(doc, node, key, on)
}

/** The list under key, if it is one. */
export function listAt(node: YAMLMap, key: string): YAMLSeq | null {
  const v = node.get(key, true)
  return isSeq(v) ? v : null
}

/** Where new keys go, so a created list sits near the top as people write it. */
const KEY_ORDER = ['name', 'type', 'proxies', 'use']

/** Appends a name to a list, creating the list in the style of its group. */
export function addToList(doc: Doc, node: YAMLMap, key: string, name: string) {
  const seq = listAt(node, key)
  if (seq) {
    seq.items.push(new Scalar(name))
    return
  }
  setValue(doc, node, key, [name])
  const rank = KEY_ORDER.indexOf(key)
  if (rank < 0) return
  const from = node.items.findIndex((p) => keyOf(p.key) === key)
  let to = 0
  node.items.forEach((p, i) => {
    const r = KEY_ORDER.indexOf(keyOf(p.key))
    if (r >= 0 && r < rank) to = Math.max(to, i + 1)
  })
  if (from > to) move(node.items, from, to)
}

/** Removes the entry at position i, and the key when the list becomes empty. */
export function removeFromList(node: YAMLMap, key: string, i: number) {
  const seq = listAt(node, key)
  if (!seq) return
  seq.items.splice(i, 1)
  if (seq.items.length === 0) node.delete(key)
}

/**
 * Turns one half of include-all on or off. include-all stands for both halves,
 * so it is split up when one of them is turned off.
 */
export function setIncludeAll(
  doc: Doc,
  node: YAMLMap,
  which: 'proxies' | 'providers',
  on: boolean,
) {
  if (bool(node.get('include-all', true))) {
    node.delete('include-all')
    setFlag(doc, node, which === 'proxies' ? 'include-all-providers' : 'include-all-proxies', true)
  }
  setFlag(doc, node, `include-all-${which}`, on)
}

/** Points default-selected at a renamed member; renameOutbound leaves it alone. */
export function renameDefaultSelected(doc: Doc, from: string, to: string) {
  for (const g of namedItems(doc, 'proxy-groups')) {
    if (str(g.node.get('default-selected')) === from) setValue(doc, g.node, 'default-selected', to)
  }
}

/** Deletes a group: rules move to another outbound, member lists drop it. */
export function deleteGroup(doc: Doc, group: { index: number; name: string }, retarget: string) {
  const g = findGroup(doc, group.index, group.name)
  if (!g) return
  if (retarget) retargetRules(doc, group.name, retarget)
  removeMember(doc, group.name)
  // Drop lists left empty; the group's own check then reports it has no members.
  for (const other of namedItems(doc, 'proxy-groups')) {
    const list = other.node.get('proxies', true)
    if (isSeq(list) && list.items.length === 0) other.node.delete('proxies')
  }
  for (const other of namedItems(doc, 'proxy-groups')) {
    if (str(other.node.get('default-selected')) === group.name)
      other.node.delete('default-selected')
  }
  seqOf(doc, 'proxy-groups')?.items.splice(g.index, 1)
}

/** A copy of a group that keeps comments and formatting. */
export function cloneGroup(node: YAMLMap, name: string): YAMLMap {
  const copy = node.clone() as YAMLMap
  const n = copy.get('name', true)
  if (n instanceof Scalar) {
    n.value = name
    n.type = Scalar.PLAIN
  } else {
    copy.set('name', name)
  }
  copy.commentBefore = null
  copy.spaceBefore = false
  return copy
}

/** Whether a group got no members and Mihomo filled in its empty-fallback. */
export function onlyFallback(group: GroupView, members: string[]): boolean {
  return (
    members.length === 0 ||
    (members.length === 1 &&
      members[0] === (group.emptyFallback || 'COMPATIBLE') &&
      !group.proxies.includes(members[0]))
  )
}

/**
 * Pending providers that exist. Names missing from proxy-providers also come
 * back as pending, but they are errors, reported as such elsewhere.
 */
export function realPending(doc: Doc, pending: string[] | undefined): string[] {
  if (!pending?.length) return []
  const names = new Set(keyedItems(doc, 'proxy-providers').map((p) => p.name))
  return pending.filter((p) => names.has(p))
}

/** Every name an outbound or provider already uses. */
export function takenNames(doc: Doc): string[] {
  return [
    ...BUILTINS,
    ...namedItems(doc, 'proxy-groups').map((g) => g.name),
    ...namedItems(doc, 'proxies').map((p) => p.name),
    ...keyedItems(doc, 'proxy-providers').map((p) => p.name),
  ]
}

/** A diagnostic message without the group name the editor already shows. */
export function localMessage(message: string, name: string): string {
  const prefix = `策略组 ${name}`
  if (!name || !message.startsWith(prefix)) return message
  return message.slice(prefix.length).replace(/^\s*(?:的\s*|：)?/, '') || message
}

/** Keys the current type does not read, e.g. tolerance on a fallback group. */
export function inertKeys(group: GroupView): string[] {
  const out: string[] = []
  const has = (k: string) => group.node.has(k)
  if (group.type !== 'url-test' && has('tolerance')) out.push('tolerance')
  if (group.type !== 'load-balance')
    for (const k of ['strategy', 'hash-key']) if (has(k)) out.push(k)
  if (group.type !== 'select' && has('default-selected')) out.push('default-selected')
  return out
}

/** What a member name refers to. */
export type MemberKind = 'group' | 'proxy' | 'builtin' | 'provider' | 'self' | 'missing'

export function memberKinds(doc: Doc): (name: string, self: string) => MemberKind {
  const groups = new Set(namedItems(doc, 'proxy-groups').map((g) => g.name))
  const proxies = new Set(namedItems(doc, 'proxies').map((p) => p.name))
  const providers = new Set(keyedItems(doc, 'proxy-providers').map((p) => p.name))
  const builtins = new Set<string>(BUILTINS)
  return (name, self) => {
    if (name === self) return 'self'
    if (groups.has(name)) return 'group'
    if (builtins.has(name)) return 'builtin'
    if (proxies.has(name)) return 'proxy'
    if (providers.has(name)) return 'provider'
    return 'missing'
  }
}

// ---------------------------------------------------------------------------
// relay

/**
 * Mihomo removed relay groups. A chain A → B → C becomes C dialing through B
 * and B through A, which needs every member after the first to be an entry of
 * proxies without a dialer-proxy of its own.
 */
export function relayProblem(doc: Doc, chain: string[]): string | null {
  if (chain.length < 2) return '成员少于两个，无法组成链路'
  const proxies = new Map(namedItems(doc, 'proxies').map((p) => [p.name, p.node]))
  const kinds = memberKinds(doc)
  if (kinds(chain[0]!, '') === 'missing' || kinds(chain[0]!, '') === 'provider')
    return `${chain[0]} 不存在`
  for (let i = 1; i < chain.length; i++) {
    const node = proxies.get(chain[i]!)
    if (!node) return `${chain[i]} 不是 proxies 里的节点，无法设置前置代理`
    const dialer = str(node.get('dialer-proxy'))
    if (dialer && dialer !== chain[i - 1]) return `${chain[i]} 已有前置代理 ${dialer}`
  }
  return null
}

/** Turns a relay group into a select group whose only member dials through the chain. */
export function convertRelay(doc: Doc, node: YAMLMap, chain: string[]) {
  const proxies = namedItems(doc, 'proxies')
  for (let i = 1; i < chain.length; i++) {
    const p = proxies.find((x) => x.name === chain[i])
    if (p) setValue(doc, p.node, 'dialer-proxy', chain[i - 1])
  }
  setValue(doc, node, 'type', 'select')
  setValue(doc, node, 'proxies', [chain[chain.length - 1]])
}
