import { isMap, isSeq, Scalar, type YAMLMap, type YAMLSeq } from 'yaml'

import { unanchored } from '@/lib/anchors'
import { removeMember, retargetRules } from '@/lib/refs'
import type { Inspection } from '@/lib/types'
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
  settleFirst,
  str,
  strList,
  type Doc,
  type Named,
} from '@/lib/yaml'
import { change } from '@/store/editor'

import type { MemberSpec } from './members'

export const GROUP_TYPES = ['select', 'url-test', 'fallback', 'load-balance'] as const
export type GroupType = (typeof GROUP_TYPES)[number]

export const TYPE_INFO: Record<GroupType, { label: string; hint: string }> = {
  select: { label: '手动选择', hint: '在客户端手动选择成员。' },
  'url-test': { label: '自动测速', hint: '定期测速，自动选择延迟最低的成员。' },
  fallback: { label: '故障转移', hint: '按优先级选择首个可用成员。' },
  'load-balance': { label: '负载均衡', hint: '在可用成员之间分配连接。' },
}

export function isGroupType(t: string): t is GroupType {
  return (GROUP_TYPES as readonly string[]).includes(t)
}

export const STRATEGIES = [
  { value: 'consistent-hashing', label: '一致性哈希', hint: '按目标地址固定分配成员（默认）' },
  { value: 'round-robin', label: '轮询', hint: '按顺序轮流分配连接' },
  {
    value: 'sticky-sessions',
    label: '会话保持',
    hint: '同一设备访问同一目标时固定使用同一成员',
  },
]

export interface GroupView extends MemberSpec {
  index: number
  name: string
  type: string
  /** The member used until another one is chosen; '' for the first. */
  defaultSelected: string
  url: string
  interval: number | null
  tolerance: number | null
  strategy: string
  /** Not shown by the panels of Mihomo. */
  hidden: boolean
  node: YAMLMap
}

export function readGroup(g: Named): GroupView {
  const n = g.node
  const all = bool(n.get('include-all'))
  const mihomo = n.get('mihomo', true)
  return {
    index: g.index,
    name: g.name,
    type: str(n.get('type')),
    proxies: strList(n.get('proxies', true)),
    use: strList(n.get('use', true)),
    allProxies: all || bool(n.get('include-all-proxies')),
    allProviders: all || bool(n.get('include-all-providers')),
    filter: str(n.get('filter')),
    excludeFilter: str(n.get('exclude-filter')),
    excludeType: str(n.get('exclude-type')),
    emptyFallback: str(n.get('empty-fallback')),
    defaultSelected: str(n.get('default-selected')),
    url: str(n.get('url')),
    interval: num(n.get('interval', true)),
    tolerance: num(n.get('tolerance', true)),
    strategy: str(n.get('strategy')),
    hidden: isMap(mihomo) && bool(mihomo.get('hidden', true)),
    node: n,
  }
}

export function readGroups(doc: Doc): GroupView[] {
  return namedItems(doc, 'proxy-groups').map(readGroup)
}

/**
 * Why a name cannot be used for a group, or null. `nodes` are the names
 * devices get the library's nodes under: a group named like one would take
 * its name, and what names it.
 */
export function nameProblem(
  doc: Doc,
  name: string,
  current: string | null,
  nodes: readonly string[] = [],
): string | null {
  const n = name.trim()
  if (!n) return '请填写名称'
  if (n === current) return null
  if (n.includes(',')) return '名称不能包含英文逗号'
  if ((BUILTINS as readonly string[]).includes(n.toUpperCase())) return `${n} 为内置出口保留名称`
  if (namedItems(doc, 'proxy-groups').some((g) => g.name === n)) return '已有同名的策略组'
  if (namedItems(doc, 'proxies').some((p) => p.name === n) || nodes.includes(n))
    return '已有同名的节点'
  return null
}

// ---------------------------------------------------------------------------
// Editing

type GroupRef = Pick<GroupView, 'index' | 'name'>

/** The group at its index, or the first one with its name when the list moved. */
function findGroup(doc: Doc, { index, name }: GroupRef): Named | null {
  const items = namedItems(doc, 'proxy-groups')
  return (
    items.find((g) => g.index === index && g.name === name) ??
    items.find((g) => g.name === name) ??
    null
  )
}

/** Edits one group as one undo step. */
export const editGroup = (
  group: GroupRef,
  label: string,
  fn: (doc: Doc, node: YAMLMap) => void,
): boolean =>
  change(label, (doc) => {
    const found = findGroup(doc, group)
    if (found) fn(doc, found.node)
  })

