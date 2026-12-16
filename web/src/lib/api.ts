import type { MessageInitShape } from '@bufbuild/protobuf'
import { Code, ConnectError, createClient, type Interceptor } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'

import { ConfigService } from '@/gen/mio/v1/config_pb'
import { GeoService } from '@/gen/mio/v1/geo_pb'
import { McpKeyService, type McpAccess } from '@/gen/mio/v1/mcp_key_pb'
import {
  type CreateProfileRequestSchema,
  DraftConflictSchema,
  ProfileService,
  PublishDiagnosticsSchema,
} from '@/gen/mio/v1/profile_pb'
import { RuleSetService } from '@/gen/mio/v1/rule_set_pb'
import { SessionService } from '@/gen/mio/v1/session_pb'
import { SourceService } from '@/gen/mio/v1/source_pb'
import { SubscriptionService } from '@/gen/mio/v1/subscription_pb'
import { SystemService } from '@/gen/mio/v1/system_pb'

import * as view from './messages'
import type { BackupCounts, RuleSetSpec, SourceSpec, SystemUpdate } from './types'

let onUnauthorized: () => void = () => {}
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

export function isCode<T extends Code>(err: unknown, code: T): err is ConnectError & { code: T } {
  return err instanceof ConnectError && err.code === code
}

export function errorMessage(err: unknown): string {
  if (err instanceof ConnectError) {
    if (err.code === Code.Canceled) return '请求已取消'
    if (err.code === Code.DeadlineExceeded) return '请求超时，请稍后重试'
    if (!err.isWireError && err.cause instanceof TypeError) return '无法连接到 Mio，请检查网络'
    return err.rawMessage || '请求失败，请稍后重试'
  }
  return err instanceof Error ? err.message : String(err)
}

export function draftConflict(err: unknown) {
  if (!isCode(err, Code.Aborted)) return
  const detail = err.findDetails(DraftConflictSchema)[0]
  return detail ? { rev: view.safeNumber(detail.rev), text: detail.text } : undefined
}

export function publishDiagnostics(err: unknown) {
  if (!isCode(err, Code.FailedPrecondition)) return
  return err.findDetails(PublishDiagnosticsSchema)[0]?.diagnostics.map(view.diagnostic)
}

const sessionInterceptor: Interceptor = (next) => async (req) => {
  try {
    return await next(req)
  } catch (err) {
    if (
      !req.stream &&
      isCode(err, Code.Unauthenticated) &&
      req.method !== SessionService.method.login &&
      req.method !== SessionService.method.setup
    ) {
      onUnauthorized()
    }
    throw err
  }
}

const transport = createConnectTransport({
  baseUrl: '/api',
  useBinaryFormat: true,
  interceptors: [sessionInterceptor],
})
const auth = createClient(SessionService, transport)
const keys = createClient(McpKeyService, transport)
const system = createClient(SystemService, transport)
const profiles = createClient(ProfileService, transport)
const links = createClient(SubscriptionService, transport)
const config = createClient(ConfigService, transport)
const sources = createClient(SourceService, transport)
const rules = createClient(RuleSetService, transport)
const geo = createClient(GeoService, transport)

// File upload bypasses message framing so the server can stream it to disk.
async function restoreBackup(file: Blob): Promise<BackupCounts> {
  let res: Response
  try {
    res = await fetch('/api/backup', {
      method: 'POST',
      headers: { 'Content-Type': 'application/octet-stream' },
      body: file,
    })
  } catch {
    throw new Error('无法连接到 Mio，请检查网络')
  }
  if (res.status === 401) onUnauthorized()
  if (!res.ok) {
    const body = await res.json().catch(() => null)
    throw new Error(typeof body?.error === 'string' ? body.error : '无法恢复备份')
  }
  return res.json()
}

async function* watchLogs(after: number, signal: AbortSignal) {
  try {
    for await (const batch of system.watchLogs({ after: BigInt(after) }, options(signal))) {
      yield view.logPage(batch)
    }
  } catch (err) {
    if (!signal.aborted && isCode(err, Code.Unauthenticated)) onUnauthorized()
    throw err
  }
}

type ProfileInput = Exclude<
  MessageInitShape<typeof CreateProfileRequestSchema>['input'],
  { case: undefined } | undefined
>
const { required, fields } = view

function options(signal?: AbortSignal) {
  return signal ? { signal } : undefined
}

