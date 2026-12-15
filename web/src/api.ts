export type Source = {
  name: string
  title?: string
  role: string
  adapter: string
  label?: string
  note?: string
  include?: string[]
  exclude?: string[]
  params: Record<string, string | string[] | Record<string, string>>
}
export type Status = {
  name: string
  title: string
  adapter: string
  preset?: string
  role: string
  count: number
  saved: number
  failure: string
}
export type NodeInspection = {
  nodes: {
    name: string
    type: string
    server: string
    port: string
    source: string
    role: string
    via: string
  }[]
  sources: {
    name: string
    title: string
    count: number
    saved: number
    skipped: number
    failure: string
  }[]
  groups: { name: string; type: string; mode: string; automatic: boolean; proxies: string[] }[]
}
export type Subscription = {
  name: string
  title?: string
  policy: string
  sources: string[]
  groups?: string[]
  sections?: string[]
}
export type GroupType = {
  name: string
  title: string
  description: string
  automatic: boolean
  ordered: boolean
  tolerance: boolean
  strategies?: { name: string; title: string; description: string; hash: boolean }[]
}
export type ProxyGroup = {
  name: string
  type: string
  strategy?: string | undefined
  'hash-key'?: string | undefined
  url?: string | undefined
  interval?: number | undefined
  timeout?: number | undefined
  'expected-status'?: string | undefined
  'max-failed-times'?: number | undefined
  lazy?: boolean
  'disable-udp'?: boolean
  hidden?: boolean
  icon?: string | undefined
  pool: string
  sources?: string[]
  prepend: string[] | null
  append: string[] | null
  note: string
  tolerance?: number | undefined
}
export type Device = {
  kind: 'subscriptions' | 'providers' | 'rules' | 'templates'
  token?: string
  name: string
  label: string
  id: string
  used: number
  version: number
}
export type Override = {
  host: string
  target: string
  includeSubdomains: boolean
  expiresAt: number
}
export type Hit = {
  host: string
  target: string
  rule: string
  section: string
  set: string
  missing: string[]
  uncertain: boolean
  override: Override | null
  fallback: { china: string; other: string }
}
type Effect = { host: string; before: string; after: string }
type Named = { name: string; title: string; note: string }
export type Route = { set?: string; rule?: string; target: string }
export type RouteEdit = {
  section: string
  index: number
  action: 'insert' | 'replace' | 'move' | 'delete'
  set?: string
  rule?: string
  target?: string
  destination?: string
  position?: number
  newSection?: string
}
export type RuleSet = Named & {
  rules: string
  format: string
  origin: 'preset' | 'custom' | 'modified'
}
export type RuleDetails = Omit<RuleSet, 'origin'> & { url: string; snapshot: string; count: number }
export type State = {
  adapters: {
    name: string
    title: string
    kind: 'url' | 'nodes' | 'account'
    fixedRole: string
    fields: {
      key: string
      label: string
      input: 'text' | 'password' | 'list' | 'code' | 'pairs' | 'url' | 'preset'
      initial: string | string[] | Record<string, string>
    }[]
  }[]
  sections: (Named & {
    beforeOverrides: boolean
    routes: Route[] | null
  })[]
  sets: RuleSet[]
  fallback: { china: string; other: string }
  version: number
  kernel: string
  sources: Status[]
  rules: Status[]
  subscriptions: Subscription[]
  roles: (Named & { via?: string })[]
  groupTypes: [GroupType, ...GroupType[]]
  policies: (Named & {
    groups?: Record<string, { prepend: string[] | null; append: string[] | null }>
  })[]
  pools: {
    name: string
    note: string
    country: string
    roles: string[] | null
    except: string[] | null
    keywords: string[] | null
  }[]
  groups: ProxyGroup[]
  targets: string[]
  overrides: Override[]
  drift: Effect[]
  links: Device[]
  history: { id: number; note: string; saved: number }[]
  refresh: { nodes: number; rules: number; localRulesOnly: boolean }
}
export type Change = {
  proxyGroup?: { action: 'create' | 'update' | 'delete'; name?: string; group?: ProxyGroup }
  section?: {
    action: 'insert' | 'rename' | 'move' | 'delete'
    name?: string
    title?: string
    destination?: string
  }
  route?: RouteEdit
  ruleSet?: {
    name: string
    title?: string
    note?: string
    rules?: string
    url?: string
    format?: string
    section?: string
    index?: number
    target?: string
    fetch?: boolean
  }
  fallback?: State['fallback']
  removeRuleSet?: string
  template?: string
  source?: Source
  subscription?: Subscription
  device?: string
  override?: Override & { track?: boolean }
  refresh?: State['refresh']
  restore?: number
  removeSource?: string
  removeSubscription?: string
  document?: string
}
export type Preview = {
  linkId?: string
  sourceId?: string
  subscriptionId?: string
  ruleSetId?: string
  key: string
  note: string
  effects: Effect[]
  warnings: string[]
  counts: Record<string, number>
  inspection?: NodeInspection
  ruleCount?: number
  skipped: number
  nodes: number
  checked: number
}
export type Panel = {
  data: State
  reload: () => Promise<State>
  openSubscription: (name: string) => void
  saved: (change: Change, version: number, preview: Preview) => Promise<void>
}
export class VersionConflict extends Error {}

export async function api<T>(
  path: string,
  body?: unknown,
  method = body === undefined ? 'GET' : 'POST',
): Promise<T> {
  const res = await fetch('/api/' + path, {
    method,
    ...(body === undefined
      ? {}
      : { body: JSON.stringify(body), headers: { 'Content-Type': 'application/json' } }),
  })
  if (res.status === 401 && path !== 'session') window.dispatchEvent(new Event('logout'))
  if (!res.ok) {
    const err = (await res.json().catch(() => null)) as { error?: string } | null
    if (res.status === 409) throw new VersionConflict(err?.error ?? '版本已变化，请重新打开编辑')
    throw new Error(err?.error ?? '暂时连不上服务，请稍后再试')
  }
  return res.json() as Promise<T>
}
export const title = (item: { title?: string; name: string }) => item.title || item.name
