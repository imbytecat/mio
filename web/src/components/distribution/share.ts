import { isCollection, isMap, isScalar, isSeq, visit } from 'yaml'

import { idOf, SLOT } from '@/components/library/model'
import { ruleLines } from '@/components/rulesets/model'
import { splitRule } from '@/lib/rules'
import { ruleSetIdOf } from '@/lib/rulesets'
import type { RuleSet, Source, SourceKind } from '@/lib/types'
import {
  bool,
  edit,
  keyedItems,
  keyOf,
  mapOf,
  namedItems,
  root,
  seqOf,
  setValue,
  str,
  type Doc,
} from '@/lib/yaml'

// A profile goes to someone else's Mio without what is the sender's alone:
// nodes, where subscriptions come from, passwords and keys. Its groups,
// rules and settings go as they are, comments included, and the rule sets
// of the library as what they hold, which the receiver's Mio puts into its
// own library.

/** A provider the receiver points at a source of their own. */
export interface ShareSlot {
  name: string
  /** What it used here, when known. */
  kind: SourceKind | null
}

/** What sharing took out, and what is worth a look before sending. */
export interface ShareReport {
  /** Nodes written into the config, taken out of their groups too. */
  nodes: string[]
  slots: ShareSlot[]
  /** Sets of the rule library written out. */
  ruleSets: string[]
  /** Settings that hold passwords or keys. */
  removed: string[]
  /** What may still be private, or stops working without the nodes. */
  checks: string[]
}

/** Keys of a provider that say where its nodes come from. */
const ORIGIN = ['url', 'path', 'interval', 'header', 'proxy', 'size-limit', 'format', 'payload']

/** Top-level settings with passwords, keys or inbound users, as the dialog names them. */
const SECRETS: [string, string][] = [
  ['secret', 'secret（控制接口密码）'],
  ['authentication', 'authentication（代理的用户名和密码）'],
  ['tls', 'tls（证书和私钥）'],
  ['listeners', 'listeners（入站和它们的密码）'],
  ['ss-config', 'ss-config（入站密码）'],
  ['vmess-config', 'vmess-config（入站密码）'],
  ['tuic-server', 'tuic-server（入站密码）'],
]

