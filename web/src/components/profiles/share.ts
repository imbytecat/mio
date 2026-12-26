import { isCollection, isMap, isScalar, isSeq, visit, type YAMLMap } from 'yaml'

import { SLOT } from '@/components/library/model'
import { ruleLines } from '@/components/rulesets/model'
import {
  CLIENT_SECTIONS,
  CLIENTS,
  plainKey,
  keyedItems,
  mapOf,
  namedItems,
  rewrite,
  section,
} from '@/lib/config'
import { SECTIONS, serverNode, serverOutbound, withOutbound } from '@/lib/refs'
import { splitRule } from '@/lib/rules'
import { librarySets } from '@/lib/rulesets'
import type { Node, RuleSet } from '@/lib/types'
import { firstFew, quoted, quotedFew } from '@/lib/utils'
import { anchorOf, originsOf, sourcesOf, type Shared } from '@/lib/yaml/anchors'
import { root, type Doc } from '@/lib/yaml/doc'
import { bool, keyOf, setValue, str, strList } from '@/lib/yaml/values'

import {
  commentsOut,
  holdsCredential,
  isCredential,
  isCredentialKey,
  isNode,
  isSubscription,
  linkWarning,
  looksRandom,
  withoutLogin,
} from './secrets'

// A profile goes to someone else's Mio without what is the sender's alone:
// nodes, where subscriptions come from, passwords and keys, those in
// anchors and in the settings of a single client included. Its groups, rules
// and settings go as they are, comments included, less the nodes they name,
// and the rule sets of the library as what they hold, which the receiver's
// Mio puts into its own library.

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

/**
 * What a setting of a client holds that is the sender's alone. It is in the client's part of the
 * config, or at the top of one that Mio has not tidied up.
 */
function secretAt(path: readonly string[], name: string): string | undefined {
  const own = CLIENTS.filter((client) => client.id === path[0])
  if (path.length !== own.length + 1) return undefined
  return (own.length > 0 ? own : CLIENTS).map((c) => c.secrets.get(name)).find(Boolean)
}

// What settings mean, whichever client they are for; see plainKey.

/** Lists whose entries are of no use without the credentials in them. */
const ENTRIES = /^(proxies|outbounds|endpoints|inbounds)$/
/** Mappings with names for keys, such as those of hosts, and lists that may be written as one. */
const NAMED =
  /^(hosts|predefined|(proxy-server-)?nameserver-policy|sub-rules|(proxy|rule)-providers|proxies|proxy-groups|outbounds|endpoints|inbounds|servers)$/
/** Settings with names for values. */
const NAMES = /^(name|tag|use|proxies|outbounds?|final|(.+-)?detour|dialer-proxy)$/
/** What groups choose from, except for providers. */
const MEMBERS = /^(proxies|outbounds)$/
/** What a node or a download goes through. */
const DIALER = /^(dialer-proxy|proxy|(.+-)?detour)$/
/** What a group picks. */
const CHOICE = /^(empty-fallback|default-selected|default)$/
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
    const { subscriptions, unlocked } = dropPrivate(doc, shared, sources, report)
    const gone = new Set([...report.nodes, ...nodes.map((n) => n.name)])
    dropNames(doc, gone, subscriptions, report)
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

/** Whether a value goes, by the keys down to it and the list or mapping it is in. */
type Judge = (value: unknown, path: readonly string[], inside: unknown) => boolean

/**
 * Takes what goes out of a value, and what that leaves empty. True when the
 * value goes itself. The items of a list have the path of the list.
 */
function prune(value: unknown, goes: Judge, path: string[] = [], inside: unknown = null): boolean {
  if (goes(value, path, inside)) return true
  if (!isCollection(value) || value.items.length === 0) return false
  if (isMap(value))
    value.items = value.items.filter((p) => !prune(p.value, goes, [...path, keyOf(p.key)], value))
  else value.items = value.items.filter((item) => !prune(item, goes, path, value))
  return value.items.length === 0
}

/** What an entry of a list is called, in Mihomo or in sing-box. */
const nameOf = (map: YAMLMap) => str(map.get('name')) || str(map.get('tag'))

