import { isCollection, isMap, isScalar, isSeq, visit } from 'yaml'

import { readGroups } from '@/components/groups/model'
import { SLOT } from '@/components/library/model'
import { ruleLines } from '@/components/rulesets/model'
import { isSection, keyedItems, mapOf, namedItems, plainKey, section } from '@/lib/config'
import { letGo, placesIn, usesOf, type Use } from '@/lib/refs'
import { librarySets } from '@/lib/rulesets'
import type { Node, RuleSet } from '@/lib/types'
import { firstFew, quoted, quotedFew } from '@/lib/utils'
import { originsOf, sourcesOf, type Shared } from '@/lib/yaml/anchors'
import { rewrite, root, type Doc } from '@/lib/yaml/doc'
import { keyOf, setValue, str } from '@/lib/yaml/values'

import {
  commentsOut,
  isCredential,
  isCredentialKey,
  isNode,
  isSubscription,
  linkWarning,
  looksRandom,
  withoutLogin,
} from './secrets'

// A profile goes to someone else's Mio without what is the sender's alone:
// nodes, where subscriptions come from, passwords and keys, those in anchors
// included. Its groups, rules and settings go as they are, comments included,
// less the nodes they name, and the rule sets of the library as what they
// hold, which the receiver's Mio puts into its own library.

/** What sharing took out, and what is worth a look before sending. */
export interface ShareReport {
  /** Nodes written into the config, taken out of their groups too. */
  nodes: string[]
  /** Nodes of the library that groups, dialers or fallbacks named, taken out there. */
  named: string[]
  /** Providers the receiver points at sources of their own. */
  slots: string[]
  /** Sets of the rule library written out. */
  ruleSets: string[]
  /** Settings that hold passwords or keys. */
  removed: string[]
  /** What may still be private, or stops working without the nodes. */
  checks: string[]
}

/** Keys of a provider that say where its nodes come from. */
const ORIGIN = ['url', 'path', 'interval', 'header', 'proxy', 'size-limit', 'format', 'payload']

/** Settings at the top of a config that are the sender's alone, and what they hold. */
const SECRETS = new Map([
  ['secret', '控制接口密码'],
  ['authentication', '代理的用户名和密码'],
  ['tls', '证书和私钥'],
  ['listeners', '入站配置及密码'],
  ['ss-config', '入站密码'],
  ['vmess-config', '入站密码'],
  ['tuic-server', '入站密码'],
])

/** Mappings with names for keys, such as those of hosts. */
const NAMED = /^(hosts|(proxy-server-)?nameserver-policy|sub-rules|(proxy|rule)-providers)$/
/** Settings with names for values. */
const NAMES = /^(name|use|proxies|dialer-proxy|proxy|default-selected|empty-fallback)$/
/** Request headers that say nothing about who sends them. */
const PLAIN_HEADER = /^(user-agent|accept(-.+)?|host|referer)$/

/**
 * The profile as it can be shared, or null when its YAML does not parse.
 * `nodes` are those it has, by the names devices get them under.
 */
export function shareable(
  text: string,
  ruleSets: RuleSet[] | undefined,
  nodes: readonly Pick<Node, 'name' | 'provider'>[] = [],
): { yaml: string; report: ShareReport } | null {
  const report: ShareReport = {
    nodes: [],
    named: [],
    slots: [],
    ruleSets: [],
    removed: [],
    checks: [],
  }
  // Written anew, so that nothing gets out that only the text has.
  const yaml = rewrite(text, (doc, shared) => {
    const sources = new Set<unknown>()
    const own = nodes.filter((n) => n.provider === '')
    dropNodes(doc, shared, sources, own, report)
    leaveSlots(doc, shared, sources, report)
    const unlocked = dropPrivate(doc, shared, sources, report)
    dropNames(doc, shared, new Set([...report.nodes, ...nodes.map((n) => n.name)]), report)
    writeRuleSets(doc, ruleSets, report)
    review(doc, unlocked, report)
  })
  if (yaml === null) return null
  reviewLines(yaml, report)
  return { yaml, report }
}

