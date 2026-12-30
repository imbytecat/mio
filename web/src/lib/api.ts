import type { MessageInitShape } from '@bufbuild/protobuf'
import { Code, ConnectError, createClient, type Interceptor } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'

import { ConfigService, Network } from '@/gen/mio/v1/config_pb'
import { DeviceService } from '@/gen/mio/v1/device_pb'
import { GeoService } from '@/gen/mio/v1/geo_pb'
import { McpKeyService, type McpAccess } from '@/gen/mio/v1/mcp_key_pb'
import {
  type CreateProfileRequestSchema,
  DraftConflictSchema,
  OnlyNodesSchema,
  ProfileService,
  PublishDiagnosticsSchema,
} from '@/gen/mio/v1/profile_pb'
import { RuleSetService } from '@/gen/mio/v1/rule_set_pb'
import { SessionService } from '@/gen/mio/v1/session_pb'
import {
  InvalidNodeSchema,
  InvalidRuleSchema,
  InvalidScriptSchema,
  SourceService,
} from '@/gen/mio/v1/source_pb'
import { SystemService } from '@/gen/mio/v1/system_pb'

import { byKind } from './library'
import * as view from './messages'
import type { BackupCounts, DeviceSpec, Regions, RuleSetSpec, SourceSpec } from './types'

let onUnauthorized: () => void = () => {}
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn
}

let onUpdated: () => void = () => {}
/** Sets what to do once the server has another panel than the one that is open. */
export function setUpdatedHandler(fn: () => void) {
  onUpdated = fn
}

/** Which panel the server has. */
let panel: string | null = null

/** A server of another version may answer what cannot be read here, but it always says which panel it has. */
const request: typeof fetch = async (...args) => {
  const res = await fetch(...args)
  const before = panel
  panel = res.headers.get('Mio-Panel') ?? before
  if (before && panel !== before) onUpdated()
  return res
}

/** How often someone signed in here. */
let logins = 0

/** What to do when a request from now on is refused, unless someone signs in before its answer. */
function whenRefused(): () => void {
  const at = logins
  return () => {
    if (at === logins) onUnauthorized()
  }
}