/** The profile as it can be shared, or null when its YAML does not parse. */
export function shareable(
  text: string,
  library: Source[] | undefined,
  ruleSets: RuleSet[] | undefined,
): { yaml: string; report: ShareReport } | null {
  const report: ShareReport = { nodes: [], slots: [], ruleSets: [], removed: [], checks: [] }
  const yaml = edit(text, (doc) => {
    dropNodes(doc, report)
    leaveSlots(doc, library, report)
    writeRuleSets(doc, ruleSets, report)
    dropSecrets(doc, report)
    review(doc, report)
  })
  if (yaml === null) return null
  // Links anywhere, comments included, may carry a token.
  yaml.split('\n').forEach((line, i) => {
    for (const [url] of line.matchAll(/\b[a-z][\w+.-]*:\/\/[^\s'"<>,\]}]+/gi)) {
      if (credentialed(url))
        report.checks.push(`第 ${i + 1} 行的链接带参数或账号，确认里面没有令牌`)
    }
  })
  return { yaml, report }
}

function dropNodes(doc: Doc, report: ShareReport) {
  const top = root(doc)
  if (!top.has('proxies')) return
  report.nodes = namedItems(doc, 'proxies')
    .map((n) => n.name)
    .filter(Boolean)
  top.delete('proxies')
  const gone = new Set(report.nodes)
  if (gone.size === 0) return
  for (const g of namedItems(doc, 'proxy-groups')) {
    const list = g.node.get('proxies', true)
    if (!isSeq(list)) continue
    const kept = list.items.filter((item) => !(isScalar(item) && gone.has(String(item.value))))
    if (kept.length === list.items.length) continue
    list.items = kept
    if (kept.length > 0) continue
    g.node.delete('proxies')
    const more = g.node.has('use') || bool(g.node.get('include-all'))
    if (!more && !bool(g.node.get('include-all-providers')))
      report.checks.push(`策略组「${g.name}」只有直接写在配置里的节点，分享后是空的`)
  }
  for (const item of seqOf(doc, 'rules')?.items ?? []) {
    const rule = isScalar(item) ? String(item.value) : ''
    const { target } = splitRule(rule)
    if (gone.has(target)) report.checks.push(`规则「${rule}」用的节点「${target}」分享后就没有了`)
  }
}

function leaveSlots(doc: Doc, library: Source[] | undefined, report: ShareReport) {
  for (const { name, node } of keyedItems(doc, 'proxy-providers')) {
    const type = str(node.get('type'))
    const url = str(node.get('url'))
    const id = type === 'http' ? idOf(url) : null
    const kind: SourceKind | null = id
      ? (library?.find((s) => s.id === id)?.kind ?? null)
      : type === 'inline'
        ? 'nodes'
        : type === 'http' && url !== SLOT
          ? 'subscription'
          : null
    report.slots.push({ name, kind })
    for (const key of ORIGIN) node.delete(key)
    setValue(doc, node, 'type', 'http')
    const at = node.items.findIndex((p) => keyOf(p.key) === 'type')
    node.items.splice(at + 1, 0, doc.createPair('url', SLOT))
  }
}

/**
 * Writes the sets of the rule library out: a list's address, or the rules
 * written by hand, under a comment that names it as the library does.
 */
function writeRuleSets(doc: Doc, library: RuleSet[] | undefined, report: ShareReport) {
  const byId = new Map((library ?? []).map((s) => [s.id, s]))
  const written: string[] = []
  for (const pair of mapOf(doc, 'rule-providers')?.items ?? []) {
    const name = keyOf(pair.key)
    const node = pair.value
    const id =
      isMap(node) && str(node.get('type')) === 'http' ? ruleSetIdOf(str(node.get('url'))) : null
    if (!id) continue
    const set = byId.get(id)
    if (!set) {
      report.checks.push(`规则集合「${name}」在规则库里找不到，朋友收到后要自己补上`)
      continue
    }
    pair.value =
      set.kind === 'remote'
        ? doc.createNode(
            {
              type: 'http',
              behavior: set.behavior,
              url: set.url,
              ...(set.interval ? { interval: set.interval } : {}),
            },
            { flow: true },
          )
        : doc.createNode({
            type: 'inline',
            behavior: set.behavior,
            payload: ruleLines(set.text ?? ''),
          })
    if (isScalar(pair.key)) {
      pair.key.commentBefore = [set.name, set.note]
        .filter(Boolean)
        .map((l) => ` ${l}`)
        .join('\n')
    }
    report.ruleSets.push(set.name)
    if (set.kind === 'manual') written.push(`「${set.name}」`)
  }
  const check = '确认里面没有家里、公司或你自己服务器的地址'
  // A long list goes after the sentence, so the sentence still reads.
  if (written.length > 3)
    report.checks.push(
      `${written.length} 个自己写的规则集合会原样发出去，${check}：${written.join('')}`,
    )
  else if (written.length > 0)
    report.checks.push(`自己写的规则集合${written.join('')}会原样发出去，${check}`)
}

function dropSecrets(doc: Doc, report: ShareReport) {
  const top = root(doc)
  const secret = str(top.get('secret'))
  for (const [key, label] of SECRETS) {
    const v: unknown = top.get(key, true)
    if (!top.delete(key)) continue
    const filled = isCollection(v) ? v.items.length > 0 : isScalar(v) && str(v.value) !== ''
    if (filled) report.removed.push(label)
  }
  const controller = str(top.get('external-controller'))
  if (secret && open(controller))
    report.checks.push(
      `控制接口 ${controller} 对外开放，去掉 secret 后没有密码，提醒对方自己设一个`,
    )
}

/** Whether an address listens beyond this device. */
function open(address: string): boolean {
  if (!address) return false
  const at = address.lastIndexOf(':')
  const host = (at >= 0 ? address.slice(0, at) : address).replace(/^\[|\]$/g, '')
  return !['127.0.0.1', 'localhost', '::1'].includes(host)
}

function review(doc: Doc, report: ShareReport) {
  const dns = mapOf(doc, 'dns')
  if (dns) {
    const seen = new Set<string>()
    visit(dns, {
      Scalar(_, node) {
        const server = typeof node.value === 'string' ? node.value : ''
        const why = privateDNS(server)
        if (!why || seen.has(server)) return
        seen.add(server)
        report.checks.push(`DNS「${server}」${why}`)
      },
    })
  }
  // Templates point localhost at this device; anything else is the sender's.
  const own = (mapOf(doc, 'hosts')?.items ?? [])
    .filter((p) => !loopback(p.value))
    .map((p) => keyOf(p.key))
  if (own.length > 0) {
    const names = own.slice(0, 3).join('、') + (own.length > 3 ? ' 等' : '')
    report.checks.push(
      `hosts 里有 ${own.length} 条自定义解析（${names}），确认没有家里、公司或你自己服务器的地址`,
    )
  }
}

/** Whether a hosts entry points only at this device. */
function loopback(value: unknown): boolean {
  if (isSeq(value)) return value.items.length > 0 && value.items.every(loopback)
  return isScalar(value) && /^(127(\.\d{1,3}){3}|::1|localhost)$/.test(str(value.value))
}

/** Why a DNS server may be the sender's own, or null. */
export function privateDNS(server: string): string | null {
  const [address = '', params = ''] = server.split('#', 2)
  if (/(^|&)ecs=/.test(params)) return '带着 ECS 子网，可能暴露你的大致位置'
  let u: URL
  try {
    u = new URL(address)
  } catch {
    return null
  }
  const personal = /\.(dns\.nextdns\.io|d\.adguard-dns\.com|cloudflare-gateway\.com)$/
  const plainPath = ['', '/', '/dns-query', '/resolve', '/query'].includes(u.pathname)
  if (personal.test(u.hostname) || (/^(https|h3):$/.test(u.protocol) && !plainPath))
    return '可能是你的私人 DNS 地址'
  return null
}

/** Whether a link carries a query or credentials, where tokens usually are. */
function credentialed(url: string): boolean {
  try {
    const u = new URL(url)
    return u.search !== '' || u.username !== '' || u.password !== ''
  } catch {
    return false
  }
}
