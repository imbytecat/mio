// Shapes returned by the Go server (internal/server, internal/store, internal/profile).

type Level = 'error' | 'warning'

export interface SystemInfo {
  version: string
  channel: 'stable' | 'prerelease' | 'development'
  deployment: 'docker' | 'binary'
  canInstall: boolean
  revision?: string
  os: string
  arch: string
  cpus: number
  goVersion: string
  sqlite: string
  started: number
  uptime: number
  heapBytes: number
  goroutines: number
  dbBytes: number
}

export interface SystemUpdate {
  version: string
  assetId: number
  available: boolean
}

export interface Diagnostic {
  code?: string
  level: Level
  path: (string | number)[]
  line?: number
  message: string
  /** adopt: moving what the config writes itself into the libraries fixes it. */
  fix?: 'adopt'
}

export interface Usage {
  upload: number
  download: number
  total: number
  expire: number
}

type SourceStatus = 'ok' | 'stale' | 'pending' | 'error' | 'local'

export interface SourceState {
  status: SourceStatus
  fetched?: number
  error?: string
  usage?: Usage
  count: number
  total?: number
  skipped?: number
  refreshing?: boolean
  /** Detected input format of a subscription or rule list. */
  format?: string
}

export interface Node {
  name: string
  type: string
  server?: string
  port?: number
  dialer?: string
  udp?: boolean
  /** proxy-provider name; empty for entries of `proxies` */
  source: string
  /**
   * The name in its provider, when devices get the node under another
   * because a node or group before it has that name.
   */
  original?: string
}

/** One node of a source being edited, see POST /api/preview/source. */
export interface PreviewNode extends Node {
  index: number
  /** The name in the source, when the provider renames it. */
  original?: string
  /** Why the provider leaves the proxy out. */
  dropped?: 'type' | 'exclude' | 'filter' | 'duplicate'
}

export type SourceKind = 'subscription' | 'nodes'

/** Node settings a source can force on all its nodes. */
export type Settable = 'udp' | 'tfo' | 'mptcp' | 'skip-cert-verify'

export interface Rename {
  pattern: string
  target: string
}

/** Everything about a source of the library but its identity, see internal/source. */
export interface SourceSpec {
  name: string
  kind: SourceKind
  url?: string
  header?: Record<string, string[]>
  /** Downloads go through this proxy (http, https, socks5). */
  proxy?: string
  /** Seconds between downloads; 0 or none means hourly. */
  interval?: number
  /** A set's nodes: a block YAML list of proxies. */
  nodes?: string
  filter?: string
  excludeFilter?: string
  excludeType?: string
  rename?: Rename[]
  /** add: a flag in front of every name (its own, or its region's); remove: no flags. */
  flag?: FlagMode
  prefix?: string
  suffix?: string
  set?: Partial<Record<Settable, boolean>>
}

export type FlagMode = 'add' | 'remove'

/** A country or area nodes are named after. */
export interface Region {
  code: string
  flag: string
  name: string
  /** Matches names of nodes in the region; works in Mihomo and in the browser. */
  pattern: string
}

export interface Regions {
  regions: Region[]
  /** Matches the notices subscriptions list as nodes: traffic left, expiry, website. */
  notices: string
}

/** A source of the library, shared by every profile. */
export interface Source extends SourceSpec {
  id: string
  created: number
  updated: number
  state: SourceState
  /** Profiles whose draft or published version uses it. */
  users: string[]
}

export interface Skipped {
  line?: number
  text: string
  reason: string
}

export interface SourcePreview {
  state: SourceState
  /** Kept nodes in the order devices list them, then the dropped ones. */
  nodes: PreviewNode[]
  /** Lines of a set that are not nodes. */
  skipped: Skipped[]
}

export interface GroupMembers {
  members: string[]
  pending?: string[]
  /** Nodes left out because they connect through the group. */
  through?: string[]
}

export interface Inspection {
  preview?: PreviewNode[]
  error?: string
  diagnostics: Diagnostic[]
  providers: Record<string, SourceState>
  ruleSets: Record<string, SourceState>
  nodes: Node[]
  groups: Record<string, GroupMembers>
}

export interface VersionInfo {
  id: number
  number: number
  note: string
  created: number
  size: number
}

export interface Version extends VersionInfo {
  profile: string
  body: string
}

export interface ProfileInfo {
  id: string
  name: string
  draftRev: number
  dirty: boolean
  published: VersionInfo | null
  links: number
  /** Whose traffic and expiry devices are shown: '' the first subscription reporting them, '*' all added up, or a provider's name. */
  usage: string
  created: number
  updated: number
}

export interface Profile extends ProfileInfo {
  draft: string
  publishedBody: string
}

