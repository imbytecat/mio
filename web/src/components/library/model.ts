import { isMap, isSeq, type YAMLMap } from 'yaml'

import { addToList, readGroups, type GroupView } from '@/components/groups/model'
import { addAbove } from '@/lib/comments'
import { isHTTP } from '@/lib/library'
import { removeProviderUse } from '@/lib/refs'
import type { FlagMode, Rename, Settable, Source, SourceKind, SourceSpec } from '@/lib/types'
import {
  edit,
  ensureMap,
  findKeyed,
  keyedItems,
  mapOf,
  parseDoc,
  root,
  setValue,
  str,
  textOf,
  uniqueName,
  type Doc,
} from '@/lib/yaml'

import { blankNode, checkNode, summarize, type NodeSummary } from './node'
import { formatHeaders, nameFromURL, parseHeaders, validProxy } from './subscription'

// ---------------------------------------------------------------------------
// Addresses: a profile uses a source of the library through a proxy-provider
// whose url is mio://sources/<id>.

const SCHEME = 'mio://sources/'

export const refOf = (id: string) => SCHEME + id

/**
 * The address of a provider still waiting for a source: shared profiles
 * leave one for every source, which the receiver picks from their library.
 */
export const SLOT = SCHEME

/** The source a provider url refers to, or null. */
export function idOf(url: string): string | null {
  if (!url.startsWith(SCHEME)) return null
  const id = url.slice(SCHEME.length)
  return id && !/[/?#]/.test(id) ? id : null
}

/** Points a provider, a slot or one whose source is gone, at a source of the library. */
export function assignSource(d: Doc, name: string, id: string) {
  const node = findKeyed(d, 'proxy-providers', name)?.node
  if (!node) return
  setValue(d, node, 'type', 'http')
  setValue(d, node, 'url', refOf(id))
}

/**
 * A profile's proxy-provider. Profiles take their nodes from the library, so
 * one is a source of it, a slot a shared profile left for one, or written
 * into the config by an import, waiting to move into the library.
 */
export interface Provider {
  name: string
  /** The source it uses; '' for a slot, null when written into the config. */
  id: string | null
  /** What its nodes connect through: dialer-proxy. */
  dialer: string
  node: YAMLMap
}

export function providersOf(doc: Doc): Provider[] {
  return keyedItems(doc, 'proxy-providers').map(({ name, node }) => {
    const url = str(node.get('url'))
    const id = str(node.get('type')) === 'http' ? (url === SLOT ? '' : idOf(url)) : null
    return { name, id, dialer: str(node.get('dialer-proxy')), node }
  })
}

/** Whether a provider lists downloaded or hand-written nodes. */
export function kindOf(p: Provider, library: Source[] | undefined): SourceKind {
  return library?.find((s) => s.id === p.id)?.kind ?? 'subscription'
}

/**
 * The groups a source joins when a profile starts using it: those that use
 * every source the profile has, as a list of their own. Groups with
 * include-all take it by themselves; when none does and the profile has no
 * source yet, the first select group gets it, so its nodes reach devices.
 * Lists of some sources only are left alone.
 */
export function groupsForNew(groups: GroupView[], providers: string[]): GroupView[] {
  if (providers.length > 0)
    return groups.filter(
      (g) => !g.allProviders && g.use.length > 0 && providers.every((p) => g.use.includes(p)),
    )
  if (groups.some((g) => g.allProviders)) return []
  const first = groups.find((g) => g.type === 'select')
  return first ? [first] : []
}

/** Makes a profile use a source of the library; says under which name and in which groups. */
export function addSource(d: Doc, src: Source): { name: string; joined: string[] } {
  const groups = readGroups(d)
  const providers = keyedItems(d, 'proxy-providers').map((p) => p.name)
  const name = uniqueName(src.name, [...providers, ...groups.map((g) => g.name)])
  ensureMap(d, 'proxy-providers').set(
    name,
    d.createNode({ type: 'http', url: refOf(src.id) }, { flow: true }),
  )
  const joined = groupsForNew(groups, providers)
  for (const g of joined) addToList(d, g.node, 'use', name)
  return { name, joined: joined.map((g) => g.name) }
}

/** Stops a profile using a provider, in its groups too. */
export function dropSource(d: Doc, name: string) {
  removeProviderUse(d, name)
  mapOf(d, 'proxy-providers')?.delete(name)
}

/** Sets what the nodes of a provider connect through; '' for nothing. */
export function setDialer(d: Doc, name: string, dialer: string) {
  const node = findKeyed(d, 'proxy-providers', name)?.node
  if (node) setValue(d, node, 'dialer-proxy', dialer || undefined)
}

// ---------------------------------------------------------------------------
// The nodes of a set, kept by the server as a block YAML list.

/** One node of a set, as the sheet edits it. */
export interface SetNode {
  key: number
  /** Block YAML of the node, below what is written above it in the list. */
  text: string
  summary: NodeSummary
}

let nextKey = 0
const newKey = () => ++nextKey

export function readNodes(text: string): SetNode[] {
  const doc = parseDoc(text)
  const list = doc.contents
  if (!isSeq(list)) return []
  const nodes = list.items.filter((item) => isMap(item))
  // What is written about the whole list stays with the nodes it is next to.
  const above = [doc.commentBefore, list.commentBefore].filter(Boolean).join('\n\n')
  const below = [nodes.at(-1)?.comment, list.comment, doc.comment].filter(Boolean).join('\n')
  if (nodes[0] && above) addAbove(nodes[0], above + '\n')
  if (below) nodes.at(-1)!.comment = below
  return nodes.map((item) => ({
    key: newKey(),
    text: textOf(item, text),
    summary: summarize(item),
  }))
}

/** The nodes as a block YAML list, each written as it was edited. */
export function writeNodes(nodes: { text: string }[]): string {
  return nodes
    .map(({ text }) => {
      const lines = text.trimEnd().split('\n')
      const first = lines.findIndex((line) => !/^\s*(#|$)/.test(line))
      const item = lines.slice(first).map((line, i) => (i === 0 ? '- ' : line && '  ') + line)
      return [...lines.slice(0, first), ...item, ''].join('\n')
    })
    .join('')
}

/** Nodes recognised in pasted text, named so they do not clash with `taken`. */
export function nodesFromYAML(
  list: { yaml: string; name: string }[],
  taken: Iterable<string>,
): SetNode[] {
  const names = new Set(taken)
  return list.flatMap((p) => {
    const doc = parseDoc(p.yaml)
    if (doc.errors.length > 0 || !isMap(doc.contents)) return []
    const node = root(doc)
    const name = uniqueName(p.name.trim() || '节点', names)
    names.add(name)
    setValue(doc, node, 'name', name)
    return [{ key: newKey(), text: textOf(node, p.yaml), summary: summarize(node) }]
  })
}

/** The nodes renamed where they clash with `taken` or one another, as a set needs. */
export function distinct(nodes: SetNode[], taken: Iterable<string>): SetNode[] {
  const names = new Set(taken)
  return nodes.map((n) => {
    const name = uniqueName(n.summary.name.trim() || '节点', names)
    names.add(name)
    const text = name !== n.summary.name && edit(n.text, (d) => setValue(d, root(d), 'name', name))
    return text ? { ...n, text, summary: { ...n.summary, name } } : n
  })
}

/** What 手动添加 starts from, named apart from the set. */
export const newNodeText = (taken: Iterable<string>): string =>
  blankNode('ss', uniqueName('新节点', taken))

/** A node being written: a new one, or one of the set. */
export interface Draft {
  key: number
  creating: boolean
  text: string
  /** The text it opened with: an unchanged draft is no change. */
  original: string
  /** Saving it was tried, so what is wrong shows. */
  touched: boolean
}

export const newDraft = (text: string): Draft => ({
  key: newKey(),
  creating: true,
  text,
  original: text,
  touched: false,
})

export const draftOf = ({ key, text }: SetNode): Draft => ({
  key,
  creating: false,
  text,
  original: text,
  touched: false,
})

/** A draft as a node of the set, or what keeps it from being one. */
export type DraftCheck = { node: SetNode } | { error: string }

/** What makes a text a YAML document of its own, which a node in a list is not. */
const MARKS = /^\uFEFF?(?:%.*\n|(?:---|\.\.\.)(?:[ \t]*(?:\n|$)|[ \t]+))?/gm

/** Checks a draft against the rest of the set. A node without a name goes by its server. */
export function checkDraft(draft: Draft, nodes: SetNode[]): DraftCheck {
  const check = checkNode(draft.text)
  if ('error' in check) return check
  const { node, name } = check
  if (nodes.some((n) => n.key !== draft.key && n.summary.name.trim() === name))
    return { error: `当前分组已存在同名节点「${name}」` }
  const plain = draft.text.replace(MARKS, '')
  const text = str(node.get('name')).trim()
    ? plain
    : (edit(plain, (d) => setValue(d, root(d), 'name', name)) ?? plain)
  return { node: { key: draft.key, text, summary: { ...summarize(node), name } } }
}

export const changed = (draft: Draft | null): draft is Draft =>
  draft !== null && draft.text !== draft.original

/**
 * The nodes with a changed draft in them, as saving takes them: what is
 * typed counts without 完成 first. A draft with mistakes leaves them as
 * they are.
 */
export function withDraft(
  nodes: SetNode[],
  draft: Draft | null,
  check: DraftCheck | null,
): SetNode[] {
  if (!changed(draft) || !check || 'error' in check) return nodes
  if (draft.creating) return [...nodes, check.node]
  return nodes.map((n) => (n.key === draft.key ? check.node : n))
}

// ---------------------------------------------------------------------------
// The library part of the sheet: shared by every profile using the source.

/** The settings a source can force on all its nodes, in the order shown. */
export const SETTABLE: { key: Settable; label: string; hint: string }[] = [
  { key: 'udp', label: 'UDP', hint: '启用 UDP 转发，适用于游戏和语音通话。' },
  { key: 'tfo', label: 'TCP Fast Open', hint: '在握手阶段发送数据，需节点和系统支持。' },
  { key: 'mptcp', label: 'Multipath TCP', hint: '通过多条网络路径传输数据，需节点支持。' },
  {
    key: 'skip-cert-verify',
    label: '跳过证书验证',
    hint: '关闭证书验证会降低连接安全性。',
  },
]

/** How often Mio downloads a subscription; '' is the default, hourly. */
export const INTERVALS = [
  { value: '', label: '每小时' },
  { value: '21600', label: '每 6 小时' },
  { value: '43200', label: '每 12 小时' },
  { value: '86400', label: '每天' },
]

export interface SourceForm {
  name: string
  kind: SourceKind
  url: string
  /** Seconds; '' for the default. */
  interval: string
  /** "Name: value" lines. */
  headers: string
  proxy: string
  nodes: SetNode[]
  filter: string
  excludeFilter: string
  excludeType: string
  renames: Rename[]
  /** '' leaves flags as they are. */
  flag: FlagMode | ''
  prefix: string
  suffix: string
  /** undefined keeps what each node has. */
  set: Partial<Record<Settable, boolean | undefined>>
}

export function formOf(src: SourceSpec): SourceForm {
  return {
    name: src.name,
    kind: src.kind,
    url: src.url ?? '',
    interval: src.interval && src.interval !== 3600 ? String(src.interval) : '',
    headers: formatHeaders(src.header),
    proxy: src.proxy ?? '',
    nodes: readNodes(src.nodes ?? ''),
    filter: src.filter ?? '',
    excludeFilter: src.excludeFilter ?? '',
    excludeType: src.excludeType ?? '',
    renames: src.rename ?? [],
    flag: src.flag ?? '',
    prefix: src.prefix ?? '',
    suffix: src.suffix ?? '',
    set: src.set ?? {},
  }
}

/** What adding a source starts from, named apart from the library. */
export function newForm(kind: SourceKind, taken: Iterable<string>, url = ''): SourceForm {
  const name = kind === 'subscription' ? nameFromURL(url) : '自建节点'
  return formOf({ kind, name: name && uniqueName(name, taken), url })
}

/** The spec the server stores for a form, without empty fields. */
export function specOf(f: SourceForm): SourceSpec {
  const spec: SourceSpec = { name: f.name.trim(), kind: f.kind }
  if (f.kind === 'subscription') {
    spec.url = f.url.trim()
    const parsed = parseHeaders(f.headers)
    if ('headers' in parsed && Object.keys(parsed.headers).length > 0) spec.header = parsed.headers
    const proxy = f.proxy.trim()
    if (proxy) spec.proxy = proxy
    if (f.interval) spec.interval = Number(f.interval)
  } else {
    spec.nodes = writeNodes(f.nodes)
  }
  const filter = f.filter.trim()
  const excludeFilter = f.excludeFilter.trim()
  const excludeType = f.excludeType.trim()
  if (filter) spec.filter = filter
  if (excludeFilter) spec.excludeFilter = excludeFilter
  if (excludeType) spec.excludeType = excludeType
  const rename = f.renames.filter((r) => r.pattern)
  if (rename.length > 0) spec.rename = rename
  if (f.flag) spec.flag = f.flag
  if (f.prefix) spec.prefix = f.prefix
  if (f.suffix) spec.suffix = f.suffix
  const set = Object.fromEntries(Object.entries(f.set).filter(([, v]) => v !== undefined))
  if (Object.keys(set).length > 0) spec.set = set
  return spec
}

/** Whether some rule says what to put in, but not where. */
export const incomplete = (renames: Rename[]): boolean =>
  renames.some((r) => !r.pattern && r.target)

export type Errors = Partial<
  Record<'name' | 'url' | 'proxy' | 'nodes' | 'headers' | 'renames', string>
>

/** Problems of a form; `library` names the other sources. */
export function validateForm(f: SourceForm, library: string[]): Errors {
  const e: Errors = {}
  const name = f.name.trim()
  if (!name) e.name = '请填写名称'
  else if (Array.from(name).length > 64) e.name = '名称不能超过 64 个字符'
  else if (library.includes(name)) e.name = '节点库中已存在同名来源'
  if (f.kind === 'subscription' && !isHTTP(f.url)) e.url = '请输入有效的 HTTP 或 HTTPS 订阅链接'
  if (f.kind === 'subscription' && f.proxy.trim() && !validProxy(f.proxy))
    e.proxy = '代理地址格式应为 http://主机:端口 或 socks5://主机:端口'
  if (f.kind === 'nodes' && f.nodes.length === 0) e.nodes = '至少添加一个节点'
  const headers = parseHeaders(f.headers)
  if ('error' in headers) e.headers = headers.error
  if (incomplete(f.renames)) e.renames = '请填写查找表达式'
  return e
}

/** Whether the form changes nodes beyond listing them. */
export function processes(f: SourceForm): boolean {
  return Boolean(
    f.filter ||
    f.excludeFilter ||
    f.excludeType ||
    f.renames.some((r) => r.pattern) ||
    f.flag ||
    f.prefix ||
    f.suffix ||
    Object.values(f.set).some((v) => v !== undefined),
  )
}

/** Whether a subscription downloads in a way of its own. */
export function customDownload(f: SourceForm): boolean {
  return Boolean(f.headers.trim() || f.proxy.trim())
}
