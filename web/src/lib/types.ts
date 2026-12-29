// Application views of the generated messages. Only the panel's own shapes
// (editable fields, display names and flattened resources) are defined here.
import type { Message } from '@bufbuild/protobuf'

import type * as config from '@/gen/mio/v1/config_pb'
import type * as devices from '@/gen/mio/v1/device_pb'
import type * as geo from '@/gen/mio/v1/geo_pb'
import type * as profiles from '@/gen/mio/v1/profile_pb'
import type * as rules from '@/gen/mio/v1/rule_set_pb'
import type * as auth from '@/gen/mio/v1/session_pb'
import type * as sources from '@/gen/mio/v1/source_pb'
import type * as system from '@/gen/mio/v1/system_pb'

/** The UI uses numbers for sizes, timestamps and sequence numbers. */
type Fields<T extends Message, Skip extends keyof T = never> = {
  [K in Exclude<keyof T, keyof Message | Skip>]: T[K] extends bigint ? number : T[K]
}
type Optional<T, K extends keyof T> = Omit<T, K> & Partial<Pick<T, K>>

export type SystemInfo = Optional<
  Fields<system.GetSystemInfoResponse, 'channel' | 'deployment' | 'uptimeSeconds'>,
  'revision'
> & {
  channel: 'stable' | 'nightly' | 'prerelease' | 'development'
  deployment: 'docker' | 'binary'
  uptime: number
}
export type ClientInfo = Partial<Fields<auth.ClientInfo, 'type'>> & {
  type: 'desktop' | 'mobile' | 'tablet' | 'bot' | 'unknown'
}
export type BrowserSession = Fields<auth.BrowserSession, 'client'> & { client: ClientInfo }
export type LogLevel = 'debug' | 'info' | 'warn' | 'error'
export type LogField = Fields<system.LogField>
export type LogEntry = Fields<system.LogEntry, 'level' | 'attrs'> & {
  level: LogLevel
  attrs: LogField[]
}
export interface LogPage {
  level: LogLevel
  entries: LogEntry[]
}

export type Diagnostic = Optional<
  Fields<config.Diagnostic, 'level' | 'path' | 'fix'>,
  'code' | 'line'
> & {
  level: 'error' | 'warning'
  path: (string | number)[]
  fix?: 'adopt' | 'udp'
}
export type Usage = Fields<sources.Usage>
export type SourceState = Optional<
  Fields<sources.SourceState, 'status' | 'usage'>,
  'fetched' | 'changed' | 'error' | 'total' | 'skipped' | 'refreshing' | 'format'
> & {
  status: 'ok' | 'stale' | 'pending' | 'error' | 'local' | 'missing' | 'disabled'
  usage?: Usage
}
export type Node = Optional<
  Fields<sources.Node>,
  'server' | 'port' | 'dialer' | 'udp' | 'original' | 'given' | 'index'
>
export type PreviewNode = Node & {
  index: number
  dropped?: 'type' | 'exclude' | 'filter' | 'dialer' | 'disabled'
}

/** A node that devices do not get. */
export type OffNode = Node & {
  /** Why, unless it is only its source that is switched off. */
  dropped?: PreviewNode['dropped']
  /** That is so in the library, for all configs. */
  inLibrary?: boolean
}

export type SourceKind = 'subscription' | 'nodes'
export type Settable = 'udp' | 'tfo' | 'mptcp' | 'skip-cert-verify' | 'support-x25519mlkem768'
export type FlagMode = 'add' | 'remove'
export type Rename = Fields<sources.Rename>
/** A text for the script of a source. */
export type Variable = Fields<sources.Variable>
export type SourceSpec = Partial<
  Fields<
    sources.SourceSpec,
    'key' | 'name' | 'kind' | 'flag' | 'set' | 'rename' | 'header' | 'variables' | 'intervalSeconds'
  >
