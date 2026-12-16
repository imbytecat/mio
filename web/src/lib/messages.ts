// Convert only where the UI's editable values differ from the wire format.
import type { Message, MessageInitShape } from '@bufbuild/protobuf'
import { Code, ConnectError } from '@connectrpc/connect'

import * as config from '@/gen/mio/v1/config_pb'
import type * as geo from '@/gen/mio/v1/geo_pb'
import type * as profiles from '@/gen/mio/v1/profile_pb'
import * as rules from '@/gen/mio/v1/rule_set_pb'
import * as auth from '@/gen/mio/v1/session_pb'
import * as sources from '@/gen/mio/v1/source_pb'
import * as subscription from '@/gen/mio/v1/subscription_pb'
import * as system from '@/gen/mio/v1/system_pb'

import type {
  Behavior,
  BrowserSession,
  ClientInfo,
  Diagnostic,
  FlagMode,
  GeoDatabase,
  Inspection,
  Link,
  LogLevel,
  LogPage,
  Node,
  PreviewNode,
  Profile,
  ProfileInfo,
  Resolution,
  RuleSet,
  RuleSetKind,
  RuleSetSpec,
  RuleSetView,
  Source,
  SourceKind,
  SourcePreview,
  SourceSpec,
  SourceState,
  SystemInfo,
  VersionInfo,
  Visit,
} from './types'

function malformed(): never {
  throw new ConnectError('服务器返回的数据不完整，请刷新页面', Code.DataLoss)
}

export function required<T>(value: T | undefined): T {
  return value ?? malformed()
}

// Keep protobuf runtime fields out of form equality, drafts and exports.
export function fields<T extends Message>({ $typeName: _name, $unknown: _unknown, ...value }: T) {
  return value
}

export function safeNumber(n: bigint): number {
  const value = Number(n)
  if (!Number.isSafeInteger(value)) malformed()
  return value
}

function enumKey<K extends string>(values: Record<K, number>, value: number): K {
  for (const key in values) if (values[key] === value) return key
  return malformed()
}

function mapValues<T, U>(values: Record<string, T>, convert: (v: T) => U): Record<string, U> {
  return Object.fromEntries(Object.entries(values).map(([key, value]) => [key, convert(value)]))
}

const devices = {
  unknown: auth.DeviceType.UNSPECIFIED,
  desktop: auth.DeviceType.DESKTOP,
  mobile: auth.DeviceType.MOBILE,
  tablet: auth.DeviceType.TABLET,
  bot: auth.DeviceType.BOT,
}
function clientInfo(info: auth.ClientInfo): ClientInfo {
  return { name: info.name, version: info.version, os: info.os, type: enumKey(devices, info.type) }
}
export function session(s: auth.BrowserSession): BrowserSession {
  return {
    id: s.id,
    client: clientInfo(required(s.client)),
    current: s.current,
    created: Number(s.created),
    lastActive: Number(s.lastActive),
    expires: Number(s.expires),
  }
}
export function systemInfo(info: system.GetSystemInfoResponse): SystemInfo {
  const { channel, deployment, started, uptimeSeconds, heapBytes, dbBytes, ...rest } = fields(info)
  return {
    ...rest,
    channel: enumKey(
      {
        stable: system.ReleaseChannel.STABLE,
        prerelease: system.ReleaseChannel.PRERELEASE,
        development: system.ReleaseChannel.DEVELOPMENT,
      },
      channel,
    ),
    deployment: enumKey(
      { binary: system.Deployment.BINARY, docker: system.Deployment.DOCKER },
      deployment,
    ),
    started: Number(started),
    uptime: Number(uptimeSeconds),
    heapBytes: Number(heapBytes),
    dbBytes: Number(dbBytes),
  }
}

const levels = {
  debug: system.LogLevel.DEBUG,
  info: system.LogLevel.INFO,
  warn: system.LogLevel.WARN,
  error: system.LogLevel.ERROR,
} satisfies Record<LogLevel, system.LogLevel>
export function logPage(page: system.ListLogsResponse | system.WatchLogsResponse): LogPage {
  return {
    level: enumKey(levels, page.level),
    entries: page.entries.map((e) => ({
      seq: safeNumber(e.seq),
      time: Number(e.time),
      level: enumKey(levels, e.level),
      msg: e.msg,
      attrs: e.attrs.map(fields),
    })),
  }
}

