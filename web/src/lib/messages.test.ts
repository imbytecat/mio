import { create, fromBinary, toBinary } from '@bufbuild/protobuf'
import { Code, ConnectError } from '@connectrpc/connect'
import { describe, it, expect, vi, afterEach } from 'vitest'

import { InspectionSchema, Severity } from '@/gen/mio/v1/config_pb'
import {
  DraftConflictSchema,
  PublishDiagnosticsSchema,
  CreateProfileRequestSchema,
  CreateProfileResponseSchema,
  ProfileInfoSchema,
} from '@/gen/mio/v1/profile_pb'
import { RuleSetSchema } from '@/gen/mio/v1/rule_set_pb'
import {
  DropReason,
  PreviewSourceResponseSchema,
  SourceSchema,
  SourceStatus,
} from '@/gen/mio/v1/source_pb'
import { LogLevel, WatchLogsResponseSchema } from '@/gen/mio/v1/system_pb'

import {
  api,
  draftConflict,
  errorMessage,
  publishDiagnostics,
  setUnauthorizedHandler,
  setUpdatedHandler,
} from './api'
import {
  inspection,
  logPage,
  profileInfo,
  ruleInput,
  ruleSet,
  source,
  sourceInput,
  sourcePreview,
  SUM,
  usageInput,
} from './messages'
import type { SourceSpec, RuleSetSpec } from './types'

describe('panel messages', () => {
  it('keeps multi-valued headers, explicit false and ordered renames through binary encoding', () => {
    const spec: SourceSpec = {
      kind: 'subscription',
      key: 'a',
      name: 'A',
      url: 'https://example.org',
      interval: 3600,
      disabled: true,
      header: { 'X-Mio': ['one', 'two'] },
      set: { udp: true, tfo: false },
      flag: 'remove',
      rename: [
        { pattern: 'a', target: '' },
        { pattern: 'b', target: 'c' },
      ],
      script: 'function main() {}\n',
      variables: { password: { value: 'x', secret: true }, region: { value: 'US', secret: false } },
    }
    const item = create(SourceSchema, {
      id: 'a',
      rev: 3n,
      spec: sourceInput(spec),
      state: { status: SourceStatus.OK, count: 2 },
    })
    const { id, rev, created, updated, users, shares, state, ...result } = source(
      fromBinary(SourceSchema, toBinary(SourceSchema, item)),
    )
    expect({ id, rev, created, updated, users, shares }).toEqual({
      id: 'a',
      rev: 3,
      created: 0,
      updated: 0,
      users: [],
      shares: [],
    })
    expect(state.total ?? state.count).toBe(2)
    expect(result).toStrictEqual(spec)
  })
  it('says how the script of a source did, if it has one', () => {
    const state = { status: SourceStatus.OK }
    const requests = [{ method: 'GET', url: 'https://a.example', status: 200, error: '' }]
    const said = { console: '83\n', variables: ['password'], error: '', line: 0, temporary: false }
    const script = { ...said, requests }
    const shown = (view: object) =>
      sourcePreview(create(PreviewSourceResponseSchema, { state, ...view }))
    expect(shown({ script }).script).toStrictEqual(script)
    expect(shown({})).not.toHaveProperty('script')
  })
  it('keeps empty optional fields out of manual rule sets', () => {
    const spec: RuleSetSpec = {
      kind: 'manual',
      key: 'rules',
      name: 'Rules',
      text: 'example.net',
    }
    const item = create(RuleSetSchema, {
      id: 'r',
      spec: ruleInput(spec),
      state: { status: SourceStatus.LOCAL },
    })
    const mapped = ruleSet(item)
    expect(mapped).toMatchObject(spec)
    expect(mapped).not.toHaveProperty('url')
    expect(mapped).not.toHaveProperty('interval')
    expect(JSON.stringify(mapped)).not.toContain('$typeName')
  })
  it('keeps node names and dropped rows distinct, including zero-based row indices', () => {
    const result = inspection(
      create(InspectionSchema, {
        nodes: [{ name: 'tokyo' }],
        off: [
          {
            node: { name: 'JP osaka', given: 'osaka', provider: 'home', index: 2 },
            dropped: DropReason.DISABLED,
            inLibrary: true,
          },
          { node: { name: 'paused' } },
        ],
        preview: [
          { index: 0, node: { name: 'tokyo' } },
          { index: 1, node: { name: 'hk', original: 'Hong Kong' }, dropped: DropReason.EXCLUDE },
        ],
      }),
    )
    expect(result.nodes[0]).not.toHaveProperty('original')
    expect(result.nodes[0]).not.toHaveProperty('given')
    expect(result.off).toMatchObject([
      {
        name: 'JP osaka',
        given: 'osaka',
        provider: 'home',
        index: 2,
        dropped: 'disabled',
        inLibrary: true,
      },
      { name: 'paused' },
    ])
    expect(result.off[1]).not.toHaveProperty('dropped')
    expect(result.off[1]).not.toHaveProperty('inLibrary')
    expect(result.preview?.[0]?.original ?? result.preview?.[0]?.name).toBe('tokyo')
    expect(result.preview?.[0]?.dropped).toBeUndefined()
    expect(result.preview?.[1]).toMatchObject({
      index: 1,
      dropped: 'exclude',
      original: 'Hong Kong',
    })
  })
  it('retains typed draft conflicts and diagnostic paths with numeric index zero', () => {
    const conflict = new ConnectError('草稿冲突', Code.Aborted, undefined, [
      { desc: DraftConflictSchema, value: { rev: 123n, text: 'old' } },
    ])
    expect(draftConflict(conflict)).toEqual({ rev: 123, text: 'old' })
    expect(draftConflict(new ConnectError('版本变更', Code.Aborted))).toBeUndefined()
    expect(errorMessage(conflict)).toBe('草稿冲突')
    const failed = new ConnectError('校验失败', Code.FailedPrecondition, undefined, [
      {
        desc: PublishDiagnosticsSchema,
        value: {
          diagnostics: [
            {
              message: 'err',
              level: Severity.ERROR,
              path: [
                { segment: { case: 'key', value: 'rules' } },
                { segment: { case: 'index', value: 0 } },
              ],
            },
          ],
        },
      },
    ])
    expect(publishDiagnostics(failed)).toEqual([
      { level: 'error', message: 'err', path: ['rules', 0] },
    ])
  })
  it('has a string for whose traffic devices show, and an answer for each', () => {
    const shown = (usage: string) => {
      const info = create(ProfileInfoSchema, { usage: usageInput(usage) })
      return profileInfo(fromBinary(ProfileInfoSchema, toBinary(ProfileInfoSchema, info)))
    }
    expect(['', SUM, 'k3f9x2m7qd'].map((usage) => shown(usage).usage)).toEqual([
      '',
      SUM,
      'k3f9x2m7qd',
    ])
  })
  it('preserves the log cursor across stream batches and rejects unsafe values', () => {
    const response = create(WatchLogsResponseSchema, {
      level: LogLevel.INFO,
      entries: [{ seq: 1700000000000001n, time: 1700000000000n, level: LogLevel.WARN }],
    })
    expect(logPage(response).entries[0]).toMatchObject({
      seq: 1700000000000001,
      time: 1700000000000,
      level: 'warn',
    })
    response.entries[0]!.seq = 2n ** 53n
    expect(() => logPage(response)).toThrow(ConnectError)
  })
})

