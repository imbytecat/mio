import { CodeXmlIcon, GlobeIcon, ServerIcon, type LucideIcon } from 'lucide-react'
import { isMap, isSeq, type YAMLMap } from 'yaml'

import {
  addToList,
  inUsualOrder,
  listAt,
  putInUsualOrder,
  readGroups,
  sourcesOf,
  type GroupView,
} from '@/components/groups/model'
import { ensureMap, findKeyed, keyedItems, mapOf, seqOf, setOff } from '@/lib/config'
import { callProblems, newID, siteOf, type Called } from '@/lib/ident'
import { isHTTP, isRemote } from '@/lib/library'
import { removeProviderUse, renameProviders, replaceOutbound } from '@/lib/refs'
import type {
  FlagMode,
  Rename,
  Settable,
  Source,
  SourceKind,
  SourceSpec,
  Variable,
} from '@/lib/types'
import { uniqueName } from '@/lib/utils'
import { originsOf, type Shared } from '@/lib/yaml/anchors'
import { addBelow, below, takeFrom } from '@/lib/yaml/comments'
import { edit, root, textsOf, type Doc } from '@/lib/yaml/doc'
import { keyOf, move, setValue, str } from '@/lib/yaml/values'

import {
  blankNode,
  checkNode,
  MLKEM,
  placeIn,
  summarize,
  type Mistake,
  type NodeSummary,
} from './node'
import { addressIn, lacksAddress } from './script'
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
const SLOT = SCHEME

/** The source a provider url refers to, or null. */
export function idOf(url: string): string | null {
  if (!url.startsWith(SCHEME)) return null
  const id = url.slice(SCHEME.length)
  return id && !/[/?#]/.test(id) ? id : null
}

/**
 * A profile's proxy-provider. Profiles take their nodes from the library, so
 * one is a source of it, a slot a shared profile left for one, or written
 * into the config by an import, waiting to move into the library.
 */
export interface Provider {
  /** What the config has it under, and groups name it by. */
  key: string
  /** What people call it. That is up to the library, or to the config for what is not from there. */
  name: string
  /** The source it uses; '' for a slot, null when written into the config. */
  id: string | null
  /** What its nodes connect through: dialer-proxy. */
  dialer: string
  node: YAMLMap
}

/** The proxy-providers of a profile, called as the library calls their sources. */
export function providersOf(doc: Doc, library: Pick<Source, 'id' | 'name'>[] = []): Provider[] {
  const names = new Map(library.map((source) => [source.id, source.name]))
  const all = keyedItems(doc, 'proxy-providers').map(({ key, node }) => {
    const url = str(node.get('url'))
    const id = str(node.get('type')) === 'http' ? (url === SLOT ? '' : idOf(url)) : null
    const name = names.get(id ?? '') || str(node.get('name')) || key
    return { key, name, id, dialer: str(node.get('dialer-proxy')), node }
  })
  // Where several have the same name, their keys tell them apart, as on the server.
  const times = Map.groupBy(all, ({ name }) => name)
  return all.map((p) =>
    p.name !== p.key && times.get(p.name)!.length > 1 ? { ...p, name: `${p.name}（${p.key}）` } : p,
  )
}

/** A provider as it is by now, also when its source was given another ID meanwhile. */
export const nowOf = (providers: Provider[], { key, id }: Provider): Provider | undefined =>
  providers.find((p) => p.key === key) ?? providers.find((p) => p.id && p.id === id)

/** Tells what people call a provider by its key, which is all there is to one that is gone. */
export function namesOf(providers: Provider[]): (key: string) => string {
  const names = new Map(providers.map(({ key, name }) => [key, name]))
  return (key) => names.get(key) ?? key
}

/**
 * The key for a source of the library beside the other providers: the ID it has there. No group has
 * it as its name, so that nobody takes one for the other.
 */
const keyFor = (d: Doc, src: Pick<Source, 'key'>, current?: string): string =>
  newID(
    [
      ...keyedItems(d, 'proxy-providers')
        .map((p) => p.key)
        .filter((key) => key !== current),
      ...readGroups(d).map((g) => g.name),
    ],
    src.key,
  )

/** Has a provider, a slot or one whose source is gone, be a source of the library. */
export function assignSource(d: Doc, shared: Shared, key: string, src: Pick<Source, 'id' | 'key'>) {
  const node = findKeyed(d, 'proxy-providers', key)?.node
  if (!node) return
  setValue(d, node, 'type', 'http')
  setValue(d, node, 'url', refOf(src.id))
  // The library has a name for it.
  node.delete('name')
  renameProviders(d, shared, new Map([[key, keyFor(d, src, key)]]))
}

const ICONS: Record<SourceKind, LucideIcon> = {
  subscription: GlobeIcon,
  script: CodeXmlIcon,
  nodes: ServerIcon,
}

/** What each kind of source is called. */
export const KIND_NAMES: Record<SourceKind, string> = {
  subscription: '订阅',
  script: '脚本',
  nodes: '自建节点',
}

/** The icon of a source, which is a subscription unless something else is known. */
export const iconOf = (source: Pick<Source, 'kind'> | undefined): LucideIcon =>
  ICONS[source?.kind ?? 'subscription']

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
      (g) => !g.all && g.use.length > 0 && providers.every((p) => g.use.includes(p)),
    )
  if (groups.some((g) => g.all)) return []
  const first = groups.find((g) => g.type === 'select')
  return first ? [first] : []
}