export function versionInfo(v: profiles.VersionInfo): VersionInfo {
  return {
    id: safeNumber(v.id),
    number: v.number,
    note: v.note,
    created: Number(v.created),
    size: Number(v.size),
  }
}
export function profileInfo(p: profiles.ProfileInfo): ProfileInfo {
  return {
    ...fields(p),
    draftRev: safeNumber(p.draftRev),
    created: Number(p.created),
    updated: Number(p.updated),
    published: p.published ? versionInfo(p.published) : null,
  }
}
export function profile(p: profiles.Profile): Profile {
  return { ...profileInfo(required(p.info)), draft: p.draft, publishedBody: p.publishedBody }
}
export function visit(v: subscription.Visit): Visit {
  return {
    ...fields(v),
    at: Number(v.at),
    client: clientInfo(required(v.client)),
    kind: enumKey(
      { config: subscription.VisitKind.CONFIG, geo: subscription.VisitKind.GEO },
      v.kind,
    ),
  }
}
export function link(l: subscription.SubscriptionLink): Link {
  const { lastVisit, ...rest } = fields(l)
  return {
    ...rest,
    created: Number(l.created),
    lastUsed: Number(l.lastUsed),
    uses: Number(l.uses),
    ...(lastVisit ? { lastVisit: visit(lastVisit) } : {}),
  }
}

const statuses = {
  ok: sources.SourceStatus.OK,
  stale: sources.SourceStatus.STALE,
  pending: sources.SourceStatus.PENDING,
  error: sources.SourceStatus.ERROR,
  local: sources.SourceStatus.LOCAL,
}
function state(s: sources.SourceState): SourceState {
  const { usage, status, fetched, total, error, ...rest } = fields(s)
  return {
    ...rest,
    status: enumKey(statuses, status),
    fetched: Number(fetched),
    ...(total ? { total } : {}),
    ...(error ? { error } : {}),
    ...(usage
      ? {
          usage: {
            upload: Number(usage.upload),
            download: Number(usage.download),
            total: Number(usage.total),
            expire: Number(usage.expire),
          },
        }
      : {}),
  }
}
const sourceKinds = {
  subscription: sources.SourceKind.SUBSCRIPTION,
  nodes: sources.SourceKind.NODES,
} satisfies Record<SourceKind, sources.SourceKind>
const flags = { add: sources.FlagMode.ADD, remove: sources.FlagMode.REMOVE } satisfies Record<
  FlagMode,
  sources.FlagMode
>

export function sourceInput(spec: SourceSpec): MessageInitShape<typeof sources.SourceSpecSchema> {
  const { kind, header, interval, flag, ...rest } = spec
  return {
    ...rest,
    kind: sourceKinds[kind],
    header: mapValues(header ?? {}, (values) => ({ values })),
    intervalSeconds: interval ?? 0,
    flag: flag ? flags[flag] : sources.FlagMode.UNSPECIFIED,
  }
}

export function source(item: sources.Source): Source {
  const spec = required(item.spec)
  const out: Source = {
    id: item.id,
    created: Number(item.created),
    updated: Number(item.updated),
    users: item.users,
    state: state(required(item.state)),
    name: spec.name,
    kind: enumKey(sourceKinds, spec.kind),
  }
  for (const k of [
    'url',
    'proxy',
    'nodes',
    'filter',
    'excludeFilter',
    'excludeType',
    'prefix',
    'suffix',
  ] as const) {
    if (spec[k]) out[k] = spec[k]
  }
  if (spec.intervalSeconds) out.interval = spec.intervalSeconds
  if (spec.flag) out.flag = enumKey(flags, spec.flag)
  if (spec.rename.length) out.rename = spec.rename.map(fields)
  if (Object.keys(spec.header).length) out.header = mapValues(spec.header, (h) => h.values)
  if (Object.keys(spec.set).length) out.set = spec.set
  return out
}