/** Signs in with a request. */
async function signIn(request: Promise<unknown>) {
  await request
  logins++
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

/** Whether asking the same again may help: not when the server refuses what it was asked. */
export const mayPass = (err: unknown): boolean => !isCode(err, Code.InvalidArgument)

export function draftConflict(err: unknown) {
  if (!isCode(err, Code.Aborted)) return
  const detail = err.findDetails(DraftConflictSchema)[0]
  return detail ? { rev: view.safeNumber(detail.rev), text: detail.text } : undefined
}

export function publishDiagnostics(err: unknown) {
  if (!isCode(err, Code.FailedPrecondition)) return
  return err.findDetails(PublishDiagnosticsSchema)[0]?.diagnostics.map(view.diagnostic)
}

/** Whether something is no config because it has nothing but nodes. */
export const isOnlyNodes = (err: unknown): boolean =>
  isCode(err, Code.InvalidArgument) && err.findDetails(OnlyNodesSchema).length > 0

/** What a config has the expression under that the server cannot read, when that is why it refused. */
export function invalidRule(err: unknown): string | undefined {
  if (!isCode(err, Code.InvalidArgument)) return
  return err.findDetails(InvalidRuleSchema)[0]?.key
}

/** The node no client could use, when that is why the server refused, and the setting that is wrong if it is one. */
export function invalidNode(
  err: unknown,
): { name: string; key: string; reason: string } | undefined {
  if (!isCode(err, Code.InvalidArgument)) return
  return err.findDetails(InvalidNodeSchema)[0]
}

/** The line in which a script is wrong, 0 for no certain one, when that is why the server refused. */
export function invalidScript(err: unknown): number | undefined {
  if (!isCode(err, Code.InvalidArgument)) return
  return err.findDetails(InvalidScriptSchema)[0]?.line
}

const sessionInterceptor: Interceptor = (next) => async (req) => {
  const refused = whenRefused()
  try {
    return await next(req)
  } catch (err) {
    if (
      !req.stream &&
      isCode(err, Code.Unauthenticated) &&
      req.method !== SessionService.method.login &&
      req.method !== SessionService.method.setup
    ) {
      refused()
    }
    throw err
  }
}

const transport = createConnectTransport({
  baseUrl: '/api',
  useBinaryFormat: true,
  interceptors: [sessionInterceptor],
  fetch: request,
})
const auth = createClient(SessionService, transport)
const keys = createClient(McpKeyService, transport)
const system = createClient(SystemService, transport)
const profiles = createClient(ProfileService, transport)
const devices = createClient(DeviceService, transport)
const config = createClient(ConfigService, transport)
const sources = createClient(SourceService, transport)
const rules = createClient(RuleSetService, transport)
const geo = createClient(GeoService, transport)

// File upload bypasses message framing so the server can stream it to disk.
async function restoreBackup(file: Blob): Promise<BackupCounts> {
  const refused = whenRefused()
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
  if (res.status === 401) refused()
  if (!res.ok) {
    const body = await res.json().catch(() => null)
    throw new Error(typeof body?.message === 'string' ? body.message : '无法恢复备份')
  }
  return res.json()
}

async function* watchLogs(after: number, signal: AbortSignal) {
  const refused = whenRefused()
  try {
    for await (const batch of system.watchLogs({ after: BigInt(after) }, options(signal))) {
      yield view.logPage(batch)
    }
  } catch (err) {
    if (!signal.aborted && isCode(err, Code.Unauthenticated)) refused()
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
  login: (password: string) => signIn(auth.login({ password })),
  setup: (code: string, password: string) => signIn(auth.setup({ code, password })),
  logout: () => auth.logout({}),
  changePassword: (current: string, next: string) => auth.changePassword({ current, next }),
  sessions: async () => (await auth.listSessions({})).sessions.map(view.session),
  revokeSession: (id: string) => auth.revokeSession({ id }),
  revokeOtherSessions: () => auth.revokeOtherSessions({}),
  system: async () => view.systemInfo(await system.getSystemInfo({})),
  checkUpdate: async () => fields(await system.checkUpdate({})),
  installUpdate: (version: string) => system.installUpdate({ version }),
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
  /** What is wrong with the versions devices get, by the ID of the profile. */
  problems: async () =>
    Object.fromEntries(
      (await profiles.listProblems({})).profiles.map((p) => [
        p.profileId,
        p.problems.map(view.diagnostic),
      ]),
    ),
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
  setUsage: (id: string, usage: string) =>
    profiles.setProfileUsage({ id, usage: view.usageInput(usage) }),
  publish: async (id: string, rev: number, note: string) =>
    view.versionInfo(required((await profiles.publish({ id, rev: BigInt(rev), note })).version)),
  versions: async (profileId: string) =>
    (await profiles.listVersions({ profileId })).versions.map(view.versionInfo),
  /** The text of a published version. */
  version: async (profileId: string, number: number) =>
    (await profiles.getVersion({ profileId, number })).body,

  /** Those with the config of a profile or, for '', the shares. */
  devices: async (profileId: string) =>
    (await devices.listDevices({ profileId })).devices.map(view.device),
  createDevice: async (spec: DeviceSpec) =>
    view.device(required((await devices.createDevice(spec)).device)),
  updateDevice: async (id: string, spec: DeviceSpec) =>
    view.device(required((await devices.updateDevice({ id, ...spec })).device)),
  rotateDevice: async (id: string) =>
    view.device(required((await devices.rotateDevice({ id })).device)),
  deleteDevice: (id: string) => devices.deleteDevice({ id }),
  visits: async (deviceId: string) =>
    (await devices.listVisits({ deviceId })).visits.map(view.visit),

  /** `ask` for the nodes of a provider before and after, or to look at it as publishing does. */
  inspect: async (
    text: string,
    ask: { previewProvider?: string; wait?: boolean } = {},
    signal?: AbortSignal,
  ) =>
    view.inspection(required((await config.inspect({ text, ...ask }, options(signal))).inspection)),
  resolve: async (
    text: string,
    destination: string,
    network: 'tcp' | 'udp',
    signal?: AbortSignal,
  ) =>
    view.resolution(
      await config.resolve(
        { text, destination, network: view.valueOf(Network, network) },
        options(signal),
      ),
    ),
  convertNodes: async (text: string, signal?: AbortSignal) => {
    const reply = await config.convertNodes({ text }, options(signal))
    return {
      format: reply.format,
      proxies: reply.proxies.map(fields),
      skipped: reply.skipped.map(fields),
    }
  },
  convertRules: async (text: string, signal?: AbortSignal) =>
    view.convertedRules(await config.convertRules({ text }, options(signal))),
  /** The file devices get of a text. */
  compile: async (text: string, signal?: AbortSignal) =>
    view.compiled(await config.compile({ text }, options(signal))),
  /** A text as it can go to others. */
  share: async (text: string, signal?: AbortSignal) =>
    fields(await config.share({ text }, options(signal))),
  adopt: async (text: string, name: string) => {
    const reply = await config.adopt({ text, name })
    return {
      text: reply.text,
      ruleSets: fields(required(reply.ruleSets)),
      sources: fields(required(reply.sources)),
      removed: reply.removed,
      rekeyed: reply.rekeyed.map(fields),
    }
  },

  sources: async () => byKind((await sources.listSources({})).sources.map(view.source)),
  createSource: async (spec: SourceSpec) =>
    view.source(required((await sources.createSource({ spec: view.sourceInput(spec) })).source)),
  /** Fails with ABORTED when it has another revision than `rev` by now. */
  updateSource: async (id: string, rev: number, spec: SourceSpec) =>
    view.source(
      required(
        (await sources.updateSource({ id, rev: BigInt(rev), spec: view.sourceInput(spec) })).source,
      ),
    ),
  deleteSource: (id: string) => sources.deleteSource({ id }),
  reorderSources: (ids: string[]) => sources.reorderSources({ ids }),
  refreshSource: async (id: string) =>
    view.source(required((await sources.refreshSource({ id })).source)),
  /** What a spec gives before it is saved, for the source with an ID or, for '', a new one. */
  previewSource: async (id: string, spec: SourceSpec, signal?: AbortSignal) =>
    view.sourcePreview(
      await sources.previewSource({ id, spec: view.sourceInput(spec) }, options(signal)),
    ),
  /** Has the script of a spec run, which goes on after the answer. The preview tells how it did. */
  runScript: async (id: string, spec: SourceSpec) =>
    view.sourcePreview(
      await sources.previewSource({ id, spec: view.sourceInput(spec), run: true }),
    ),
  /** What came for a request of the script, by its place in the preview. */
  sourceContent: async (id: string, spec: SourceSpec, request: number, signal?: AbortSignal) =>
    fields(
      await sources.getSourceContent(
        { id, spec: view.sourceInput(spec), request },
        options(signal),
      ),
    ),
  regions: async (): Promise<Regions> => {
    const reply = await sources.listRegions({})
    return {
      regions: reply.regions.map(fields),
      notices: reply.notices,
      personal: reply.personal.split('|'),
    }
  },
  ruleSets: async () => byKind((await rules.listRuleSets({})).ruleSets.map(view.ruleSet)),
  createRuleSet: async (spec: RuleSetSpec) =>
    view.ruleSet(required((await rules.createRuleSet({ spec: view.ruleInput(spec) })).ruleSet)),
  /** The same for a rule set. */
  updateRuleSet: async (id: string, rev: number, spec: RuleSetSpec) =>
    view.ruleSet(
      required(
        (await rules.updateRuleSet({ id, rev: BigInt(rev), spec: view.ruleInput(spec) })).ruleSet,
      ),
    ),
  deleteRuleSet: (id: string) => rules.deleteRuleSet({ id }),
  reorderRuleSets: (ids: string[]) => rules.reorderRuleSets({ ids }),
  refreshRuleSet: async (id: string) =>
    view.ruleSet(required((await rules.refreshRuleSet({ id })).ruleSet)),
  /** The same for a rule set, and the rules of it that a query finds. */
  previewRuleSet: async (id: string, spec: RuleSetSpec, query = '', signal?: AbortSignal) =>
    view.rulePreview(
      await rules.previewRuleSet({ id, spec: view.ruleInput(spec), query }, options(signal)),
    ),
  geosite: async () => fields(await geo.listGeoSiteCodes({})),
  geo: async () => (await geo.listGeoDatabases({})).databases.map(view.database),
  /** Downloads it from another address, and from there on when that works; '' is the default one. */
  updateGeo: async (name: string, url: string) =>
    view.database(required((await geo.updateGeoDatabase({ name, url })).database)),
  refreshGeo: async (name: string) =>
    view.database(required((await geo.refreshGeoDatabase({ name })).database)),
}