/** Makes a profile use a source of the library; says in which of its groups. */
export function addSource(d: Doc, src: Pick<Source, 'id' | 'key'>): string[] {
  const providers = keyedItems(d, 'proxy-providers').map((p) => p.key)
  const key = keyFor(d, src)
  ensureMap(d, 'proxy-providers').set(
    key,
    d.createNode({ type: 'http', url: refOf(src.id) }, { flow: true }),
  )
  const joined = groupsForNew(readGroups(d), providers)
  for (const g of joined) addToList(d, g.node, 'use', key)
  return joined.map((g) => g.name)
}

/**
 * Puts a provider of a profile where another one is. Groups go along that have their sources in the
 * order of the profile, and what these share with others.
 */
export function moveSource(d: Doc, shared: Shared, key: string, to: string) {
  const usual = sourcesOf(d)
  const lists = readGroups(d)
    .filter(({ use }) => use.length > 1 && inUsualOrder(use, usual))
    .flatMap(({ node }) => listAt(d, node, 'use') ?? [])
    .flatMap((list) => [list, ...originsOf(shared, list)])
  const items = mapOf(d, 'proxy-providers')?.items ?? []
  const placeOf = (key: string) => items.findIndex((p) => keyOf(p.key) === key)
  move(items, placeOf(key), placeOf(to))
  for (const list of lists) if (isSeq(list)) putInUsualOrder(list, sourcesOf(d))
}

/** Stops a profile using a provider, in its groups too. Returns whether it did. */
export function dropSource(d: Doc, shared: Shared, key: string): boolean {
  if (!findKeyed(d, 'proxy-providers', key)) return false
  removeProviderUse(d, shared, key)
  const providers = mapOf(d, 'proxy-providers')
  if (providers && takeFrom(providers, (pair) => keyOf(pair.key) === key))
    root(d).delete('proxy-providers')
  return true
}

/**
 * What tells a node of `proxies` from the others: its name, or its share link,
 * as only the server knows what that calls it.
 */
const markOf = (item: unknown): string => str(isMap(item) ? item.get('name') : item)

/**
 * Where each node a config had in `proxies` is now, one after the other when
 * several look the same; undefined for one that is gone.
 */
export function placesOf(before: Doc, now: Doc): (number | undefined)[] {
  const places = new Map<string, number[]>()
  for (const [i, item] of (seqOf(now, 'proxies')?.items ?? []).entries()) {
    const mark = markOf(item)
    places.set(mark, [...(places.get(mark) ?? []), i])
  }
  return (seqOf(before, 'proxies')?.items ?? []).map((item) => places.get(markOf(item))?.shift())
}

/**
 * Takes out a node that is written into the config itself. Groups do without
 * the name that nothing has anymore, '' when there is another of that name.
 */
