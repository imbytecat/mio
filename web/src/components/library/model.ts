import { Document, isMap, isSeq, parseDocument, type YAMLMap } from 'yaml'

import {
  checkProxyYAML,
  defaultProviderGroups,
  formatHeaders,
  itemText,
  nameFromURL,
  NEW_PROXY,
  parseHeaders,
  setUse,
  summarize,
  type GroupInfo,
  type NodeSummary,
} from '@/components/proxies/helpers'
import { renameProxyProvider } from '@/lib/refs'
import type { FlagMode, Rename, Settable, Source, SourceKind, SourceSpec } from '@/lib/types'
import {
  bool,
  ensureMap,
  findKeyed,
  keyedItems,
  namedItems,
  num,
  setValue,
  str,
  uniqueName,
  value,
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

/** What a profile's proxy-provider is, as the nodes page lists it. */
export type Provider =
  /** id is empty for a slot. */
  | { kind: 'library'; name: string; id: string; node: YAMLMap }
  | { kind: 'raw'; name: string; type: string; url: string; nodes: string[]; node: YAMLMap }

export function providersOf(doc: Doc): Provider[] {
  return keyedItems(doc, 'proxy-providers').map(({ name, node }) => {
    const type = str(node.get('type'))
    const url = str(node.get('url'))
    const id = type === 'http' ? (url === SLOT ? '' : idOf(url)) : null
    if (id !== null) return { kind: 'library', name, id, node }
    const payload = node.get('payload', true)
    const nodes = isSeq(payload)
      ? payload.items.map((i) => (isMap(i) ? str(i.get('name')) : '')).filter(Boolean)
      : []
    return { kind: 'raw', name, type, url, nodes, node }
  })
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

export const SET_NAME = '手动节点'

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
    return [{ key: newKey(), text: itemText(node, ''), summary: summarize(node) }]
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

export type Errors = Partial<
  Record<'name' | 'url' | 'proxy' | 'nodes' | 'headers' | 'hcInterval' | 'hcTimeout', string>
>

export function validURL(url: string): boolean {
  return /^https?:\/\/[^\s/]+\S*$/.test(url.trim())
}

/**
 * Problems of a form. `library` names the other sources, `profile` the
 * providers and groups a name must not clash with in the profile at hand.
 */
export function validateForm(
  f: SourceForm,
  library: string[],
  profile: { providers: string[]; groups: string[] } | null,
): Errors {
  const e: Errors = {}
  const name = f.name.trim()
  if (!name) e.name = '请填写名称'
  else if (Array.from(name).length > 64) e.name = '名称最多 64 个字'
  else if (library.includes(name)) e.name = '订阅库里已经有这个名字了'
  else if (profile?.providers.includes(name)) e.name = '这份配置里已有同名的代理集合'
  else if (profile?.groups.includes(name)) e.name = `和策略组「${name}」同名，Mihomo 会报错`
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

// ---------------------------------------------------------------------------
// The profile part of the sheet: how one profile uses a source.

export interface UseForm {
  groups: string[]
  dialer: string
  hcEnable: boolean
  hcURL: string
  hcInterval: string
  hcLazy: boolean
  hcTimeout: string
  hcExpected: string
}

function numText(v: unknown): string {
  const n = num(v)
  return n === null ? '' : String(n)
}

export function readUse(doc: Doc, name: string | null, groups: GroupInfo[]): UseForm {
  const found = name ? findKeyed(doc, 'proxy-providers', name) : null
  if (!found) {
    return {
      groups: defaultProviderGroups(groups),
      dialer: '',
      hcEnable: false,
      hcURL: '',
      hcInterval: '',
      hcLazy: true,
      hcTimeout: '',
      hcExpected: '',
    }
  }
  const n = found.node
  const hc = n.get('health-check', true)
  const h = isMap(hc) ? hc : null
  return {
    groups: groups.filter((g) => g.use.includes(found.name)).map((g) => g.name),
    dialer: str(n.get('dialer-proxy')),
    hcEnable: h ? bool(h.get('enable')) : false,
    hcURL: h ? str(h.get('url')) : '',
    hcInterval: h ? numText(h.get('interval')) : '',
    hcLazy: h && h.has('lazy') ? bool(h.get('lazy')) : true,
    hcTimeout: h ? numText(h.get('timeout')) : '',
    hcExpected: h ? str(h.get('expected-status')) : '',
  }
}

export function validateUse(u: UseForm): Errors {
  const e: Errors = {}
  for (const key of ['hcInterval', 'hcTimeout'] as const) {
    if (u[key].trim() && !/^\d+$/.test(u[key].trim())) e[key] = '请填写整数'
  }
  return e
}

/**
 * Makes the profile use a source of the library under `name`, renaming the
 * provider it had as `from`, and sets which groups use it.
 */
export function writeRef(
  d: Doc,
  from: string | null,
  name: string,
  id: string,
  use: UseForm,
  groups: GroupInfo[],
) {
  const map = ensureMap(d, 'proxy-providers')
  if (from && from !== name) renameProxyProvider(d, from, name)
  let node = findKeyed(d, 'proxy-providers', name)?.node
  if (!node) {
    const flow = map.items.length > 0 && map.items.every((p) => isMap(p.value) && p.value.flow)
    node = d.createNode({}, { flow }) as YAMLMap
    map.set(name, node)
  }
  setValue(d, node, 'type', 'http')
  setValue(d, node, 'url', refOf(id))
  setValue(d, node, 'dialer-proxy', use.dialer || undefined)

  const hc = node.get('health-check', true)
  let h: YAMLMap | null = isMap(hc) ? hc : null
  if (!h && use.hcEnable) {
    h = d.createNode({}, { flow: node.flow ?? false }) as YAMLMap
    node.set('health-check', h)
  }
  if (h) {
    setValue(d, h, 'enable', use.hcEnable)
    setValue(d, h, 'url', use.hcURL.trim() || undefined)
    setValue(d, h, 'interval', use.hcInterval.trim() ? Number(use.hcInterval) : undefined)
    if (!use.hcLazy || h.has('lazy')) setValue(d, h, 'lazy', use.hcLazy)
    setValue(d, h, 'timeout', use.hcTimeout.trim() ? Number(use.hcTimeout) : undefined)
    setValue(d, h, 'expected-status', use.hcExpected.trim() || undefined)
    // A switched-off check with nothing else set is just noise.
    if (!use.hcEnable && h.items.length === 1) node.delete('health-check')
  }

  for (const g of namedItems(d, 'proxy-groups')) {
    if (groups.find((x) => x.name === g.name)?.allProviders) continue
    setUse(d, g.node, name, use.groups.includes(g.name))
  }
}

/** Adds sources of the library to a profile, used by the given groups. */
export function addRefs(d: Doc, sources: Source[], groups: string[]): string[] {
  const taken = [
    ...keyedItems(d, 'proxy-providers').map((p) => p.name),
    ...namedItems(d, 'proxy-groups').map((g) => g.name),
  ]
  const infos = namedItems(d, 'proxy-groups')
  const names: string[] = []
  for (const src of sources) {
    const name = uniqueName(src.name, taken)
    taken.push(name)
    names.push(name)
    const map = ensureMap(d, 'proxy-providers')
    const flow = map.items.length > 0 && map.items.every((p) => isMap(p.value) && p.value.flow)
    map.set(name, d.createNode({ type: 'http', url: refOf(src.id) }, { flow }))
    for (const g of infos) {
      if (groups.includes(g.name)) setUse(d, g.node, name, true)
    }
  }
  return names
}

// ---------------------------------------------------------------------------
// Providers written into a profile, as imported configs have them, move to
// the library: the library takes their download or nodes and processing,
// the profile keeps how it uses them.

/** The override keys a source handles itself. */
const MOVED_OVERRIDES = [
  'proxy-name',
  'additional-prefix',
  'additional-suffix',
  'udp',
  'tfo',
  'mptcp',
  'skip-cert-verify',
]
const MOVED_KEYS = [
  'payload',
  'header',
  'interval',
  'path',
  'proxy',
  'size-limit',
  'filter',
  'exclude-filter',
  'exclude-type',
]

/** What the library keeps of a provider written into the config, or null for one it cannot. */
export function specFromProvider(p: Provider, taken: Iterable<string>): SourceSpec | null {
  if (p.kind !== 'raw') return null
  const n = p.node
  let spec: SourceSpec
  if (p.type === 'http') {
    spec = { name: uniqueName(p.name, taken), kind: 'subscription', url: p.url }
    const headers = parseHeaders(formatHeaders(value(n, 'header')))
    if ('headers' in headers && Object.keys(headers.headers).length > 0)
      spec.header = headers.headers
    const interval = num(n.get('interval'))
    if (interval) spec.interval = interval
  } else if (p.type === 'inline') {
    const payload = value(n, 'payload')
    const list = Array.isArray(payload) ? payload.filter((x) => x && typeof x === 'object') : []
    // Through plain values, so anchors elsewhere in the file resolve.
    const nodes = list.map((item) => ({ text: new Document(item).toString() }))
    spec = { name: uniqueName(p.name, taken), kind: 'nodes', nodes: writeNodes(nodes) }
  } else {
    return null
  }
  const filter = str(n.get('filter'))
  const excludeFilter = str(n.get('exclude-filter'))
  const excludeType = str(n.get('exclude-type'))
  if (filter) spec.filter = filter
  if (excludeFilter) spec.excludeFilter = excludeFilter
  if (excludeType) spec.excludeType = excludeType
  const override = n.get('override', true)
  if (isMap(override)) {
    const names = value(override, 'proxy-name')
    if (Array.isArray(names)) {
      const rename = names.flatMap((r: unknown) => {
        if (!r || typeof r !== 'object') return []
        const m = r as Record<string, unknown>
        return str(m['pattern']) ? [{ pattern: str(m['pattern']), target: str(m['target']) }] : []
      })
      if (rename.length > 0) spec.rename = rename
    }
    const prefix = str(override.get('additional-prefix'))
    const suffix = str(override.get('additional-suffix'))
    if (prefix) spec.prefix = prefix
    if (suffix) spec.suffix = suffix
    const set: Partial<Record<Settable, boolean>> = {}
    for (const { key } of SETTABLE) {
      const v = value(override, key)
      if (typeof v === 'boolean') set[key] = v
    }
    if (Object.keys(set).length > 0) spec.set = set
  }
  return spec
}

/** Points a provider written into the config at the source that took it over. */
export function moveToLibrary(d: Doc, name: string, id: string) {
  const node = findKeyed(d, 'proxy-providers', name)?.node
  if (!node) return
  setValue(d, node, 'type', 'http')
  setValue(d, node, 'url', refOf(id))
  for (const key of MOVED_KEYS) node.delete(key)
  const override = node.get('override', true)
  if (isMap(override)) {
    for (const key of MOVED_OVERRIDES) override.delete(key)
    if (override.items.length === 0) node.delete('override')
  }
}

/** Whether a provider lists downloaded or hand-written nodes. */
export function kindOf(p: Provider, library: Source[] | undefined): SourceKind {
  if (p.kind === 'raw') return p.type === 'inline' ? 'nodes' : 'subscription'
  return library?.find((s) => s.id === p.id)?.kind ?? 'subscription'
}
