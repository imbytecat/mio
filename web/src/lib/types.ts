// Shapes returned by the Go server (internal/server, internal/store, internal/mihomo).

export type Level = 'error' | 'warning'

export interface Diagnostic {
  level: Level
  path: (string | number)[]
  line?: number
  message: string
}

export interface Usage {
  upload: number
  download: number
  total: number
  expire: number
}

export type SourceStatus = 'ok' | 'stale' | 'pending' | 'error' | 'local' | 'file'

export interface SourceState {
  status: SourceStatus
  fetched?: number
  error?: string
  usage?: Usage
  count: number
  total?: number
  skipped?: number
  refreshing?: boolean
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
}

export interface GroupMembers {
  members: string[]
  pending?: string[]
}

export interface Inspection {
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
  created: number
  updated: number
}

export interface Profile extends ProfileInfo {
  draft: string
  publishedBody: string
}

export type LinkMode = 'mirror' | 'inline' | 'direct'

export interface Link {
  id: string
  profile: string
  token: string
  label: string
  mode: LinkMode
  created: number
  lastUsed: number
  lastAgent: string
  uses: number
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
  device: string
  current: boolean
  created: number
  expires: number
}

export interface RuleMatch {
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