/**
 * Collects something taken out, and what it was made of, as that says the
 * same. Texts count when they are private themselves, unlike a cipher that
 * nodes have in common.
 */
function addSources(to: Set<unknown>, shared: Shared, node: unknown, secret = true) {
  if (!isScalar(node) || secret) to.add(node)
  for (const source of sourcesOf(shared, node)) {
    if (to.has(source) || (isScalar(source) && !secret)) continue
    to.add(source)
    addSources(to, shared, source, secret)
  }
  if (isSeq(node)) for (const item of node.items) addSources(to, shared, item, secret)
  if (!isMap(node)) return
  for (const { key, value } of node.items) {
    const name = plainKey(key)
    addSources(to, shared, value, name === 'server' || isCredentialKey(name))
  }
}

/** Takes out the nodes written into the config. Only the server knows the names of its links. */
function dropNodes(
  doc: Doc,
  shared: Shared,
  sources: Set<unknown>,
  own: readonly Pick<Node, 'name'>[],
  report: ShareReport,
) {
  const top = root(doc)
  const names = [...namedItems(doc, 'proxies'), ...own].map((n) => n.name)
  report.nodes = [...new Set(names.filter(Boolean))]
  addSources(sources, shared, top.get('proxies', true))
  top.delete('proxies')
}

/** Leaves of every provider its name and how the profile uses it. */
function leaveSlots(doc: Doc, shared: Shared, sources: Set<unknown>, report: ShareReport) {
  const providers = keyedItems(doc, 'proxy-providers')
  for (const { node } of providers) {
    for (const map of [node, ...sourcesOf(shared, node)]) {
      if (!isMap(map)) continue
      for (const key of ['url', 'header', 'payload'])
        addSources(sources, shared, map.get(key, true))
      for (const key of ORIGIN) map.delete(key)
    }
  }
  for (const { name, node } of providers) {
    report.slots.push(name)
    setValue(doc, node, 'type', 'http')
    const at = node.items.findIndex((p) => keyOf(p.key) === 'type')
    node.items.splice(at + 1, 0, doc.createPair('url', SLOT))
  }
}

/** Whether a value goes, by the keys down to it. */
type Judge = (value: unknown, path: readonly string[]) => boolean

/**
 * Takes what goes out of a value, and what that leaves empty. True when the
 * value goes itself. The items of a list have the path of the list.
 */
function prune(value: unknown, goes: Judge, path: string[] = []): boolean {
  if (goes(value, path)) return true
  if (!isCollection(value) || value.items.length === 0) return false
  if (isMap(value))
    value.items = value.items.filter((p) => !prune(p.value, goes, [...path, keyOf(p.key)]))
  else value.items = value.items.filter((item) => !prune(item, goes, path))
  return value.items.length === 0
}

/**
 * Takes out what is private for certain, wherever it is and whatever the
 * block around it is called. Reports whether the control interface lost its
 * password.
 */
function dropPrivate(
  doc: Doc,
  shared: Shared,
  sources: Set<unknown>,
  report: ShareReport,
): boolean {
  const removed = new Set<string>()
  const checks = new Set<string>()

  const goes: Judge = (value, path) => {
    const [top = ''] = path
    const key = path.at(-1) ?? ''
    const parent = plainKey(path.at(-2) ?? '')
    const name = NAMED.test(parent) ? '' : plainKey(key)
    const where = path.length > 1 ? `${top} 中的 ${key}` : key
    const lose = (what = where) => {
      addSources(sources, shared, value)
      removed.add(what)
      return true
    }

    // Something taken out was made of it. What a setting of the config holds
    // is looked at one by one.
    if (sources.has(value)) {
      if (!isSection(top)) return true
      if (isScalar(value)) return lose()
    }
    // It says again what went somewhere else.
    if (originsOf(shared, value).some((origin) => sources.has(origin))) return lose()
    const secret = path.length === 1 && SECRETS.get(name)
    // An empty setting is not news.
    if (secret) return isBlank(value) || lose(`${where}（${secret}）`)
    if (isCredential(name, value)) return lose()

    if (isMap(value) && !isSection(top)) {
      if (isNode(value)) return lose(`${where}（节点）`)
      if (isSubscription(value)) return lose(`${where}（订阅地址）`)
    }
    if (isScalar(value)) {
      const text = str(value)
      const header = /^headers?$/.test(parent)
      if (withoutLogin(text) !== text) {
        value.value = withoutLogin(text)
        removed.add(`${where}（账号和密码）`)
      } else if (header ? !PLAIN_HEADER.test(name) : !NAMES.test(name) && looksRandom(text)) {
        checks.add(`${where} 可能是令牌或密钥，请检查`)
      }
    }
    return false
  }

  const locked = !isBlank(section(doc, 'secret'))
  // Anchors come before what is made of them, so finding more takes another look.
  let known: number
  do {
    known = sources.size
    prune(root(doc), goes)
  } while (sources.size > known)
  report.removed.push(...removed)
  report.checks.push(...checks)
  return locked
}

