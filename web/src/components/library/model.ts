import { isMap, isSeq, parseDocument, type YAMLMap } from 'yaml'

import {
  checkProxyYAML,
  formatHeaders,
  groupInfos,
  itemText,
  nameFromURL,
  NEW_PROXY,
  parseHeaders,
  setUse,
  summarize,
  type GroupInfo,
  type NodeSummary,
} from '@/components/proxies/helpers'
import { removeProviderUse } from '@/lib/refs'
import type { FlagMode, Rename, Settable, Source, SourceKind, SourceSpec } from '@/lib/types'
import {
  ensureMap,
  findKeyed,
  keyedItems,
  mapOf,
  namedItems,
  setValue,
  str,
  uniqueName,
  type Doc,
} from '@/lib/yaml'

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
export function groupsForNew(groups: GroupInfo[], providers: string[]): string[] {
  const lists = groups.filter((g) => !g.allProviders && g.use.length > 0)
  const all = lists.filter((g) => providers.every((p) => g.use.includes(p)))
  if (providers.length > 0) return all.map((g) => g.name)
  if (groups.some((g) => g.allProviders)) return []
  const first = groups.find((g) => g.type === 'select')
  return first ? [first.name] : []
}

/** Makes a profile use a source of the library; says under which name and in which groups. */
export function addSource(d: Doc, src: Source): { name: string; joined: string[] } {
  const groups = groupInfos(d)
  const providers = keyedItems(d, 'proxy-providers').map((p) => p.name)
  const name = uniqueName(src.name, [...providers, ...groups.map((g) => g.name)])
  ensureMap(d, 'proxy-providers').set(
    name,
    d.createNode({ type: 'http', url: refOf(src.id) }, { flow: true }),
  )
  const joined = groupsForNew(groups, providers)
  for (const g of namedItems(d, 'proxy-groups')) {
    if (joined.includes(g.name)) setUse(d, g.node, name, true)
  }
  return { name, joined }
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
  /** Block YAML of the node. */
  text: string
  summary: NodeSummary
}

let nextKey = 0
export const newKey = () => ++nextKey

export const SET_NAME = '自己的节点'

export function readNodes(text: string): SetNode[] {
  const doc = parseDocument(text)
  if (!isSeq(doc.contents)) return []
  return doc.contents.items.flatMap((item) => {
    if (!isMap(item)) return []
    return [{ key: newKey(), text: itemText(item, text), summary: summarize(item) }]
  })
}

/** The nodes as a block YAML list, each written as it was edited. */
export function writeNodes(nodes: { text: string }[]): string {
  return nodes
    .map((n) =>
      n.text
        .trimEnd()
        .split('\n')
        .map((line, i) => (i === 0 ? '- ' : line ? '  ' : '') + line)
        .join('\n'),
    )
    .map((item) => item + '\n')
    .join('')
}

/** Nodes recognised in pasted text, named so they do not clash with `taken`. */
export function nodesFromYAML(
  list: { yaml: string; name: string }[],
  taken: Iterable<string>,
): SetNode[] {
  const names = new Set(taken)
  return list.flatMap((p) => {
    const doc = parseDocument(p.yaml)
    if (doc.errors.length > 0 || !isMap(doc.contents)) return []
    const node = doc.contents as YAMLMap
    const name = uniqueName(p.name.trim() || '节点', names)
    names.add(name)
    node.set('name', name)
    return [{ key: newKey(), text: itemText(node, p.yaml), summary: summarize(node) }]
  })
}

/** The nodes renamed where they clash with `taken` or one another, as a set needs. */
export function distinct(nodes: SetNode[], taken: Iterable<string>): SetNode[] {
  const names = new Set(taken)
  return nodes.map((n) => {
    const name = uniqueName(n.summary.name.trim() || '节点', names)
    names.add(name)
    if (name === n.summary.name) return n
    const doc = parseDocument(n.text)
    if (!isMap(doc.contents)) return n
    const node = doc.contents as YAMLMap
    node.set('name', name)
    return { ...n, text: itemText(node, n.text), summary: { ...n.summary, name } }
  })
}