/** Sets a flag, which is off when it is not there. */
export function setFlag(doc: Doc, node: YAMLMap, key: string, on: boolean) {
  setValue(doc, node, key, on || undefined)
}

/** The lists of a group that name what it takes its members from. */
type ListKey = 'proxies' | 'use'

/** The list under key, if it is one. */
export function listAt(node: YAMLMap, key: ListKey): YAMLSeq | null {
  const v = node.get(key, true)
  return isSeq(v) ? v : null
}

/** Where new keys go, so a created list sits near the top as people write it. */
const KEY_ORDER = ['name', 'type', 'proxies', 'use']

/** Appends a name to a list, creating the list in the style of the other one, or of the group. */
export function addToList(doc: Doc, node: YAMLMap, key: ListKey, name: string) {
  const seq = listAt(node, key)
  if (seq) {
    seq.items.push(new Scalar(name))
    return
  }
  const { flow } = listAt(node, key === 'use' ? 'proxies' : 'use') ?? node
  node.set(key, doc.createNode([name], { flow: Boolean(flow) }))
  const before = KEY_ORDER.slice(0, KEY_ORDER.indexOf(key))
  const from = node.items.findIndex((p) => keyOf(p.key) === key)
  const to = node.items.findLastIndex((p) => before.includes(keyOf(p.key))) + 1
  if (to < from) move(node.items, from, to)
}

/** Removes the entry at position i, and the key when the list becomes empty. */
export function removeFromList(node: YAMLMap, key: ListKey, i: number) {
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
    // Nodes of `proxies` itself only come from pasted configs.
    if (which === 'proxies' || namedItems(doc, 'proxies').length > 0) {
      setFlag(
        doc,
        node,
        which === 'proxies' ? 'include-all-providers' : 'include-all-proxies',
        true,
      )
    }
  }
  setFlag(doc, node, `include-all-${which}`, on)
}

/** Deletes a group: rules move to another outbound, member lists drop it. */
export function deleteGroup(doc: Doc, group: GroupRef, retarget: string) {
  const found = findGroup(doc, group)
  if (!found) return
  if (retarget) retargetRules(doc, group.name, retarget)
  removeMember(doc, group.name)
  const { items } = seqOf(doc, 'proxy-groups')!
  const [gone] = items.splice(found.index, 1)
  settleFirst(items, gone)
}

/** Puts a copy of a group behind it, with its comments and formatting. */
export function duplicateGroup(doc: Doc, group: GroupRef, name: string) {
  const found = findGroup(doc, group)
  if (!found) return
  const copy = unanchored(found.node)
  setValue(doc, copy, 'name', name)
  copy.commentBefore = null
  copy.spaceBefore = false
  seqOf(doc, 'proxy-groups')!.items.splice(found.index + 1, 0, copy)
}

/** Whether a group got no members, and its empty-fallback instead. */
export function onlyFallback(group: GroupView, members: string[]): boolean {
  return (
    members.length === 0 ||
    (members.length === 1 &&
      members[0] === (group.emptyFallback || 'COMPATIBLE') &&
      !group.proxies.includes(members[0]))
  )
}

/** How many members a group has, not counting what stands in for none. */
export const memberCount = (group: GroupView, members: string[]): number =>
  onlyFallback(group, members) ? 0 : members.length

/**
 * The providers whose nodes a group waits for: those being downloaded, and
 * those that stay unseen here. Names missing from proxy-providers are left
 * out: they are errors, reported as such elsewhere.
 */
export function waitingFor(
  doc: Doc,
  pending: string[] = [],
  states: Inspection['providers'] = {},
): { downloading?: string[]; unseen?: string[] } {
  const there = new Set(keyedItems(doc, 'proxy-providers').map((p) => p.name))
  return Object.groupBy(
    pending.filter((name) => there.has(name)),
    (name) => ((states[name]?.status ?? 'pending') === 'pending' ? 'downloading' : 'unseen'),
  )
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
  return message.slice(prefix.length).replace(/^\s*(?:的\s*)?/, '') || message
}

/** What a member name refers to. */
export type MemberKind = 'group' | 'proxy' | 'builtin' | 'provider' | 'self' | 'missing'

/** What member names refer to; `nodes` are the names devices get the library's nodes under. */
export function memberKinds(
  doc: Doc,
  nodes: Iterable<string> = [],
): (name: string, self: string) => MemberKind {
  const groups = new Set(namedItems(doc, 'proxy-groups').map((g) => g.name))
  const proxies = new Set([...namedItems(doc, 'proxies').map((p) => p.name), ...nodes])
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
