import type {
  Adoption,
  BackupCounts,
  BrowserSession,
  Compiled,
  ConvertedProxy,
  GeoDatabase,
  Inspection,
  Link,
  LogPage,
  Profile,
  ProfileInfo,
  Regions,
  Resolution,
  RuleSet,
  RuleSetSpec,
  RuleSetView,
  SessionStatus,
  Skipped,
  Source,
  SourcePreview,
  SourceSpec,
  SystemInfo,
  SystemUpdate,
  Target,
  Template,
  Version,
  VersionInfo,
  Visit,
} from './types'

export class ApiError extends Error {
  readonly status: number
  readonly details: Record<string, unknown>
  constructor(status: number, message: string, details: Record<string, unknown>) {
    super(message)
    this.status = status
    this.details = details
  }
}

/** Set by the app so a 401 anywhere sends the user back to sign in. */
let onUnauthorized: () => void = () => {}
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers:
        body === undefined
          ? {}
          : {
              'Content-Type':
                body instanceof Blob ? 'application/octet-stream' : 'application/json',
            },
      body: body === undefined ? null : body instanceof Blob ? body : JSON.stringify(body),
      credentials: 'same-origin',
    })
  } catch {
    throw new ApiError(0, '无法连接到 Mio，请检查网络', {})
  }
  const text = await res.text()
  let data: unknown = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    data = null
  }
  if (!res.ok) {
    const obj = (data && typeof data === 'object' ? data : {}) as Record<string, unknown>
    const message =
      typeof obj['error'] === 'string' ? obj['error'] : `请求失败（HTTP ${res.status}）`
    if (res.status === 401 && path !== '/api/session' && path !== '/api/setup') {
      onUnauthorized()
    }
    throw new ApiError(res.status, message, obj)
  }
  return data as T
}

const get = <T>(path: string) => request<T>('GET', path)
const post = <T>(path: string, body?: unknown) => request<T>('POST', path, body ?? {})
const put = <T>(path: string, body: unknown) => request<T>('PUT', path, body)
const patch = <T>(path: string, body: unknown) => request<T>('PATCH', path, body)
const del = <T>(path: string) => request<T>('DELETE', path)

const enc = encodeURIComponent

export interface DraftSaved {
  rev: number
  inspection: Inspection
}

export interface CreateProfile {
  sources?: string[]
  name: string
  template?: string
  yaml?: string
  url?: string
  from?: string
}