/**
 * Takes out what is private for certain, wherever it is and whatever the
 * block around it is called. Returns the names of the subscriptions among
 * it, and whether a control interface lost its password.
 */
function dropPrivate(doc: Doc, shared: Shared, sources: Set<unknown>, report: ShareReport) {
  const nodes = new Set(report.nodes)
  const removed = new Set<string>()
  const checks = new Set<string>()
  const subscriptions = new Set<string>()
  let unlocked = false

  const goes: Judge = (value, path) => {
    const [section = ''] = path
    const key = path.at(-1) ?? ''
    const parent = plainKey(path.at(-2) ?? '')
    const name = NAMED.test(parent) ? '' : plainKey(key)
    const where = path.length > 1 ? `${section} 中的 ${key}` : key
    const lose = (what = where) => {
      addSources(sources, shared, value)
      removed.add(what)
      return true
    }

    if (sources.has(value) && !SECTIONS.has(section)) return true
    // It says again what went somewhere else.
    if (originsOf(shared, value).some((origin) => sources.has(origin))) return lose()
    const filled = isCollection(value) ? value.items.length > 0 : str(value) !== ''
    if (name === 'secret' && filled) unlocked = true
    const secret = secretAt(path, name)
    // An empty setting is not news.
    if (secret) return filled ? lose(`${where}（${secret}）`) : true
    if (isCredential(name, value)) return lose()

    if (isMap(value)) {
      if (isNode(value) || (ENTRIES.test(name) && holdsCredential(value))) {
        const node = nameOf(value)
        if (!node || name === 'inbounds') return lose()
        addSources(sources, shared, value)
        nodes.add(node)
        return true
      }
      if (!SECTIONS.has(section) && isSubscription(value)) {
        subscriptions.add(key)
        return lose(`${where}（订阅地址）`)
      }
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

  // Anchors come before what is made of them, so finding more takes another look.
  let known: number
  do {
    known = sources.size
    prune(root(doc), goes)
  } while (sources.size > known)

  report.nodes = [...nodes]
  report.removed.push(...removed)
  report.checks.push(...checks)
  for (const slot of report.slots) subscriptions.delete(slot)
  return { subscriptions, unlocked }
}

/** The text of a rule in a line, which may have more to say about it. */
const lineOf = (value: unknown, inside: unknown) =>
  isMap(value) ? str(value.get('rule')) : isSeq(inside) ? str(value) : ''

/** Where a rule sends traffic: one in a line, one of sing-box, or its final one. */
function outboundOf(value: unknown, key: string, inside: unknown): string {
  const line = lineOf(value, inside)
  if (line) return splitRule(line).outbound
  if (isMap(value)) return str(value.get('outbound'))
  return key === 'final' ? str(value) : ''
}

/**
 * The nodes that something of sing-box is no use without: the DNS server of the
 * network they are in, or a rule for what is there.
 */
const networksOf = (map: YAMLMap) =>
  ['endpoint', 'preferred_by'].flatMap((key) => strList(map.get(key, true)))

const ruleLost = (section: string, node: string) =>
  `${section} 中引用节点「${node}」的规则已从分享副本中移除`

const networkLost = (node: string, server: string) =>
  `节点「${node}」所在网络的 DNS「${server}」已从分享副本中移除`

/** Takes the names of what is gone out of all that chooses from it or goes through it. */
function dropNames(
  doc: Doc,
  gone: ReadonlySet<string>,
  subscriptions: ReadonlySet<string>,
  report: ShareReport,
) {
  const named = new Set<string>()
  const checks = new Set<string>()
  /** The rules of the profile that send traffic to a node that is gone. */
  const rules = new Map<string, Set<string>>()
  const isGone = (key: string, name: string) =>
    key === 'use'
      ? subscriptions.has(name)
      : (MEMBERS.test(key) || key === 'preferred-by') && gone.has(name)

  /** Whether a group chose only from what is gone. */
  const isEmptied = (group: YAMLMap) => {
    if (bool(group.get('include-all'))) return false
    const members = group.items.flatMap(({ key, value }) => {
      const name = plainKey(key)
      if (!isSeq(value) || !(name === 'use' || MEMBERS.test(name))) return []
      return value.items.map((item) => isGone(name, str(item)))
    })
    return members.length > 0 && members.every(Boolean)
  }

  const goes: Judge = (value, path, inside) => {
    const [section = ''] = path
    const key = plainKey(path.at(-1) ?? '')
    const text = str(value)

    const to = outboundOf(value, key, inside)
    if (gone.has(to)) {
      // Mio has the receiver choose another outbound for rules of the
      // profile, but a client does not even start with one of its own.
      const line = lineOf(value, inside)
      if (line && !CLIENT_SECTIONS.includes(section)) {
        rules.set(to, (rules.get(to) ?? new Set()).add(line))
        return false
      }
      named.add(to)
      checks.add(ruleLost(section, to))
      return true
    }

    if (isMap(value)) {
      const networks = networksOf(value)
      const [node = ''] = networks
      if (networks.length > 0 && networks.every((name) => gone.has(name))) {
        for (const name of networks) named.add(name)
        checks.add(
          value.has('endpoint') ? networkLost(node, nameOf(value)) : ruleLost(section, node),
        )
        return true
      }
      if (nameOf(value) && isEmptied(value))
        checks.add(`策略组「${nameOf(value)}」在分享副本中无可用成员`)
    }
    if (!isScalar(value)) return false

    // Anchors apart from the sections of the profile may be called anything.
    const apart = !SECTIONS.has(section) && Boolean(anchorOf(value) ?? anchorOf(inside))
    if (isGone(key, text) || (apart && (gone.has(text) || subscriptions.has(text)))) {
      named.add(text)
      return true
    }
    if (gone.has(text) && (DIALER.test(key) || CHOICE.test(key))) {
      named.add(text)
      if (DIALER.test(key)) {
        const holders = path.slice(0, -1).filter((k) => k !== 'override')
        const holder = (isMap(inside) && nameOf(inside)) || holders.at(-1)
        checks.add(`「${holder}」的前置代理「${text}」已从分享副本中移除`)
      }
      return true
    }
    if (!apart && !path.some((k) => /^dns$|nameserver/.test(k))) return false
    const node = serverNode(text)
    if (gone.has(node)) {
      named.add(node)
      checks.add(networkLost(node, text))
      return true
    }
    const outbound = serverOutbound(text)
    if (gone.has(outbound)) {
      value.value = withOutbound(text, '')
      named.add(outbound)
      checks.add(`DNS「${text}」的出站「${outbound}」已从分享副本中移除`)
    }
    return false
  }

  // Groups first: what is left of them matters most.
  prune(section(doc, 'proxy-groups'), goes, ['proxy-groups'])
  prune(root(doc), goes)
  report.named = [...named].filter((n) => gone.has(n) && !report.nodes.includes(n))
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

/** Finds what is worth a look: open control interfaces, personal DNS servers and hosts. */
function review(doc: Doc, unlocked: boolean, report: ShareReport) {
  const controllers = new Set<string>()
  const servers = new Set<string>()
  const hosts = new Set<string>()
  const look = (server: string) => {
    const why = privateDNS(server)
    if (why) servers.add(`DNS「${server}」${why}`)
  }
  visit(doc, {
    Pair(_, { key, value }) {
      const name = plainKey(key)
      const address = str(value)
      if (unlocked && name === 'external-controller' && open(address))
        controllers.add(`控制接口 ${address} 对外开放，副本已移除访问密钥，接收方需重新设置`)
      if (!isMap(value)) return
      if (name === 'dns') {
        visit(value, {
          Scalar: (__, node) => look(str(node)),
          // sing-box writes the parts of an address apart.
          Map: (__, map) =>
            look(`${str(map.get('type'))}://${str(map.get('server'))}${str(map.get('path'))}`),
        })
      }
      // Templates point localhost at this device; anything else is the sender's.
      if (name === 'hosts' || name === 'predefined')
        for (const p of value.items) if (!loopback(p.value)) hosts.add(keyOf(p.key))
    },
  })
  report.checks.push(...controllers, ...servers)
  if (hosts.size > 0) {
    const names = firstFew([...hosts], '个域名')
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