const isBlank = (value: unknown) =>
  isCollection(value) ? value.items.length === 0 : str(value) === ''

/** Takes the names of what is gone out of all that chooses from it or goes through it. */
function dropNames(doc: Doc, shared: Shared, gone: ReadonlySet<string>, report: ShareReport) {
  const uses = usesOf(doc).filter(({ name }) => gone.has(name))
  const place = placesIn(doc)
  /** The rules that send traffic to a node that is gone, by its name. */
  const rules = new Map<string, Set<string>>()
  const named = new Set<string>()
  const checks = new Set<string>()
  const others: Use[] = []
  for (const use of uses) {
    const { name, as, node } = use
    // The receiver chooses another outbound for these.
    if (as === 'rule') {
      rules.set(name, (rules.get(name) ?? new Set()).add(str(node)))
      continue
    }
    others.push(use)
    if (!report.nodes.includes(name)) named.add(name)
    if (as === 'way') checks.add(`${place(use)}「${name}」已从分享副本中移除`)
    if (as === 'server') checks.add(`DNS「${str(node)}」的出站「${name}」已从分享副本中移除`)
    if (as === 'network')
      checks.add(`节点「${name}」所在网络的 DNS「${str(node)}」已从分享副本中移除`)
  }

  const chosen = new Set(
    readGroups(doc)
      .filter((g) => g.proxies.length > 0)
      .map((g) => g.node),
  )
  letGo(doc, shared, others)
  // Groups first: what is left of them matters most.
  for (const { node, name, proxies, use, all } of readGroups(doc))
    if (chosen.has(node) && !all && proxies.length + use.length === 0)
      report.checks.push(`策略组「${name}」在分享副本中无可用成员`)
  report.named = [...named]
  report.checks.push(...checks)
  for (const [node, lines] of rules)
    report.checks.push(
      `规则引用的节点「${node}」未包含在分享副本中：${quotedFew([...lines], '条')}`,
    )
}

/**
 * Writes the sets of the rule library out: a list's address, or the rules
 * written by hand, with the name and note they have in the library.
 */
function writeRuleSets(doc: Doc, library: RuleSet[] | undefined, report: ShareReport) {
  const byId = new Map((library ?? []).map((s) => [s.id, s]))
  const used = librarySets(doc)
  const written: string[] = []
  for (const pair of mapOf(doc, 'rule-providers')?.items ?? []) {
    const name = keyOf(pair.key)
    const id = used.get(name)
    if (!id) continue
    const set = byId.get(id)
    if (!set) {
      report.checks.push(`规则集「${name}」不存在，接收方需手动补充`)
      continue
    }
    const about = {
      ...(set.name !== name ? { name: set.name } : {}),
      ...(set.note ? { note: set.note } : {}),
    }
    pair.value =
      set.kind === 'remote'
        ? doc.createNode(
            {
              ...about,
              type: 'http',
              url: withoutLogin(set.url ?? ''),
              ...(set.interval ? { interval: set.interval } : {}),
            },
            { flow: true },
          )
        : doc.createNode({
            ...about,
            type: 'inline',
            payload: ruleLines(set.text ?? ''),
          })
    report.ruleSets.push(set.name)
    if (set.url && withoutLogin(set.url) !== set.url)
      report.removed.push(`规则集「${set.name}」链接（账号和密码）`)
    if (set.kind === 'manual') written.push(set.name)
  }
  const check = '请检查是否包含内网或私人服务器地址'
  // A long list goes after the sentence, so the sentence still reads.
  if (written.length > 3)
    report.checks.push(`${written.length} 个自定义规则集将完整导出，${check}：${quoted(written)}`)
  else if (written.length > 0)
    report.checks.push(`自定义规则集${quoted(written)}将完整导出，${check}`)
}