/** What 手动填写 starts from, named apart from the set. */
export function newNodeText(taken: Iterable<string>): string {
  return NEW_PROXY.replace('name: 新节点', `name: ${uniqueName('新节点', taken)}`)
}

/** A node being written in the list, or edited in place of its row. */
export interface Draft {
  /** The node edited; null for a new one. */
  key: number | null
  text: string
  /** The text it opened with: an unchanged draft is no change. */
  original: string
  /** Saving it was tried, so what is wrong shows. */
  touched: boolean
}

/** A draft as a node of the set, or what keeps it from being one. */
export type DraftCheck = { node: SetNode } | { error: string; line?: number }

export function checkDraft(draft: Draft, nodes: SetNode[]): DraftCheck {
  const check = checkProxyYAML(draft.text)
  if ('error' in check) return check
  if (nodes.some((n) => n.key !== draft.key && n.summary.name.trim() === check.name))
    return { error: `这组里已经有叫「${check.name}」的节点了` }
  return { node: { key: draft.key ?? 0, text: draft.text, summary: summarize(check.node) } }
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
  if (!changed(draft) || !check || !('node' in check)) return nodes
  if (draft.key === null) return [...nodes, check.node]
  return nodes.map((n) => (n.key === draft.key ? { ...check.node, key: n.key } : n))
}

// ---------------------------------------------------------------------------
// The library part of the sheet: shared by every profile using the source.

/** The settings a source can force on all its nodes, in the order shown. */
export const SETTABLE: { key: Settable; label: string; hint: string }[] = [
  { key: 'udp', label: 'UDP', hint: '让节点转发 UDP，游戏和语音通话需要。' },
  { key: 'tfo', label: 'TCP Fast Open', hint: '握手时就带上数据，节点和系统都支持时更快。' },
  { key: 'mptcp', label: 'Multipath TCP', hint: '同时走多条网络路径，需要节点支持。' },
  {
    key: 'skip-cert-verify',
    label: '跳过证书验证',
    hint: '节点用自签证书时才需要，会降低安全性。',
  },
]

export const INTERVALS = [
  { value: '3600', label: '每小时' },
  { value: '21600', label: '每 6 小时' },
  { value: '43200', label: '每 12 小时' },
  { value: '86400', label: '每天' },
]

export interface RenameRow extends Rename {
  key: number
}

export interface SourceForm {
  name: string
  kind: SourceKind
  url: string
  /** Seconds; '' means hourly. */
  interval: string
  /** "Name: value" lines. */
  headers: string
  proxy: string
  nodes: SetNode[]
  filter: string
  excludeFilter: string
  excludeType: string
  renames: RenameRow[]
  /** '' leaves flags as they are. */
  flag: FlagMode | ''
  prefix: string
  suffix: string
  /** undefined keeps what each node has. */
  set: Partial<Record<Settable, boolean | undefined>>
}

export function formOf(
  src: SourceSpec | null,
  kind: SourceKind,
  url = '',
  taken: Iterable<string> = [],
): SourceForm {
  if (!src) {
    const base = kind === 'subscription' ? nameFromURL(url) : SET_NAME
    return {
      name: base ? uniqueName(base, taken) : '',
      kind,
      url,
      interval: '',
      headers: '',
      proxy: '',
      nodes: [],
      filter: '',
      excludeFilter: '',
      excludeType: '',
      renames: [],
      flag: '',
      prefix: '',
      suffix: '',
      set: {},
    }
  }
  return {
    name: src.name,
    kind: src.kind,
    url: src.url ?? '',
    interval: src.interval ? String(src.interval) : '',
    headers: formatHeaders(src.header),
    proxy: src.proxy ?? '',
    nodes: readNodes(src.nodes ?? ''),
    filter: src.filter ?? '',
    excludeFilter: src.excludeFilter ?? '',
    excludeType: src.excludeType ?? '',
    renames: (src.rename ?? []).map((r) => ({ ...r, key: newKey() })),
    flag: src.flag ?? '',
    prefix: src.prefix ?? '',
    suffix: src.suffix ?? '',
    set: { ...src.set },
  }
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
  const rename = f.renames
    .filter((r) => r.pattern !== '')
    .map(({ pattern, target }) => ({ pattern, target }))
  if (rename.length > 0) spec.rename = rename
  if (f.flag) spec.flag = f.flag
  if (f.prefix) spec.prefix = f.prefix
  if (f.suffix) spec.suffix = f.suffix
  const set = Object.fromEntries(Object.entries(f.set).filter(([, v]) => v !== undefined))
  if (Object.keys(set).length > 0) spec.set = set
  return spec
}

