import { isMap, isScalar, isSeq, Scalar, type YAMLMap, type YAMLSeq } from 'yaml'

import { readRows, splitRule, withTarget, writeRows } from './rules'
import {
  keyOf,
  keyedItems,
  mapOf,
  namedItems,
  renameKey,
  section,
  seqOf,
  str,
  type Doc,
} from './yaml'

export interface Reference {
  /** Where, in words: "规则 #12", "策略组 节点选择 的成员" … */
  where: string
  path: (string | number)[]
}

function setScalar(node: unknown, to: string): boolean {
  if (!isScalar(node)) return false
  node.value = to
  node.type = Scalar.PLAIN
  return true
}

function eachRuleList(
  doc: Doc,
  fn: (seq: YAMLSeq, label: (i: number) => string, path: (string | number)[]) => void,
) {
  const rules = seqOf(doc, 'rules')
  if (rules) fn(rules, (i) => `规则 #${i + 1}`, ['rules'])
  const sub = mapOf(doc, 'sub-rules')
  for (const pair of sub?.items ?? []) {
    const name = keyOf(pair.key)
    if (isSeq(pair.value)) fn(pair.value, (i) => `子规则 ${name} #${i + 1}`, ['sub-rules', name])
  }
}

const DNS_LISTS = [
  'nameserver',
  'fallback',
  'default-nameserver',
  'proxy-server-nameserver',
  'direct-nameserver',
]

/** DNS servers can be dialed through an outbound with a "#name" suffix. */
function eachNameserver(doc: Doc, fn: (node: Scalar, server: string, outbound: string) => void) {
  const dns = section(doc, 'dns')
  if (!isMap(dns)) return
  const visit = (node: unknown) => {
    if (isScalar(node) && typeof node.value === 'string') {
      const i = node.value.lastIndexOf('#')
      if (i > 0) fn(node, node.value.slice(0, i), node.value.slice(i + 1))
    } else if (isSeq(node)) {
      node.items.forEach(visit)
    }
  }
  for (const key of DNS_LISTS) visit(dns.get(key, true))
  const policy = dns.get('nameserver-policy', true)
  if (isMap(policy)) policy.items.forEach((p) => visit(p.value))
}

/** Nodes inside inline proxy-providers. */
function eachPayloadProxy(doc: Doc, fn: (provider: string, index: number, node: YAMLMap) => void) {
  for (const p of keyedItems(doc, 'proxy-providers')) {
    const payload = p.node.get('payload', true)
    if (!isSeq(payload)) continue
    payload.items.forEach((item, i) => {
      if (isMap(item)) fn(p.name, i, item)
    })
  }
}

/** Places that send traffic to, or dial through, an outbound. */
export function referencesTo(doc: Doc, name: string): Reference[] {
  const out: Reference[] = []
  for (const g of namedItems(doc, 'proxy-groups')) {
    const members = g.node.get('proxies', true)
    if (isSeq(members) && members.items.some((m) => str(m) === name)) {
      out.push({ where: `策略组「${g.name}」的成员`, path: ['proxy-groups', g.index, 'proxies'] })
    }
    if (str(g.node.get('empty-fallback')) === name) {
      out.push({ where: `策略组「${g.name}」的 empty-fallback`, path: ['proxy-groups', g.index] })
    }
  }
  for (const p of namedItems(doc, 'proxies')) {
    if (str(p.node.get('dialer-proxy')) === name) {
      out.push({ where: `节点「${p.name}」的前置代理`, path: ['proxies', p.index] })
    }
  }
  eachPayloadProxy(doc, (provider, i, node) => {
    if (str(node.get('dialer-proxy')) === name) {
      out.push({
        where: `「${provider}」里节点「${str(node.get('name'))}」的前置代理`,
        path: ['proxy-providers', provider, 'payload', i],
      })
    }
  })
  for (const p of keyedItems(doc, 'proxy-providers')) {
    const override = p.node.get('override', true)
    if (
      str(p.node.get('dialer-proxy')) === name ||
      (isMap(override) && str(override.get('dialer-proxy')) === name)
    ) {
      out.push({ where: `代理集合「${p.name}」的前置代理`, path: ['proxy-providers', p.name] })
    }
    if (str(p.node.get('proxy')) === name) {
      out.push({ where: `代理集合「${p.name}」的下载方式`, path: ['proxy-providers', p.name] })
    }
  }
  for (const p of keyedItems(doc, 'rule-providers')) {
    if (str(p.node.get('proxy')) === name) {
      out.push({ where: `规则集合「${p.name}」的下载方式`, path: ['rule-providers', p.name] })
    }
  }
  eachRuleList(doc, (seq, label, path) => {
    seq.items.forEach((item, i) => {
      const parts = splitRule(str(item))
      if (parts.type !== 'SUB-RULE' && parts.target === name)
        out.push({ where: label(i), path: [...path, i] })
    })
  })
  eachNameserver(doc, (_node, server, outbound) => {
    if (outbound === name) out.push({ where: `DNS 服务器 ${server}`, path: ['dns'] })
  })
  return out
}