export const api = {
  session: async () => fields(await auth.getSession({})),
  login: (password: string) => auth.login({ password }),
  setup: (code: string, password: string) => auth.setup({ code, password }),
  logout: () => auth.logout({}),
  changePassword: (current: string, next: string) => auth.changePassword({ current, next }),
  sessions: async () => (await auth.listSessions({})).sessions.map(view.session),
  revokeSession: (id: string) => auth.revokeSession({ id }),
  revokeOtherSessions: () => auth.revokeOtherSessions({}),
  system: async () => view.systemInfo(await system.getSystemInfo({})),
  checkUpdate: async () => fields(await system.checkUpdate({})),
  installUpdate: ({ version, assetId }: SystemUpdate) => system.installUpdate({ version, assetId }),
  mcpKeys: async () => (await keys.listMcpKeys({})).keys,
  createMcpKey: async (name: string, profileId: string, access: McpAccess, lifetimeDays: number) =>
    required(
      (
        await keys.createMcpKey({
          name,
          access,
          lifetimeDays,
          scope: profileId
            ? { case: 'profileId', value: profileId }
            : { case: 'allProfiles', value: true },
        })
      ).issued,
    ),
  rotateMcpKey: async (id: string) => required((await keys.rotateMcpKey({ id })).issued),
  revokeMcpKey: (id: string) => keys.revokeMcpKey({ id }),
  restoreBackup,
  logs: async (after = 0, signal?: AbortSignal) =>
    view.logPage(await system.listLogs({ after: BigInt(after) }, options(signal))),
  watchLogs,

  templates: async () => (await profiles.listTemplates({})).templates.map(fields),
  profiles: async () => (await profiles.listProfiles({})).profiles.map(view.profileInfo),
  profile: async (id: string) =>
    view.profile(required((await profiles.getProfile({ id })).profile)),
  createProfile: async (name: string, input: ProfileInput) =>
    view.profile(required((await profiles.createProfile({ name, input })).profile)),
  renameProfile: (id: string, name: string) => profiles.renameProfile({ id, name }),
  deleteProfile: (id: string) => profiles.deleteProfile({ id }),
  reorderProfiles: (ids: string[]) => profiles.reorderProfiles({ ids }),
  saveDraft: async (id: string, text: string, rev: number) => {
    const reply = await profiles.saveDraft({ id, text, rev: BigInt(rev) })
    return {
      rev: view.safeNumber(reply.rev),
      inspection: view.inspection(required(reply.inspection)),
    }
  },
  setUsage: (id: string, usage: string) => profiles.setProfileUsage({ id, usage }),
  publish: async (id: string, rev: number, note: string) =>
    view.versionInfo(required((await profiles.publish({ id, rev: BigInt(rev), note })).version)),
  versions: async (profileId: string) =>
    (await profiles.listVersions({ profileId })).versions.map(view.versionInfo),
  version: async (id: number) => {
    const v = await profiles.getVersion({ id: BigInt(id) })
    return { ...view.versionInfo(required(v.info)), profile: v.profile, body: v.body }
  },

  links: async (profileId: string) => (await links.listLinks({ profileId })).links.map(view.link),
  createLink: async (profileId: string, label: string) =>
    view.link(required((await links.createLink({ profileId, label })).link)),
  renameLink: async (id: string, label: string) =>
    view.link(required((await links.renameLink({ id, label })).link)),
  rotateLink: async (id: string) => view.link(required((await links.rotateLink({ id })).link)),
  deleteLink: (id: string) => links.deleteLink({ id }),
  visits: async (linkId: string) => (await links.listVisits({ linkId })).visits.map(view.visit),

  targets: async () => (await config.listTargets({})).targets.map(fields),
  inspect: async (text: string, previewProvider = '', signal?: AbortSignal) =>
    view.inspection(
      required((await config.inspect({ text, previewProvider }, options(signal))).inspection),
    ),
  resolve: async (text: string, target: string, network: 'tcp' | 'udp', signal?: AbortSignal) =>
    view.resolution(
      await config.resolve({ text, target, network: view.networks[network] }, options(signal)),
    ),
  convert: async (text: string, signal?: AbortSignal) => {
    const reply = await config.convertNodes({ text }, options(signal))
    return {
      format: reply.format,
      proxies: reply.proxies.map(fields),
      skipped: reply.skipped.map(fields),
    }
  },
  compile: async (text: string, format: string, signal?: AbortSignal) => {
    const reply = await config.compile({ text, format }, options(signal))
    return { text: reply.text, bytes: Number(reply.bytes), gzip: Number(reply.gzip) }
  },
  adopt: async (text: string, name: string) => {
    const reply = await config.adopt({ text, name })
    return {
      text: reply.text,
      ruleSets: fields(required(reply.ruleSets)),
      sources: fields(required(reply.sources)),
    }
  },

  sources: async () => (await sources.listSources({})).sources.map(view.source),
  createSource: async (spec: SourceSpec) =>
    view.source(required((await sources.createSource({ spec: view.sourceInput(spec) })).source)),
  updateSource: async (id: string, spec: SourceSpec) =>
    view.source(
      required((await sources.updateSource({ id, spec: view.sourceInput(spec) })).source),
    ),
  deleteSource: (id: string) => sources.deleteSource({ id }),
  refreshSource: async (id: string) =>
    view.source(required((await sources.refreshSource({ id })).source)),
  previewSource: async (spec: SourceSpec, signal?: AbortSignal) =>
    view.sourcePreview(
      await sources.previewSource({ spec: view.sourceInput(spec) }, options(signal)),
    ),
  regions: async () => {
    const reply = await sources.listRegions({})
    return { regions: reply.regions.map(fields), notices: reply.notices }
  },
  ruleSets: async () => (await rules.listRuleSets({})).ruleSets.map(view.ruleSet),
  createRuleSet: async (spec: RuleSetSpec) =>
    view.ruleSet(required((await rules.createRuleSet({ spec: view.ruleInput(spec) })).ruleSet)),
  updateRuleSet: async (id: string, spec: RuleSetSpec) =>
    view.ruleSet(required((await rules.updateRuleSet({ id, spec: view.ruleInput(spec) })).ruleSet)),
  deleteRuleSet: (id: string) => rules.deleteRuleSet({ id }),
  refreshRuleSet: async (id: string) =>
    view.ruleSet(required((await rules.refreshRuleSet({ id })).ruleSet)),
  previewRuleSet: async (spec: RuleSetSpec, query = '', signal?: AbortSignal) =>
    view.rulePreview(
      await rules.previewRuleSet({ spec: view.ruleInput(spec), query }, options(signal)),
    ),
  geosite: async (url = '') => fields(await geo.listGeoSiteCodes({ url })),
  geo: async () => (await geo.listGeoDatabases({})).databases.map(view.database),
  refreshGeo: async (url: string) =>
    (await geo.refreshGeoDatabase({ url })).databases.map(view.database),
}

/** A device can request another output format through the same subscription link. */
export function linkURL(token: string, format = ''): string {
  const url = `${location.origin}/sub/${token}`
  return format ? `${url}?format=${encodeURIComponent(format)}` : url
}