/** Exclude library metadata when previewing an existing source. */
export function sourceSpec({
  id: _id,
  created: _created,
  updated: _updated,
  state: _state,
  users: _users,
  ...spec
}: Source): SourceSpec {
  return spec
}

/** Whether two specs save the same thing. */
export function sameSpec(a: SourceSpec, b: SourceSpec): boolean {
  return JSON.stringify(canonical(a)) === JSON.stringify(canonical(b))
}

/** A value with its keys sorted and undefined fields left out. */
function canonical(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(canonical)
  if (!v || typeof v !== 'object') return v
  return Object.fromEntries(
    Object.entries(v)
      .filter(([, x]) => x !== undefined)
      .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
      .map(([k, x]) => [k, canonical(x)]),
  )
}

export type Errors = Partial<Record<'name' | 'url' | 'proxy' | 'nodes' | 'headers', string>>

export function validURL(url: string): boolean {
  return /^https?:\/\/[^\s/]+\S*$/.test(url.trim())
}

/** Problems of a form; `library` names the other sources. */
export function validateForm(f: SourceForm, library: string[]): Errors {
  const e: Errors = {}
  const name = f.name.trim()
  if (!name) e.name = '请填写名称'
  else if (Array.from(name).length > 64) e.name = '名称最多 64 个字'
  else if (library.includes(name)) e.name = '节点库里已经有这个名字了'
  if (f.kind === 'subscription' && !validURL(f.url)) e.url = '请填写 http(s) 开头的订阅链接'
  if (f.kind === 'subscription' && f.proxy.trim() && !validProxy(f.proxy))
    e.proxy = '代理地址要写成 http://主机:端口 或 socks5://主机:端口'
  if (f.kind === 'nodes' && f.nodes.length === 0) e.nodes = '至少添加一个节点'
  const headers = parseHeaders(f.headers)
  if ('error' in headers) e.headers = headers.error
  return e
}

/** A proxy address as the server takes it; host:port means an HTTP proxy. */
export function validProxy(proxy: string): boolean {
  const p = proxy.trim()
  return /^(https?|socks5h?):\/\/[^\s/]+\/?$/.test(p) || /^[^\s:/]+:\d+$/.test(p)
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

/** What to do about a failed download, from its error. */
export function downloadHint(error: string | undefined, proxy: boolean): string | null {
  if (!error) return null
  if (/HTTP 403/.test(error))
    return proxy
      ? '服务商拒绝了下载：订阅链接可能已经重置，或者服务商不接受这个代理的 IP。'
      : '服务商拒绝了下载：订阅链接可能已经重置，或者服务商不接受 Mio 所在的网络（比如机房或海外 IP），可以在「下载设置」里填一个代理。'
  if (/HTTP (401|404|410)/.test(error)) return '订阅链接可能已经失效，到服务商那里重新复制一次。'
  if (/HTTP 5\d\d/.test(error)) return '服务商那边暂时出错，Mio 会按更新间隔自动重试。'
  if (/无法连接|连接超时/.test(error))
    return proxy
      ? '检查代理地址，以及代理是否在运行。'
      : 'Mio 所在的网络连不上这个地址，可以在「下载设置」里填一个代理。'
  return null
}