export function dropNode(d: Doc, shared: Shared, at: number, name: string) {
  const list = seqOf(d, 'proxies')
  const gone: unknown = list?.items[at]
  if (!list || gone === undefined) return
  if (takeFrom(list, (node) => node === gone)) root(d).delete('proxies')
  if (name) replaceOutbound(d, shared, name, '')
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
  let nodes: YAMLMap[] = []
  const texts = textsOf(text, ({ contents }) => {
    if (!isSeq(contents)) return nodes
    nodes = contents.items.filter((item) => isMap(item))
    // What is written below the whole list stays with the node it is next to.
    if (nodes.length > 0) addBelow(nodes.at(-1)!, below(contents))
    return nodes
  })
  return nodes.map((item, i) => ({ key: newKey(), text: texts[i]!, summary: summarize(item) }))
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
    let node: YAMLMap | null = null
    const [text] = textsOf(p.yaml, (doc) => {
      if (!isMap(doc.contents)) return []
      node = root(doc)
      const name = uniqueName(p.name.trim() || '节点', names)
      names.add(name)
      setValue(doc, node, 'name', name)
      return [node]
    })
    return text && node ? [{ key: newKey(), text, summary: summarize(node) }] : []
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

/** A node of a set switched off, or on again. */
export function switched(n: SetNode, off: boolean): SetNode {
  const text = edit(n.text, (d) => {
    const node = root(d)
    node.deleteIn(placeIn(node, 'disabled'))
    setOff(node, off)
  })
  return text === null ? n : { ...n, text, summary: { ...n.summary, disabled: off } }
}

/** What a node written by hand starts from, named apart from the set. */
export const newNodeText = (taken: Iterable<string>): string =>
  blankNode('ss', uniqueName('新节点', taken))

/** A node being written: a new one, or one of the set. */
export interface Draft {
  key: number
  creating: boolean
  text: string
  /** The text it opened with: an unchanged draft is no change. */
  original: string
  /** How often it could not be saved: what is wrong shows from the first time on. */
  refusals: number
}

export const newDraft = (text: string): Draft => ({
  key: newKey(),
  creating: true,
  text,
  original: text,
  refusals: 0,
})

/** A draft that could not be saved as it is. */
export const refused = (draft: Draft): Draft => ({ ...draft, refusals: draft.refusals + 1 })

export const draftOf = ({ key, text }: SetNode): Draft => ({
  key,
  creating: false,
  text,
  original: text,
  refusals: 0,
})

/** A draft as a node of the set, or what keeps it from being one. */
export type DraftCheck = { node: SetNode } | Mistake

/** What makes a text a YAML document of its own, which a node in a list is not. */
const MARKS = /^\uFEFF?(?:%.*\n|(?:---|\.\.\.)(?:[ \t]*(?:\n|$)|[ \t]+))?/gm

/**
 * Checks a draft against the rest of the set. A node without a name goes by
 * its server, apart from the names in `taken`, too.
 */
export function checkDraft(draft: Draft, nodes: SetNode[], taken: string[] = []): DraftCheck {
  const check = checkNode(draft.text)
  if ('error' in check) return check
  const { node } = check
  const others = nodes.filter((n) => n.key !== draft.key).map((n) => n.summary.name.trim())
  const typed = str(node.get('name')).trim()
  if (others.includes(typed)) return { error: `已有同名的节点“${typed}”`, at: 'name' }
  const name = typed || uniqueName(check.name, [...others, ...taken])
  const plain = draft.text.replace(MARKS, '')
  const text = typed ? plain : (edit(plain, (d) => setValue(d, root(d), 'name', name)) ?? plain)
  return { node: { key: draft.key, text, summary: { ...summarize(node), name } } }
}

export const changed = (draft: Draft | null): draft is Draft =>
  draft !== null && draft.text !== draft.original

/** A node that connects through another one of its set, which has a new name. */
function follow(n: SetNode, was: string, now: string): SetNode {
  const text = edit(n.text, (d) => {
    const node = root(d)
    const via = placeIn(node, 'dialer-proxy')
    if (str(node.getIn(via)) === was) setValue(d, node, via[0]!, now)
  })
  return text === null || text === n.text ? n : { ...n, text }
}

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
  const { node } = check
  if (draft.creating) return [...nodes, node]
  const was = nodes.find((n) => n.key === draft.key)?.summary.name
  const now = node.summary.name
  return nodes.map((n) => {
    if (n.key === draft.key) return node
    return was && was !== now ? follow(n, was, now) : n
  })
}

// ---------------------------------------------------------------------------
// The library part of the sheet: shared by every profile using the source.

export interface Forced {
  key: Settable
  label: string
  hint: string
}

/** The settings a config can force on all nodes of a source, in the order shown. */
export const SETTABLE: Forced[] = [
  { key: 'udp', label: 'UDP', hint: '适用于游戏和语音通话' },
  { key: 'tfo', label: 'TCP Fast Open', hint: '在握手阶段发送数据，需要节点和系统支持' },
  { key: 'mptcp', label: 'Multipath TCP', hint: '同时使用多条网络路径，需要节点支持' },
  {
    key: 'skip-cert-verify',
    label: '跳过证书验证',
    hint: '将降低连接的安全性',
  },
]

