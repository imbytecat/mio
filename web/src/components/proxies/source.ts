import { isMap, isSeq, parse, parseDocument, type YAMLMap, type YAMLSeq } from 'yaml'

import { renameProxyProvider } from '@/lib/refs'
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

import {
  checkProxyYAML,
  defaultProviderGroups,
  formatHeaders,
  itemText,
  nameFromURL,
  parseHeaders,
  setUse,
  summarize,
  type GroupInfo,
  type NodeSummary,
} from './helpers'

/** A subscription (`http`) or a set of nodes written into the config (`inline`). */
export type Kind = 'http' | 'inline'

/** One node of a set, as the sheet edits it. */
export interface SetNode {
  key: number
  /** Block YAML of the node; empty when it can only be edited as YAML. */
  text: string
  summary: NodeSummary
  /** Where the node was in the payload, and its text then. */
  original?: { index: number; text: string }
}

export interface Form {
  name: string
  kind: Kind
  url: string
  interval: string
  groups: string[]
  nodes: SetNode[]
  filter: string
  excludeFilter: string
  excludeType: string
  prefix: string
  suffix: string
  dialer: string
  hcEnable: boolean
  hcURL: string
  hcInterval: string
  hcLazy: boolean
  hcTimeout: string
  hcExpected: string
  headers: string
}

export const SET_NAME = '手动节点'

function numText(v: unknown): string {
  const n = num(v)
  return n === null ? '' : String(n)
}

let nextKey = 0
export const newKey = () => ++nextKey

function readNodes(node: YAMLMap, text: string): SetNode[] {
  const payload = node.get('payload', true)
  if (!isSeq(payload)) return []
  return payload.items.flatMap((item, index) => {
    if (!isMap(item)) return []
    let t = ''
    try {
      t = itemText(item, text)
    } catch {
      // Aliases point at anchors elsewhere in the file and cannot stand alone.
    }
    return [{ key: newKey(), text: t, summary: summarize(item), original: { index, text: t } }]
  })
}

export function readForm(
  doc: Doc,
  kind: Kind,
  name: string | null,
  groups: GroupInfo[],
  url: string,
  text: string,
): Form {
  const found = name ? findKeyed(doc, 'proxy-providers', name) : null
  if (!found) {
    const taken = [
      ...keyedItems(doc, 'proxy-providers').map((p) => p.name),
      ...groups.map((g) => g.name),
    ]
    const base = kind === 'http' ? nameFromURL(url) : SET_NAME
    return {
      name: base ? uniqueName(base, taken) : '',
      kind,
      url,
      interval: '86400',
      groups: defaultProviderGroups(groups),
      nodes: [],
      filter: '',
      excludeFilter: '',
      excludeType: '',
      prefix: '',
      suffix: '',
      dialer: '',
      hcEnable: false,
      hcURL: '',
      hcInterval: '',
      hcLazy: true,
      hcTimeout: '',
      hcExpected: '',
      headers: '',
    }
  }
  const n = found.node
  const override = n.get('override', true)
  const hc = n.get('health-check', true)
  const o = isMap(override) ? override : null
  const h = isMap(hc) ? hc : null
  return {
    name: found.name,
    kind: str(n.get('type')) === 'inline' ? 'inline' : 'http',
    url: str(n.get('url')),
    // 0 and no interval both mean Mio's default.
    interval: num(n.get('interval')) ? numText(n.get('interval')) : '',
    groups: groups.filter((g) => g.use.includes(found.name)).map((g) => g.name),
    nodes: readNodes(n, text),
    filter: str(n.get('filter')),
    excludeFilter: str(n.get('exclude-filter')),
    excludeType: str(n.get('exclude-type')),
    prefix: o ? str(o.get('additional-prefix')) : '',
    suffix: o ? str(o.get('additional-suffix')) : '',
    dialer: str(n.get('dialer-proxy')),
    hcEnable: h ? bool(h.get('enable')) : false,
    hcURL: h ? str(h.get('url')) : '',
    hcInterval: h ? numText(h.get('interval')) : '',
    hcLazy: h && h.has('lazy') ? bool(h.get('lazy')) : true,
    hcTimeout: h ? numText(h.get('timeout')) : '',
    hcExpected: h ? str(h.get('expected-status')) : '',
    headers: formatHeaders(value(n, 'header')),
  }
}

export type Errors = Partial<Record<keyof Form, string>>

export function validURL(url: string): boolean {
  return /^https?:\/\/[^\s/]+\S*$/.test(url.trim())
}

export function validate(f: Form, providers: string[], groups: string[]): Errors {
  const e: Errors = {}
  const name = f.name.trim()
  if (!name) e.name = '请填写名称'
  else if (providers.includes(name)) e.name = '已有同名的订阅或节点组'
  else if (groups.includes(name)) e.name = `和策略组「${name}」同名，Mihomo 会报错`
  if (f.kind === 'http' && !validURL(f.url)) e.url = '请填写 http(s) 开头的订阅链接'
  if (f.kind === 'inline' && f.nodes.length === 0) e.nodes = '至少添加一个节点'
  const headers = parseHeaders(f.headers)
  if ('error' in headers) e.headers = headers.error
  for (const key of ['hcInterval', 'hcTimeout'] as const) {
    if (f[key].trim() && !/^\d+$/.test(f[key].trim())) e[key] = '请填写整数'
  }
  return e
}

export function hasAdvanced(f: Form): boolean {
  return Boolean(
    f.filter ||
    f.excludeFilter ||
    f.excludeType ||
    f.prefix ||
    f.suffix ||
    f.dialer ||
    f.hcEnable ||
    f.headers,
  )
}