export interface Link {
  id: string
  profile: string
  token: string
  label: string
  created: number
  /** When a device last got its config. */
  lastUsed: number
  /** How many times devices got their config. */
  uses: number
  /** The latest request of a device, whether or not it got anything. */
  lastVisit?: Visit
}

/** One request of a device to a link. */
export interface ClientInfo {
  name?: string
  version?: string
  os?: string
  type: 'desktop' | 'mobile' | 'tablet' | 'bot' | 'unknown'
}

export interface Visit {
  at: number
  ip: string
  client: ClientInfo
  /** A config in the format `name`, or the Geo database `name`. */
  kind: 'config' | 'geo'
  name: string
  /** The published version a config came from. */
  version?: number
  /** Why the device got nothing. */
  error?: string
}

/** An output format selected via ?format=<id>. */
export interface Target {
  nativeSettings?: string[]
  id: string
  name: string
  /** Opens a link in an installed client; {url} and {name} stand for the link and the profile's name. */
  install?: string
}

/** What devices get for a config, laid out for people, with the size of the file itself. */
export interface Compiled {
  text: string
  bytes: number
  /** What the file takes on the way, compressed. */
  gzip: number
}

/** A Geo database devices download through Mio. */
export interface GeoDatabase {
  /** A key of geox-url: geoip, geosite, mmdb or asn. */
  name: string
  url: string
  /** Where Mihomo gets it when a profile does not say. */
  default: boolean
  profiles: string[]
  /** When Mio last downloaded it; absent when it has no copy. */
  fetched?: number
  size?: number
  error?: string
  refreshing?: boolean
}

export interface Template {
  id: string
  name: string
  description: string
}

export interface SessionStatus {
  setupRequired: boolean
  authenticated: boolean
}

export interface BrowserSession {
  id: string
  client: ClientInfo
  lastActive?: number
  current: boolean
  created: number
  expires: number
}

export type LogLevel = 'debug' | 'info' | 'warn' | 'error'

export interface LogField {
  key: string
  value: string
}

export interface LogEntry {
  /** Increases with every entry, also across restarts. */
  seq: number
  /** Unix milliseconds. */
  time: number
  level: LogLevel
  msg: string
  attrs: LogField[]
}

export interface LogPage {
  /** The lowest level Mio records. */
  level: LogLevel
  entries: LogEntry[]
}

interface RuleMatch {
  index: number
  rule: string
  target: string
  detail?: string
  reason?: string
}

export interface Resolution {
  host: string
  ip?: string
  port: number
  network: 'tcp' | 'udp'
  match: RuleMatch | null
  unknown: RuleMatch[]
}

export interface ConvertedProxy {
  yaml: string
  name: string
  type: string
  server?: string
  port?: number
}

/** Why a line of a rule list is left out. misfit: another behavior could use it. */
export type SkipKind = 'misfit' | 'unsupported' | 'invalid' | 'ignored'

/** What Mihomo matches a rule set as: domains, IP ranges or rules of any type. */
export type Behavior = 'domain' | 'ipcidr' | 'classical'

/** remote: downloaded from a URL; manual: written by hand. */
export type RuleSetKind = 'remote' | 'manual'

/** Everything about a set of the rule library but its identity, see internal/ruleset. */
export interface RuleSetSpec {
  name: string
  kind: RuleSetKind
  behavior: Behavior
  /** What the set is for. */
  note?: string
  url?: string
  /** Seconds between downloads; 0 or none means daily. */
  interval?: number
  /** A manual list as written, one rule per line; lines starting with # are comments. */
  text?: string
}

/** A set of the rule library, shared by every profile. */
export interface RuleSet extends RuleSetSpec {
  id: string
  created: number
  updated: number
  state: SourceState
  /** It matches on IP addresses, which a domain only has once resolved. */
  resolves: boolean
  /** Profiles whose draft or published version uses it. */
  users: string[]
}

/** What moving into a library added to it, and what it found there. */
export interface Moved {
  created: string[]
  reused: string[]
}

/** What moving a config's own nodes and rules into the libraries did. */
export interface Adoption {
  text: string
  ruleSets: Moved
  sources: Moved
}

/** How Mio reads a rule set being edited: what devices get and what is left out. */
export interface RuleSetView {
  state: SourceState
  /** The behavior that uses the most lines. */
  fit?: Behavior
  keeps: Partial<Record<Behavior, number>>
  /** Entries written differently from their lines. */
  converted: number
  resolves: boolean
  /** Entries the search finds; `entries` holds the first of them. */
  matched: number
  entries: { entry: string; from?: string }[]
  skipped: { kind: SkipKind; reason: string; count: number; lines: string[] }[]
}

export interface BackupCounts {
  profiles: number
  sources: number
  ruleSets: number
  links: number
}