/** The library has one more, which is about the servers. */
export const LIBRARY_SETTABLE: Forced[] = [...SETTABLE, MLKEM]

/** How often Mio gets the nodes of a source; '' is the default, hourly. */
export const INTERVALS = [
  { value: '', label: '每小时' },
  { value: '21600', label: '每 6 小时' },
  { value: '43200', label: '每 12 小时' },
  { value: '86400', label: '每天' },
]

/** What happens to nodes: which are kept, what they are called and how they connect. */
export interface Processing {
  filter: string
  excludeFilter: string
  excludeType: string
  renames: Rename[]
  prefix: string
  suffix: string
  /** undefined keeps what each node has. */
  set: Partial<Record<Settable, boolean | undefined>>
}

const filters = (p: Processing) => Boolean(p.filter || p.excludeFilter || p.excludeType)
const renames = (p: Processing) => Boolean(p.prefix || p.suffix || p.renames.some((r) => r.pattern))
const forces = (p: Processing) => Object.values(p.set).some((v) => v !== undefined)

/**
 * A form with an edit in it. Of the settings it forces only those named in
 * the edit change.
 */
export const edited = <T extends Partial<Processing>>(form: T, edit: Partial<T>): T => ({
  ...form,
  ...edit,
  set: { ...form.set, ...edit.set },
})

/** Whether edits leave anything different in a form. */
export const alters = <T extends Partial<Processing>>(form: T, edits: Partial<T>): boolean =>
  JSON.stringify(edited(form, edits)) !== JSON.stringify(form)

export interface SourceForm extends Processing, Called {
  kind: SourceKind
  disabled: boolean
  /** Of a subscription, which is asked for with the `headers`, "Name: value" lines. */
  url: string
  headers: string
  /** Gets the nodes from wherever they are. It knows the `variables` by their names. */
  script: string
  variables: Record<string, Variable>
  /** What either of these goes through, and how often, in seconds; '' for the default. */
  proxy: string
  interval: string
  nodes: SetNode[]
  /** '' leaves flags as they are. */
  flag: FlagMode | ''
}

export const formOf = (src: SourceSpec): SourceForm => ({
  key: src.key,
  name: src.name,
  kind: src.kind,
  disabled: src.disabled ?? false,
  url: src.url ?? '',
  interval: src.interval && src.interval !== 3600 ? String(src.interval) : '',
  headers: formatHeaders(src.header),
  proxy: src.proxy ?? '',
  script: src.script ?? '',
  variables: src.variables ?? {},
  nodes: readNodes(src.nodes ?? ''),
  filter: src.filter ?? '',
  excludeFilter: src.excludeFilter ?? '',
  excludeType: src.excludeType ?? '',
  renames: src.rename ?? [],
  flag: src.flag ?? '',
  prefix: src.prefix ?? '',
  suffix: src.suffix ?? '',
  set: src.set ?? {},
})

/**
 * The form for a new source. What services say of traffic and expiry comes among the nodes, and is
 * left out by the pattern for it.
 */
export const blankForm = (kind: SourceKind, notices: string): SourceForm => ({
  ...formOf({ kind, key: '', name: '' }),
  excludeFilter: isRemote(kind) ? notices : '',
})

/** Whether its nodes come out under other names than they have, or fewer of them. */
export const processed = (f: SourceForm) => filters(f) || renames(f) || f.flag !== ''

/** Whether a source is one node and nothing else: the two then share a name, and are switched off as one. */
export const alone = (f: SourceForm) =>
  f.kind === 'nodes' &&
  f.nodes.length === 1 &&
  f.nodes[0]!.summary.name === f.name &&
  !f.nodes[0]!.summary.disabled &&
  !processed(f) &&
  !forces(f)

/** Where the nodes of a source are from, as far as it says so. */
const originOf = ({ kind, url, script }: SourceForm): string =>
  kind === 'script' ? addressIn(script) : url

/**
 * A source that was given no name, with one that is not taken: the `title` that
 * came with its nodes, or where they are from, or the name of its only node,
 * which is then called the same.
 */
export function named(form: SourceForm, taken: Iterable<string>, title = ''): SourceForm {
  if (form.kind === 'nodes' && form.nodes.length === 1) {
    const nodes = distinct(form.nodes, taken)
    return { ...form, name: nodes[0]!.summary.name, nodes }
  }
  const usual = {
    subscription: nameFromURL(form.url),
    script: siteOf(originOf(form)) || '脚本',
    nodes: '自建节点',
  }
  const name = title || usual[form.kind]
  return { ...form, name: name && uniqueName(name, taken) }
}