> & {
  /** The ID configs have it under. */
  key: string
  name: string
  kind: SourceKind
  header?: Record<string, string[]>
  interval?: number
  variables?: Record<string, Variable>
  rename?: Rename[]
  flag?: FlagMode
  set?: Partial<Record<Settable, boolean>>
}
export type Source = SourceSpec & Fields<sources.Source, 'spec' | 'state'> & { state: SourceState }
/** What nodes are picked by without anyone having to write expressions. */
export interface Regions {
  regions: Fields<sources.Region>[]
  /** Finds what is no node, but tells the traffic left and the like. */
  notices: string
}
export type Skipped = Optional<Fields<sources.Skipped>, 'line'>
/** How the script of a source did: what it wrote and asked for, and what is wrong with it. */
export type ScriptRun = Fields<sources.ScriptRun>
export interface SourcePreview {
  /** What a subscription calls itself, if it does. */
  title: string
  state: SourceState
  nodes: PreviewNode[]
  skipped: Skipped[]
  script?: ScriptRun
}
export type GroupMembers = Optional<Fields<config.GroupMembers>, 'fallback' | 'pending' | 'through'>
export interface Inspection {
  preview?: PreviewNode[]
  /** Why the text cannot be read as YAML. */
  error?: Diagnostic
  diagnostics: Diagnostic[]
  providers: Record<string, SourceState>
  ruleSets: Record<string, SourceState>
  nodes: Node[]
  off: OffNode[]
  groups: Record<string, GroupMembers>
}

export type VersionInfo = Fields<profiles.VersionInfo>
export type ProfileInfo = Fields<profiles.ProfileInfo, 'published' | 'usage'> & {
  published: VersionInfo | null
  /**
   * Whose traffic and expiry devices show: the ID of a source, SUM for all of
   * them, or '' for the first that reports any.
   */
  usage: string
}
export type Profile = ProfileInfo & Fields<profiles.Profile, 'info'>
/** What gets its config from a profile, by a link of its own. */
export type Device = Fields<devices.Device, 'lastVisit'> & { lastVisit?: Visit }
/** What can be said about a device; its link comes from the server. */
export type DeviceSpec = Pick<Device, 'name' | 'profileId'>
export type Visit = Optional<Fields<devices.Visit, 'client' | 'kind'>, 'version' | 'error'> & {
  client: ClientInfo
  kind: 'config' | 'geo'
}

/** The file devices get. */
export type Compiled = Fields<config.CompileResponse>

export type GeoDatabase = Fields<geo.GeoDatabase>
export type RuleMatch = Fields<config.RuleMatch>
export type Resolution = Fields<
  config.ResolveResponse,
  'network' | 'match' | 'unknown' | 'skipped'
> & {
  network: 'tcp' | 'udp'
  match: RuleMatch | null
  unknown: RuleMatch[]
  skipped: RuleMatch[]
}
export type SkipKind = 'unsupported' | 'invalid' | 'ignored'
export type RuleSetKind = 'remote' | 'manual'
export type RuleSetSpec = Partial<
  Fields<rules.RuleSetSpec, 'key' | 'name' | 'kind' | 'intervalSeconds'>
> & {
  /** The ID configs have it under. */
  key: string
  name: string
  kind: RuleSetKind
  interval?: number
}
export type RuleSet = RuleSetSpec & Fields<rules.RuleSet, 'spec' | 'state'> & { state: SourceState }
export type Moved = Fields<config.Moved>
export interface Adoption {
  text: string
  ruleSets: Moved
  sources: Moved
  /** Settings there is no place for. */
  removed: string[]
  /** Keys that are others now. */
  rekeyed: Fields<config.AdoptResponse_Rekeyed>[]
}
/** Lines left out for the same reason. */
export type SkippedRules = Fields<rules.SkippedRules, 'kind'> & { kind: SkipKind }
export type RuleSetView = Fields<rules.PreviewRuleSetResponse, 'state' | 'entries' | 'skipped'> & {
  state: SourceState
  entries: Optional<Fields<rules.RuleSetEntry>, 'from'>[]
  skipped: SkippedRules[]
}
/** The rules in a text of any app. */
export type ConvertedRule = Fields<config.ConvertedRule>
export interface ConvertedRules {
  parts: (Fields<config.ConvertedRules, 'rules'> & { rules: ConvertedRule[] })[]
  skipped: SkippedRules[]
}

// SQLite backups use the standalone HTTP file endpoint.
export interface BackupCounts {
  profiles: number
  sources: number
  ruleSets: number
  devices: number
}