/** Renames a group or proxy and every reference to it. */
export function renameOutbound(doc: Doc, from: string, to: string) {
  if (from === to) return
  for (const key of ['proxy-groups', 'proxies'] as const) {
    for (const item of namedItems(doc, key)) {
      if (item.name === from && !setScalar(item.node.get('name', true), to))
        item.node.set('name', to)
    }
  }
  for (const g of namedItems(doc, 'proxy-groups')) {
    const members = g.node.get('proxies', true)
    if (isSeq(members)) members.items.forEach((m) => str(m) === from && setScalar(m, to))
    const fallback = g.node.get('empty-fallback', true)
    if (str(fallback) === from) setScalar(fallback, to)
    const selected = g.node.get('default-selected', true)
    if (str(selected) === from) setScalar(selected, to)
  }
  for (const p of namedItems(doc, 'proxies')) {
    const dialer = p.node.get('dialer-proxy', true)
    if (str(dialer) === from) setScalar(dialer, to)
  }
  eachPayloadProxy(doc, (_provider, _i, node) => {
    const dialer = node.get('dialer-proxy', true)
    if (str(dialer) === from) setScalar(dialer, to)
  })
  const retarget = (map: YAMLMap, key: string) => {
    const v = map.get(key, true)
    if (str(v) === from) setScalar(v, to)
  }
  for (const p of keyedItems(doc, 'proxy-providers')) {
    retarget(p.node, 'dialer-proxy')
    retarget(p.node, 'proxy')
    const override = p.node.get('override', true)
    if (isMap(override)) retarget(override, 'dialer-proxy')
  }
  for (const p of keyedItems(doc, 'rule-providers')) retarget(p.node, 'proxy')
  eachRuleList(doc, (seq) => {
    seq.items.forEach((item) => {
      const raw = str(item)
      const parts = splitRule(raw)
      if (parts.type !== 'SUB-RULE' && parts.target === from) setScalar(item, withTarget(raw, to))
    })
  })
  eachNameserver(doc, (node, server, outbound) => {
    if (outbound === from) node.value = `${server}#${to}`
  })
}

/** Points every rule that targets `from` at `to`, used before deleting a group. */
export function retargetRules(doc: Doc, from: string, to: string) {
  eachRuleList(doc, (seq) => {
    seq.items.forEach((item) => {
      const raw = str(item)
      if (splitRule(raw).target === from) setScalar(item, withTarget(raw, to))
    })
  })
}

/** Removes a group or proxy from every member list. */
export function removeMember(doc: Doc, name: string) {
  for (const g of namedItems(doc, 'proxy-groups')) {
    const members = g.node.get('proxies', true)
    if (isSeq(members)) members.items = members.items.filter((m) => str(m) !== name)
  }
}

export function renameProxyProvider(doc: Doc, from: string, to: string) {
  const map = mapOf(doc, 'proxy-providers')
  if (!map || !renameKey(map, from, to)) return
  for (const g of namedItems(doc, 'proxy-groups')) {
    const use = g.node.get('use', true)
    if (isSeq(use)) use.items.forEach((u) => str(u) === from && setScalar(u, to))
  }
}

export function providerUsers(doc: Doc, name: string): string[] {
  return namedItems(doc, 'proxy-groups')
    .filter((g) => {
      const use = g.node.get('use', true)
      return isSeq(use) && use.items.some((u) => str(u) === name)
    })
    .map((g) => g.name)
}

export function removeProviderUse(doc: Doc, name: string) {
  for (const g of namedItems(doc, 'proxy-groups')) {
    const use = g.node.get('use', true)
    if (isSeq(use)) {
      use.items = use.items.filter((u) => str(u) !== name)
      if (use.items.length === 0) g.node.delete('use')
    }
  }
}

const RULE_SET_REF = (name: string) =>
  new RegExp(
    `(^|[(,])(\\s*RULE-SET\\s*,\\s*)${name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}(\\s*)(?=[,)]|$)`,
    'gi',
  )

/** Rule indexes (in `rules`) and sub-rule entries that use a rule-provider. */
export function ruleSetUsers(doc: Doc, name: string): Reference[] {
  const out: Reference[] = []
  eachRuleList(doc, (seq, label, path) => {
    seq.items.forEach((item, i) => {
      if (RULE_SET_REF(name).test(str(item))) out.push({ where: label(i), path: [...path, i] })
    })
  })
  return out
}

export function renameRuleSet(doc: Doc, from: string, to: string) {
  const map = mapOf(doc, 'rule-providers')
  if (!map || !renameKey(map, from, to)) return
  eachRuleList(doc, (seq) => {
    seq.items.forEach((item) => {
      const raw = str(item)
      const next = raw.replace(RULE_SET_REF(from), `$1$2${to}$3`)
      if (next !== raw) setScalar(item, next)
    })
  })
}

/** Removes rules that use the rule-provider directly ("RULE-SET,name,…"), keeping section headers. */
export function removeRuleSetRules(doc: Doc, name: string) {
  eachRuleList(doc, (seq) => {
    const rows = readRows(seq)
    const kept = rows.filter((r) => {
      if (r.kind !== 'rule') return true
      const parts = splitRule(r.raw)
      return !(parts.type === 'RULE-SET' && parts.payload === name)
    })
    if (kept.length !== rows.length) writeRows(seq, kept)
  })
}