/** What is an ID for any source of a kind. */
const USUAL: Record<SourceKind, string> = { subscription: 'sub', script: 'script', nodes: 'nodes' }

/** The ID that a source gets when it is given none: the server makes the same one. */
export const idFor = (form: SourceForm, taken: Iterable<string>): string =>
  newID(taken, '', form.name, siteOf(originOf(form)), USUAL[form.kind])

/** The spec the server stores for a form, without empty fields. */
export function specOf(f: SourceForm): SourceSpec {
  const spec: SourceSpec = { key: f.key.trim(), name: f.name.trim(), kind: f.kind }
  if (f.disabled) spec.disabled = true
  if (f.kind === 'subscription') {
    spec.url = f.url.trim()
    const parsed = parseHeaders(f.headers)
    if ('headers' in parsed && Object.keys(parsed.headers).length > 0) spec.header = parsed.headers
  } else if (f.kind === 'script') {
    spec.script = f.script
    const variables = Object.entries(f.variables).filter(([, { value }]) => value)
    if (variables.length > 0) spec.variables = Object.fromEntries(variables)
  } else {
    spec.nodes = writeNodes(f.nodes)
  }
  if (isRemote(f.kind)) {
    const proxy = f.proxy.trim()
    if (proxy) spec.proxy = proxy
    if (f.interval) spec.interval = Number(f.interval)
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

/** The fields for expressions, by what a config has these under. */
export const RULE_FIELDS = {
  filter: 'filter',
  'exclude-filter': 'excludeFilter',
  'exclude-type': 'excludeType',
  'override.proxy-name': 'renames',
} as const

/** What is wrong with the expressions that say which nodes to keep, and how to rename them. */
export type RuleErrors = Partial<
  Record<(typeof RULE_FIELDS)[keyof typeof RULE_FIELDS], string | undefined>
>

/** What is wrong with a script, and in which line; 0 when that is not known. */
export interface ScriptError {
  error: string
  line: number
}

export type Errors = RuleErrors &
  Partial<Called & Record<'url' | 'proxy' | 'nodes' | 'headers', string>> & {
    script?: ScriptError
  }

/** Problems of a form, beside the other sources of the library. */
export function validateForm(f: SourceForm, others: Called[]): Errors {
  const e: Errors = callProblems(f, others, '来源')
  if (f.kind === 'subscription') {
    if (!isHTTP(f.url)) e.url = '请填写 http:// 或 https:// 开头的链接'
    const headers = parseHeaders(f.headers)
    if ('error' in headers) e.headers = headers.error
  } else if (f.kind === 'script') {
    if (!f.script.trim()) e.script = { error: '请填写脚本', line: 0 }
    else if (lacksAddress(f.script)) e.script = { error: '请将示例中的网址改为实际网址', line: 0 }
  } else if (f.nodes.length === 0) {
    e.nodes = '至少添加一个节点'
  }
  if (isRemote(f.kind) && f.proxy.trim() && !validProxy(f.proxy))
    e.proxy = '代理地址格式应为 http://主机:端口 或 socks5://主机:端口'
  if (incomplete(f.renames)) e.renames = '请填写查找内容'
  return e
}

// What is set, in a few words; '' for nothing.

const listed = (parts: (string | false)[]) => parts.filter(Boolean).join(' · ')

export function namingText({
  flag,
  prefix,
  suffix,
  renames,
}: Processing & { flag?: SourceForm['flag'] }): string {
  const replaced = renames.filter((r) => r.pattern).length
  return listed([
    flag === 'add' ? '添加国旗' : flag === 'remove' && '移除国旗',
    prefix && `前缀“${prefix}”`,
    suffix && `后缀“${suffix}”`,
    replaced > 0 && `替换 ${replaced} 处文本`,
  ])
}

export const forcedText = ({ set }: Processing): string =>
  listed(
    LIBRARY_SETTABLE.map(
      ({ key, label }) => set[key] !== undefined && `${set[key] ? '开启' : '关闭'} ${label}`,
    ),
  )

export function downloadText({ kind, proxy, headers }: SourceForm): string {
  const lines =
    kind === 'subscription' ? headers.split('\n').filter((line) => line.trim()).length : 0
  return listed([proxy.trim() && `经 ${proxy.trim()}`, lines > 0 && `${lines} 个请求头`])
}