/** The addresses of this device for itself. */
const LOOPBACK = /^(127(\.\d{1,3}){3}|::1|localhost)$/

/** Whether an address listens beyond this device. */
function open(address: string): boolean {
  if (!address) return false
  const at = address.lastIndexOf(':')
  const host = (at >= 0 ? address.slice(0, at) : address).replace(/^\[|\]$/g, '')
  return !LOOPBACK.test(host)
}

/** Finds what is worth a look: an open control interface, personal DNS servers and hosts. */
function review(doc: Doc, unlocked: boolean, report: ShareReport) {
  const controller = str(section(doc, 'external-controller'))
  if (unlocked && open(controller))
    report.checks.push(`控制接口 ${controller} 对外开放，副本已移除访问密钥，接收方需重新设置`)
  const servers = new Set<string>()
  const dns = section(doc, 'dns')
  if (dns)
    visit(dns, {
      Scalar(_, node) {
        const why = privateDNS(str(node))
        if (why) servers.add(`DNS「${str(node)}」${why}`)
      },
    })
  report.checks.push(...servers)
  // Templates point localhost at this device; anything else is the sender's.
  const hosts = (mapOf(doc, 'hosts')?.items ?? []).filter(({ value }) => !loopback(value))
  if (hosts.length > 0) {
    const names = firstFew(
      hosts.map(({ key }) => keyOf(key)),
      '个域名',
    )
    report.checks.push(`Hosts 自定义了 ${names} 的解析，请检查是否包含内网或私人服务器地址`)
  }
}

/** Whether a hosts entry points only at this device. */
function loopback(value: unknown): boolean {
  if (isSeq(value)) return value.items.length > 0 && value.items.every(loopback)
  return isScalar(value) && LOOPBACK.test(str(value))
}

/** Why a DNS server may be the sender's own, or null. */
export function privateDNS(server: string): string | null {
  const [address = '', params = ''] = server.split('#', 2)
  if (/(^|&)ecs=/.test(params)) return '包含 ECS 子网信息，可能泄露大致位置'
  let u: URL
  try {
    u = new URL(address)
  } catch {
    return null
  }
  const personal = /\.(dns\.nextdns\.io|d\.adguard-dns\.com|cloudflare-gateway\.com)$/
  const plainPath = ['', '/', '/dns-query', '/resolve', '/query'].includes(u.pathname)
  if (personal.test(u.hostname) || (/^(https|h3):$/.test(u.protocol) && !plainPath))
    return '可能包含私人 DNS 标识'
  return null
}

/** Finds links and comments that may still tell. Lines with the same trouble share a check. */
function reviewLines(yaml: string, report: ShareReport) {
  const lines = new Map<string, number[]>()
  yaml.split('\n').forEach((line, i) => {
    const links = line.match(/\b[a-z][\w+.-]*:\/\/[^\s'"<>,\]}]+/gi) ?? []
    const reasons = new Set(links.map(linkWarning))
    if (commentsOut(line)) reasons.add('的注释可能包含密码或密钥，请检查')
    for (const why of reasons) if (why) lines.set(why, [...(lines.get(why) ?? []), i + 1])
  })
  for (const [why, at] of lines) report.checks.push(`第 ${at.join('、')} 行${why}`)
}
