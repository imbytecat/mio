// Convert only where the UI's editable values differ from the wire format.
import type { Message, MessageInitShape } from '@bufbuild/protobuf'
import { Code, ConnectError } from '@connectrpc/connect'

import * as config from '@/gen/mio/v1/config_pb'
import * as devices from '@/gen/mio/v1/device_pb'
import type * as geo from '@/gen/mio/v1/geo_pb'
import type * as profiles from '@/gen/mio/v1/profile_pb'
import * as rules from '@/gen/mio/v1/rule_set_pb'
import * as auth from '@/gen/mio/v1/session_pb'
import * as sources from '@/gen/mio/v1/source_pb'
import * as system from '@/gen/mio/v1/system_pb'

import type {
  BrowserSession,
  ClientInfo,
  Compiled,
  ConvertedRules,
  Device,
  Diagnostic,
  GeoDatabase,
  Inspection,
  LogPage,
  Node,
  OffNode,
  PreviewNode,
  Profile,
  ProfileInfo,
  Resolution,
  RuleSet,
  RuleSetSpec,
  RuleSetView,
  ScriptRun,
  SkippedRules,
  Source,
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

type Enum = Readonly<Record<string, number>>
/** The names of an enum's values as the panel has them: 'ok' for SourceStatus.OK. */
type NameOf<E extends Enum> = Lowercase<Exclude<keyof E & string, 'UNSPECIFIED'>>

function nameOf<E extends Enum>(values: E, value: number): NameOf<E> {
  const name = Object.keys(values).find((key) => values[key] === value)
  return name && value !== 0 ? (name.toLowerCase() as NameOf<E>) : malformed()
}

export const valueOf = <E extends Enum>(values: E, name: NameOf<E>): E[keyof E] =>
  values[name.toUpperCase() as keyof E]

function mapValues<T, U>(values: Record<string, T>, convert: (v: T) => U): Record<string, U> {
  return Object.fromEntries(Object.entries(values).map(([key, value]) => [key, convert(value)]))
}

function clientInfo({ type, ...info }: auth.ClientInfo): ClientInfo {
  return { ...info, type: type ? nameOf(auth.DeviceType, type) : 'unknown' }
}
export function session(s: auth.BrowserSession): BrowserSession {
  return {
    id: s.id,
    client: clientInfo(required(s.client)),
    current: s.current,
    created: Number(s.created),
    lastActive: Number(s.lastActive),
  }
}
export function systemInfo(info: system.GetSystemInfoResponse): SystemInfo {
  const { channel, deployment, uptimeSeconds, memoryBytes, dbBytes, ...rest } = fields(info)
  return {
    ...rest,
    channel: nameOf(system.ReleaseChannel, channel),
    deployment: nameOf(system.Deployment, deployment),
    uptime: Number(uptimeSeconds),
    memoryBytes: Number(memoryBytes),
    dbBytes: Number(dbBytes),
  }
}

export function logPage(page: system.ListLogsResponse | system.WatchLogsResponse): LogPage {
  return {
    level: nameOf(system.LogLevel, page.level),
    entries: page.entries.map((e) => ({
      seq: safeNumber(e.seq),
      time: Number(e.time),
      level: nameOf(system.LogLevel, e.level),
      msg: e.msg,
      attrs: e.attrs.map(fields),
    })),
  }
}

export function versionInfo(v: profiles.VersionInfo): VersionInfo {
  return { ...fields(v), created: Number(v.created), size: Number(v.size) }
}

/** All subscriptions added up, where a choice of one is its ID. */
export const SUM = 'sum'

function usage(u: profiles.UsageChoice | undefined): string {
  const { choice } = u ?? {}
  if (choice?.case === 'sum') return choice.value ? SUM : ''
  return choice?.value ?? ''
}
export function usageInput(choice: string): MessageInitShape<typeof profiles.UsageChoiceSchema> {
  if (choice === '') return {}
  return {
    choice: choice === SUM ? { case: 'sum', value: true } : { case: 'sourceId', value: choice },
  }
}
export function profileInfo(p: profiles.ProfileInfo): ProfileInfo {
  return {
    ...fields(p),
    draftRev: safeNumber(p.draftRev),
    created: Number(p.created),
    updated: Number(p.updated),
    published: p.published ? versionInfo(p.published) : null,
    usage: usage(p.usage),
  }
}
export function profile(p: profiles.Profile): Profile {
  return { ...profileInfo(required(p.info)), draft: p.draft, publishedBody: p.publishedBody }
}
export function visit(v: devices.Visit): Visit {
  return {
    ...fields(v),
    at: Number(v.at),
    client: clientInfo(required(v.client)),
    kind: nameOf(devices.VisitKind, v.kind),
  }
}
export function device(d: devices.Device): Device {
  const { lastVisit, sources, ...rest } = fields(d)
  return {
    ...rest,
    sources: sources.map(fields),
    created: Number(d.created),
    lastUsed: Number(d.lastUsed),
    uses: Number(d.uses),
    ...(lastVisit ? { lastVisit: visit(lastVisit) } : {}),
  }
}

function state(s: sources.SourceState): SourceState {
  const { usage, status, fetched, changed, total, error, ...rest } = fields(s)
  return {
    ...rest,
    // What failed the first time is awaited again while it is tried again.
    status:
      status === sources.SourceStatus.ERROR && s.refreshing
        ? 'pending'
        : nameOf(sources.SourceStatus, status),
    fetched: Number(fetched),
    changed: Number(changed),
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

export function sourceInput(spec: SourceSpec): MessageInitShape<typeof sources.SourceSpecSchema> {
  const { kind, header, interval, flag, ...rest } = spec
  return {
    ...rest,
    kind: valueOf(sources.SourceKind, kind),
    header: mapValues(header ?? {}, (values) => ({ values })),
    intervalSeconds: interval ?? 0,
    ...(flag ? { flag: valueOf(sources.FlagMode, flag) } : {}),
  }
}

export function source(item: sources.Source): Source {
  const spec = required(item.spec)
  const out: Source = {
    id: item.id,
    rev: safeNumber(item.rev),
    created: Number(item.created),
    updated: Number(item.updated),
    users: item.users,
    shares: item.shares,
    state: state(required(item.state)),
    key: spec.key,
    name: spec.name,
    kind: nameOf(sources.SourceKind, spec.kind),
  }
  for (const k of [
    'url',
    'proxy',
    'script',
    'nodes',
    'filter',
    'excludeFilter',
    'excludeType',
    'prefix',
    'suffix',
  ] as const) {
    if (spec[k]) out[k] = spec[k]
  }
  if (spec.disabled) out.disabled = true
  if (spec.intervalSeconds) out.interval = spec.intervalSeconds
  if (spec.flag) out.flag = nameOf(sources.FlagMode, spec.flag)
  if (spec.rename.length) out.rename = spec.rename.map(fields)
  if (Object.keys(spec.header).length) out.header = mapValues(spec.header, (h) => h.values)
  if (Object.keys(spec.variables).length) out.variables = mapValues(spec.variables, fields)
  if (Object.keys(spec.set).length) out.set = spec.set
  return out
}

function node(n: sources.Node): Node {
  const { original, given, ...rest } = fields(n)
  return { ...rest, ...(original ? { original } : {}), ...(given ? { given } : {}) }
}
const dropped = (reason: sources.DropReason) =>
  reason ? { dropped: nameOf(sources.DropReason, reason) } : {}
function previewNode(row: sources.PreviewNode): PreviewNode {
  return {
    ...node(required(row.node)),
    index: row.index,
    ...dropped(row.dropped),
    ...(row.mihomoOnly ? { mihomoOnly: true } : {}),
  }
}
function offNode(row: config.OffNode): OffNode {
  return {
    ...node(required(row.node)),
    ...dropped(row.dropped),
    ...(row.inLibrary ? { inLibrary: true } : {}),
  }
}
const scriptRun = ({ requests, ...run }: sources.ScriptRun): ScriptRun => ({
  ...fields(run),
  requests: requests.map(fields),
})
export function sourcePreview(view: sources.PreviewSourceResponse): SourcePreview {
  return {
    title: view.title,
    state: state(required(view.state)),
    nodes: view.nodes.map(previewNode),
    skipped: view.skipped.map(fields),
    ...(view.script ? { script: scriptRun(view.script) } : {}),
  }
}

export function ruleInput(spec: RuleSetSpec): MessageInitShape<typeof rules.RuleSetSpecSchema> {
  const { kind, interval, ...rest } = spec
  return {
    ...rest,
    kind: valueOf(rules.RuleSetKind, kind),
    intervalSeconds: interval ?? 0,
  }
}
export function ruleSet(item: rules.RuleSet): RuleSet {
  const spec = required(item.spec)
  return {
    id: item.id,
    rev: safeNumber(item.rev),
    users: item.users,
    resolves: item.resolves,
    created: Number(item.created),
    updated: Number(item.updated),
    state: state(required(item.state)),
    key: spec.key,
    name: spec.name,
    kind: nameOf(rules.RuleSetKind, spec.kind),
    ...(spec.url ? { url: spec.url } : {}),
    ...(spec.text ? { text: spec.text } : {}),
    ...(spec.note ? { note: spec.note } : {}),
    ...(spec.intervalSeconds ? { interval: spec.intervalSeconds } : {}),
  }
}
function skippedRules(row: rules.SkippedRules): SkippedRules {
  return { ...fields(row), kind: nameOf(rules.SkipKind, row.kind) }
}
export function rulePreview(view: rules.PreviewRuleSetResponse): RuleSetView {
  return {
    state: state(required(view.state)),
    matched: view.matched,
    entries: view.entries.map(fields),
    skipped: view.skipped.map(skippedRules),
  }
}
export function convertedRules(reply: config.ConvertRulesResponse): ConvertedRules {
  return {
    parts: reply.parts.map((part) => ({ ...fields(part), rules: part.rules.map(fields) })),
    skipped: reply.skipped.map(skippedRules),
  }
}

const pathOf = (path: config.PathSegment[]) => path.map((part) => required(part.segment.value))
export function compiled({ text, bytes, gzip }: config.CompileResponse): Compiled {
  return { text, bytes: Number(bytes), gzip: Number(gzip) }
}

export function diagnostic(d: config.Diagnostic): Diagnostic {
  return {
    level: nameOf(config.Severity, d.level),
    path: pathOf(d.path),
    message: d.message,
    ...(d.line ? { line: d.line } : {}),
    ...(d.code ? { code: d.code } : {}),
    ...(d.fix === 'adopt' || d.fix === 'udp' ? { fix: d.fix } : {}),
  }
}

export function inspection(report: config.Inspection): Inspection {
  return {
    ...(report.error ? { error: diagnostic(report.error) } : {}),
    diagnostics: report.diagnostics.map(diagnostic),
    providers: mapValues(report.providers, state),
    ruleSets: mapValues(report.ruleSets, state),
    groups: mapValues(report.groups, fields),
    nodes: report.nodes.map(node),
    off: report.off.map(offNode),
    preview: report.preview.map(previewNode),
  }
}

export function resolution(reply: config.ResolveResponse): Resolution {
  return {
    ...fields(reply),
    network: nameOf(config.Network, reply.network),
    match: reply.match ? fields(reply.match) : null,
    unknown: reply.unknown.map(fields),
    skipped: reply.skipped.map(fields),
  }
}

export function database(db: geo.GeoDatabase): GeoDatabase {
  return { ...fields(db), size: Number(db.size), fetched: Number(db.fetched) }
}