export const api = {
  session: () => get<SessionStatus>('/api/session'),
  login: (password: string) => post<{ ok: true }>('/api/session', { password }),
  logout: () => del<{ ok: true }>('/api/session'),
  setup: (code: string, password: string) => post<{ ok: true }>('/api/setup', { code, password }),
  changePassword: (current: string, next: string) =>
    post<{ ok: true }>('/api/password', { current, next }),
  sessions: () => get<BrowserSession[]>('/api/sessions'),
  system: () => get<SystemInfo>('/api/system'),
  checkUpdate: () => get<SystemUpdate>('/api/system/update'),
  installUpdate: ({ version, assetId }: SystemUpdate) =>
    post<{ ok: true }>('/api/system/update', { version, assetId }),
  revokeOtherSessions: () => del<{ revoked: number }>('/api/sessions/others'),
  revokeSession: (id: string) => del<{ ok: true }>(`/api/sessions/${enc(id)}`),
  /** Replaces configs, the libraries and links with the backup file's. */
  restoreBackup: (file: Blob) => post<BackupCounts>('/api/backup', file),
  /** The entries newer than after, oldest first. */
  logs: (after = 0) => get<LogPage>(`/api/logs?after=${after}`),

  templates: () => get<Template[]>('/api/templates'),
  /** The formats links give, the default first. */
  targets: () => get<Target[]>('/api/targets'),
  profiles: () => get<ProfileInfo[]>('/api/profiles'),
  profile: (id: string) => get<Profile>(`/api/profiles/${enc(id)}`),
  createProfile: (body: CreateProfile) =>
    post<Profile>('/api/profiles', { ...body, localRules: true }),
  renameProfile: (id: string, name: string) =>
    patch<{ ok: true }>(`/api/profiles/${enc(id)}`, { name }),
  deleteProfile: (id: string) => del<{ ok: true }>(`/api/profiles/${enc(id)}`),
  reorderProfiles: (ids: string[]) => post<{ ok: true }>('/api/profiles/order', { ids }),
  saveDraft: (id: string, text: string, rev: number) =>
    put<DraftSaved>(`/api/profiles/${enc(id)}/draft`, { text, rev }),
  setUsage: (id: string, usage: string) =>
    put<{ ok: true }>(`/api/profiles/${enc(id)}/usage`, { usage }),
  publish: (id: string, rev: number, note: string) =>
    post<VersionInfo>(`/api/profiles/${enc(id)}/publish`, { rev, note }),
  versions: (id: string) => get<VersionInfo[]>(`/api/profiles/${enc(id)}/versions`),
  version: (id: number) => get<Version>(`/api/versions/${id}`),

  links: (profile: string) => get<Link[]>(`/api/profiles/${enc(profile)}/links`),
  createLink: (profile: string, label: string) =>
    post<Link>(`/api/profiles/${enc(profile)}/links`, { label }),
  renameLink: (id: string, label: string) => patch<Link>(`/api/links/${enc(id)}`, { label }),
  rotateLink: (id: string) => post<Link>(`/api/links/${enc(id)}/rotate`),
  deleteLink: (id: string) => del<{ ok: true }>(`/api/links/${enc(id)}`),
  /** What devices asked a link for, newest first. */
  visits: (id: string) => get<Visit[]>(`/api/links/${enc(id)}/visits`),

  inspect: (text: string, previewProvider?: string) =>
    post<Inspection>('/api/inspect', { text, previewProvider }),
  resolve: (text: string, target: string, network: 'tcp' | 'udp') =>
    post<Resolution>('/api/resolve', { text, target, network }),
  sources: () => get<Source[]>('/api/sources'),
  createSource: (spec: SourceSpec) => post<Source>('/api/sources', spec),
  updateSource: (id: string, spec: SourceSpec) => put<Source>(`/api/sources/${enc(id)}`, spec),
  deleteSource: (id: string) => del<{ ok: true }>(`/api/sources/${enc(id)}`),
  /** Downloads a subscription now. */
  refreshSource: (id: string) => post<Source>(`/api/sources/${enc(id)}/refresh`),
  /** What a source being edited gives devices; starts downloading a new subscription. */
  previewSource: (spec: SourceSpec) => post<SourcePreview>('/api/preview/source', { spec }),
  regions: () => get<Regions>('/api/regions'),
  convert: (text: string) =>
    post<{ format: string; proxies: ConvertedProxy[]; skipped: Skipped[] }>('/api/convert', {
      text,
    }),
  /** What devices get for a config in a format, compiled from Mio's copies of its downloads. */
  compile: (text: string, format: string) => post<Compiled>('/api/compile', { text, format }),
  geosite: (url = '') => get<{ codes: string[]; error?: string }>(`/api/geosite?url=${enc(url)}`),
  /** The Geo databases devices download through Mio. */
  geo: () => get<GeoDatabase[]>('/api/geo'),
  /** Downloads a Geo database now; returns the list again. */
  refreshGeo: (url: string) => post<GeoDatabase[]>('/api/geo/refresh', { url }),
  ruleSets: () => get<RuleSet[]>('/api/rulesets'),
  createRuleSet: (spec: RuleSetSpec) => post<RuleSet>('/api/rulesets', spec),
  updateRuleSet: (id: string, spec: RuleSetSpec) => put<RuleSet>(`/api/rulesets/${enc(id)}`, spec),
  deleteRuleSet: (id: string) => del<{ ok: true }>(`/api/rulesets/${enc(id)}`),
  /** Downloads a remote list now. */
  refreshRuleSet: (id: string) => post<RuleSet>(`/api/rulesets/${enc(id)}/refresh`),
  /** How Mio reads a set being edited, with the entries the query finds. */
  previewRuleSet: (spec: RuleSetSpec, query = '') =>
    post<RuleSetView>('/api/preview/ruleset', { spec, query }),
  /** Moves what a config writes itself into the rule library; returns the config using it. */
  /** Moves what a config writes itself into the libraries; its nodes go into a set named `name`. */
  adopt: (text: string, name: string) =>
    post<Adoption>('/api/adopt', { text, name, localRules: true }),
}

export function errorMessage(err: unknown): string {
  if (err instanceof Error) return err.message
  return String(err)
}

/** The address of a link; a format other than the default is asked for with ?format=. */
export function linkURL(token: string, format = ''): string {
  const url = `${location.origin}/sub/${token}`
  return format ? `${url}?format=${encodeURIComponent(format)}` : url
}
