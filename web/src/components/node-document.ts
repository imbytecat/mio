import { isMap, isSeq, parseDocument, stringify, type Document } from 'yaml'
import * as z from 'zod/mini'

export const protocols = {
  vless: 'VLESS',
  vmess: 'VMess',
  trojan: 'Trojan',
  ss: 'Shadowsocks',
  hysteria2: 'Hysteria 2',
  tuic: 'TUIC',
  socks5: 'SOCKS5',
  http: 'HTTP',
}
const options = z.record(z.string(), z.unknown())
const nodeSchema = z.looseObject({
  type: z.string(),
  'dialer-proxy': z.optional(z.string()),
  name: z.nullish(z.union([z.string(), z.number()])),
  server: z.nullish(z.string()),
  port: z.nullish(z.union([z.string(), z.number()])),
  'ws-opts': z.optional(z.looseObject({ headers: z.optional(options) })),
  'grpc-opts': z.optional(options),
  'reality-opts': z.optional(options),
})
export type ProxyNode = z.infer<typeof nodeSchema>
const nodeList = z.array(nodeSchema).check(z.minLength(1))
export type Fields = Record<string, string | number | boolean | undefined>
export function defaults(type: string): Fields {
  if (type === 'vmess') return { type, cipher: 'auto', alterId: 0, uuid: '' }
  if (type === 'vless') return { type, uuid: '' }
  if (type === 'ss') return { type, cipher: 'aes-128-gcm', password: '' }
  return { type }
}
const freshNode = () => ({ name: '', ...defaults('vless'), server: '', port: 443 })
export const initialYaml = stringify({ proxies: [freshNode()] })

type Editable = {
  kind: 'editable'
  document: Document
  collection: 'proxies' | 'list' | 'single'
  nodes: ProxyNode[]
}
type Parsed =
  | Editable
  | { kind: 'invalid'; message: string }
  | { kind: 'raw' }
  | { kind: 'yaml'; message: string }

export function readNodes(text: string): Parsed {
  const trimmed = text.trim()
  if (/^[a-z][\w+.-]*:\/\//im.test(trimmed) || /^[A-Za-z0-9_+/\s-]{20,}={0,2}$/.test(trimmed))
    return { kind: 'raw' }
  const document = parseDocument(trimmed ? text : initialYaml, { merge: true, logLevel: 'error' })
  const error = document.errors[0]
  if (error) {
    const position = error.linePos?.[0]
    const location = position ? `第 ${position.line} 行，第 ${position.col} 列` : 'YAML'
    const reason =
      error.code === 'DUPLICATE_KEY'
        ? '字段重复'
        : error.code === 'MULTIPLE_DOCS'
          ? '只接受一份文档'
          : '请检查缩进、引号或括号'
    return { kind: 'invalid', message: `${location} · ${reason}` }
  }
  const collection = isSeq(document.contents)
    ? 'list'
    : document.has('proxies')
      ? 'proxies'
      : 'single'
  const sequence = collection === 'proxies' ? document.get('proxies', true) : document.contents
  if (isSeq(sequence) && sequence.items.length > 50)
    return { kind: 'yaml', message: '超过 50 个节点，直接编辑 YAML' }
  let value: unknown
  try {
    value = document.toJS({ maxAliasCount: 50 })
  } catch {
    return { kind: 'invalid', message: '请检查 YAML 锚点与别名引用' }
  }
  if (collection === 'proxies' && value && typeof value === 'object' && 'proxies' in value)
    value = value.proxies
  const result = nodeList.safeParse(collection === 'single' ? [value] : value)
  if (!result.success)
    return { kind: 'invalid', message: '请填写含 type 的节点、节点数组或 proxies 列表' }
  if (
    (isSeq(sequence) && !sequence.items.every((n) => isMap(n))) ||
    !result.data.every((node) => Object.hasOwn(protocols, node.type))
  ) {
    return { kind: 'yaml', message: '此配置含表单未覆盖的节点，请直接编辑 YAML' }
  }
  return { kind: 'editable', document, collection, nodes: result.data }
}

// Apply changes to paths inside the original document so comments, unrelated
// config and protocol-specific keys survive the round trip through the form.
export function updateNodes(
  state: Editable,
  action: { index: number; fields: Fields } | { add: true } | { remove: number },
): string {
  const doc = state.document.clone()
  const root = state.collection === 'proxies' ? ['proxies'] : []
  if ('add' in action) {
    if (state.collection === 'single') doc.setIn([], doc.createNode([doc.contents, freshNode()]))
    else doc.addIn(root, doc.createNode(freshNode()))
  } else if ('remove' in action) {
    doc.deleteIn([...root, action.remove])
  } else {
    const prefix = state.collection === 'single' ? [] : [...root, action.index]
    const previous = state.nodes[action.index]?.name
    if (state.collection !== 'single' && previous && 'name' in action.fields) {
      state.nodes.forEach((node, i) => {
        if (node['dialer-proxy'] === String(previous))
          doc.setIn([...root, i, 'dialer-proxy'], action.fields.name ?? '')
      })
    }
    for (const [key, value] of Object.entries(action.fields)) {
      const path = [...prefix, ...key.split('.')]
      if (value === undefined) {
        if (doc.hasIn(path)) doc.deleteIn(path)
        while (path.length > prefix.length + 1) {
          path.pop()
          const parent = doc.getIn(path, true)
          if (!isMap(parent) || parent.items.length) break
          doc.deleteIn(path)
        }
      } else doc.setIn(path, value)
    }
  }
  return doc.toString({ lineWidth: 0 })
}