const drops = {
  type: sources.DropReason.TYPE,
  exclude: sources.DropReason.EXCLUDE,
  filter: sources.DropReason.FILTER,
  duplicate: sources.DropReason.DUPLICATE,
}
function node(n: sources.Node): Node {
  const { original, ...rest } = fields(n)
  return { ...rest, ...(original ? { original } : {}) }
}
function previewNode(row: sources.PreviewNode): PreviewNode {
  return {
    ...node(required(row.node)),
    index: row.index,
    ...(row.dropped ? { dropped: enumKey(drops, row.dropped) } : {}),
  }
}
export function sourcePreview(view: sources.PreviewSourceResponse): SourcePreview {
  return {
    state: state(required(view.state)),
    nodes: view.nodes.map(previewNode),
    skipped: view.skipped.map(fields),
  }
}

const ruleKinds = {
  remote: rules.RuleSetKind.REMOTE,
  manual: rules.RuleSetKind.MANUAL,
} satisfies Record<RuleSetKind, rules.RuleSetKind>
const behaviors = {
  domain: rules.RuleBehavior.DOMAIN,
  ipcidr: rules.RuleBehavior.IPCIDR,
  classical: rules.RuleBehavior.CLASSICAL,
} satisfies Record<Behavior, rules.RuleBehavior>
const skipKinds = {
  misfit: rules.SkipKind.MISFIT,
  unsupported: rules.SkipKind.UNSUPPORTED,
  invalid: rules.SkipKind.INVALID,
  ignored: rules.SkipKind.IGNORED,
}

export function ruleInput(spec: RuleSetSpec): MessageInitShape<typeof rules.RuleSetSpecSchema> {
  const { kind, behavior, interval, ...rest } = spec
  return {
    ...rest,
    kind: ruleKinds[kind],
    behavior: behaviors[behavior],
    intervalSeconds: interval ?? 0,
  }
}
export function ruleSet(item: rules.RuleSet): RuleSet {
  const spec = required(item.spec)
  return {
    id: item.id,
    users: item.users,
    resolves: item.resolves,
    created: Number(item.created),
    updated: Number(item.updated),
    state: state(required(item.state)),
    name: spec.name,
    kind: enumKey(ruleKinds, spec.kind),
    behavior: enumKey(behaviors, spec.behavior),
    ...(spec.url ? { url: spec.url } : {}),
    ...(spec.text ? { text: spec.text } : {}),
    ...(spec.note ? { note: spec.note } : {}),
    ...(spec.intervalSeconds ? { interval: spec.intervalSeconds } : {}),
  }
}
export function rulePreview(view: rules.PreviewRuleSetResponse): RuleSetView {
  return {
    state: state(required(view.state)),
    ...(view.fit ? { fit: enumKey(behaviors, view.fit) } : {}),
    keeps: view.keeps,
    converted: view.converted,
    resolves: view.resolves,
    matched: view.matched,
    entries: view.entries.map(fields),
    skipped: view.skipped.map((row) => ({ ...fields(row), kind: enumKey(skipKinds, row.kind) })),
  }
}

export function diagnostic(d: config.Diagnostic): Diagnostic {
  return {
    level: enumKey({ error: config.Severity.ERROR, warning: config.Severity.WARNING }, d.level),
    path: d.path.map((part) => required(part.segment.value)),
    message: d.message,
    ...(d.line ? { line: d.line } : {}),
    ...(d.code ? { code: d.code } : {}),
    ...(d.fix === 'adopt' ? { fix: 'adopt' } : {}),
  }
}

export function inspection(report: config.Inspection): Inspection {
  return {
    error: report.error,
    diagnostics: report.diagnostics.map(diagnostic),
    providers: mapValues(report.providers, state),
    ruleSets: mapValues(report.ruleSets, state),
    groups: mapValues(report.groups, fields),
    nodes: report.nodes.map(node),
    preview: report.preview.map(previewNode),
  }
}

export const networks = { tcp: config.Network.TCP, udp: config.Network.UDP }
export function resolution(reply: config.ResolveResponse): Resolution {
  return {
    ...fields(reply),
    network: enumKey(networks, reply.network),
    match: reply.match ? fields(reply.match) : null,
    unknown: reply.unknown.map(fields),
  }
}

export function database(db: geo.GeoDatabase): GeoDatabase {
  const { isDefault, size, fetched, ...rest } = fields(db)
  return { ...rest, default: isDefault, size: Number(size), fetched: Number(fetched) }
}