describe('Connect-Web transport', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    setUnauthorizedHandler(() => {})
    setUpdatedHandler(() => {})
  })
  it('uses binary messages and a typed template selection with an empty source list', async () => {
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      expect(url).toBe('/api/mio.v1.ProfileService/CreateProfile')
      expect(init.method).toBe('POST')
      const headers = new Headers(init.headers)
      expect(headers.get('Content-Type')).toBe('application/proto')
      expect(headers.get('Connect-Protocol-Version')).toBe('1')
      const request = fromBinary(CreateProfileRequestSchema, init.body as Uint8Array)
      expect(request.input).toMatchObject({
        case: 'template',
        value: { id: 'minimal', sourceIds: [] },
      })
      const response = create(CreateProfileResponseSchema, {
        profile: { info: { id: 'test', name: request.name, draftRev: 1n } },
      })
      return new Response(toBinary(CreateProfileResponseSchema, response).slice(), {
        headers: { 'Content-Type': 'application/proto' },
      })
    })
    vi.stubGlobal('fetch', fetch)
    const profile = await api.createProfile('Example', {
      case: 'template',
      value: { id: 'minimal', sourceIds: [] },
    })
    expect(profile).toMatchObject({ name: 'Example', draftRev: 1, published: null })
    expect(fetch).toHaveBeenCalledTimes(1)
  })
  it('treats errors from login and setup separately from expired sessions', async () => {
    const expired = vi.fn()
    setUnauthorizedHandler(expired)
    vi.stubGlobal('fetch', async () =>
      Response.json({ code: 'unauthenticated', message: '凭据无效' }, { status: 401 }),
    )
    await expect(api.login('test')).rejects.toMatchObject({ code: Code.Unauthenticated })
    await expect(api.setup('test', 'test')).rejects.toMatchObject({ code: Code.Unauthenticated })
    expect(expired).not.toHaveBeenCalled()
    await expect(api.profiles()).rejects.toMatchObject({ code: Code.Unauthenticated })
    expect(expired).toHaveBeenCalledTimes(1)
  })
  it('notices that the server has another panel, even from what it cannot read', async () => {
    const updated = vi.fn()
    setUpdatedHandler(updated)
    const answered = async (headers: Record<string, string>) => {
      vi.stubGlobal('fetch', async () => new Response('?', { headers }))
      await expect(api.system()).rejects.toThrow()
      return updated.mock.calls.length
    }
    expect(await answered({ 'Mio-Panel': 'one' })).toBe(0)
    // As from a proxy, while Mio restarts.
    expect(await answered({})).toBe(0)
    expect(await answered({ 'Mio-Panel': 'one' })).toBe(0)
    expect(await answered({ 'Mio-Panel': 'two' })).toBe(1)
    expect(await answered({ 'Mio-Panel': 'two' })).toBe(1)
  })
})