/** Writes every field of the form except the nodes of a set. */
function writeFields(d: Doc, node: YAMLMap, form: Form, initial: Form) {
  if (form.kind === 'http') {
    const parsed = parseHeaders(form.headers)
    const headers = 'headers' in parsed ? parsed.headers : {}
    const wasFile = str(node.get('type')) === 'file'
    setValue(d, node, 'type', 'http')
    setValue(d, node, 'url', form.url.trim())
    if (wasFile) node.delete('path')
    setValue(d, node, 'interval', form.interval === '' ? undefined : Number(form.interval))
    // Rewriting an unchanged header map would drop its comments.
    if (form.headers !== initial.headers) {
      setValue(d, node, 'header', Object.keys(headers).length > 0 ? headers : undefined)
    }
  } else {
    setValue(d, node, 'type', 'inline')
  }
  setValue(d, node, 'filter', form.filter.trim() || undefined)
  setValue(d, node, 'exclude-filter', form.excludeFilter.trim() || undefined)
  setValue(d, node, 'exclude-type', form.excludeType.trim() || undefined)
  setValue(d, node, 'dialer-proxy', form.dialer || undefined)

  // Only the name affixes are edited here; other override keys stay.
  const override = node.get('override', true)
  let o: YAMLMap | null = isMap(override) ? override : null
  if (!o && (form.prefix || form.suffix)) {
    o = d.createNode({}, { flow: node.flow ?? false }) as YAMLMap
    node.set('override', o)
  }
  if (o) {
    setValue(d, o, 'additional-prefix', form.prefix || undefined)
    setValue(d, o, 'additional-suffix', form.suffix || undefined)
    if (o.items.length === 0) node.delete('override')
  }

  const hc = node.get('health-check', true)
  let h: YAMLMap | null = isMap(hc) ? hc : null
  if (!h && form.hcEnable) {
    h = d.createNode({}, { flow: node.flow ?? false }) as YAMLMap
    node.set('health-check', h)
  }
  if (h) {
    setValue(d, h, 'enable', form.hcEnable)
    setValue(d, h, 'url', form.hcURL.trim() || undefined)
    setValue(d, h, 'interval', form.hcInterval.trim() ? Number(form.hcInterval) : undefined)
    if (!form.hcLazy || h.has('lazy')) setValue(d, h, 'lazy', form.hcLazy)
    setValue(d, h, 'timeout', form.hcTimeout.trim() ? Number(form.hcTimeout) : undefined)
    setValue(d, h, 'expected-status', form.hcExpected.trim() || undefined)
    // A switched-off check with nothing else set is just noise.
    if (!form.hcEnable && h.items.length === 1) node.delete('health-check')
  }
}

/**
 * Writes the nodes of a set. Nodes whose text did not change stay as written,
 * comments and all; new ones follow the list's style, one line each when the
 * list is empty.
 */
function writePayload(d: Doc, node: YAMLMap, nodes: SetNode[], text: string) {
  const old = node.get('payload', true)
  const items = isSeq(old) ? old.items : []
  const flow = items.every((i) => isMap(i) && i.flow)
  const next = nodes.flatMap((n) => {
    const before = n.original ? items[n.original.index] : undefined
    if (isMap(before) && n.text === n.original?.text) {
      let now = ''
      try {
        now = itemText(before, text)
      } catch {
        // An alias: kept as is when its node was not edited.
      }
      if (now === n.text) return [before]
    }
    const checked = checkProxyYAML(n.text)
    if (!('node' in checked)) return []
    checked.node.flow = flow
    return [checked.node]
  })
  if (isSeq(old)) {
    old.items = next
    return
  }
  const seq = d.createNode([]) as YAMLSeq
  seq.items = next
  node.set('payload', seq)
}

/**
 * Saves the form into the config: renames, creates the provider, writes it
 * and sets which groups use it.
 */
export function saveSource(
  d: Doc,
  name: string | null,
  form: Form,
  initial: Form,
  groups: GroupInfo[],
  text: string,
) {
  const finalName = form.name.trim()
  const map = ensureMap(d, 'proxy-providers')
  if (name && name !== finalName) renameProxyProvider(d, name, finalName)
  let node = findKeyed(d, 'proxy-providers', finalName)?.node
  if (!node) {
    // A set lists its nodes on lines of their own.
    const flow =
      form.kind === 'http' &&
      map.items.length > 0 &&
      map.items.every((p) => isMap(p.value) && p.value.flow)
    node = d.createNode({}, { flow }) as YAMLMap
    map.set(finalName, node)
  }
  writeFields(d, node, form, initial)
  if (form.kind === 'inline') writePayload(d, node, form.nodes, text)
  for (const g of namedItems(d, 'proxy-groups')) {
    if (groups.find((x) => x.name === g.name)?.allProviders) continue
    setUse(d, g.node, finalName, form.groups.includes(g.name))
  }
}

/** The provider as it would be saved, for the server to preview. */
export function previewSpec(
  doc: Doc,
  name: string | null,
  form: Form,
  initial: Form,
): Record<string, unknown> {
  const found = name ? findKeyed(doc, 'proxy-providers', name) : null
  const node = found ? (found.node.clone() as YAMLMap) : (doc.createNode({}) as YAMLMap)
  node.delete('payload')
  writeFields(doc, node, form, initial)
  const spec = node.toJSON() as Record<string, unknown>
  if (form.kind === 'inline') {
    spec.payload = form.nodes.flatMap((n) => {
      try {
        const v: unknown = parse(n.text)
        return v && typeof v === 'object' && !Array.isArray(v) ? [v] : []
      } catch {
        return []
      }
    })
  }
  return spec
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
    const text = itemText(node, '')
    return [{ key: newKey(), text, summary: summarize(node) }]
  })
}
