import { create, fromBinary, toBinary } from '@bufbuild/protobuf'
import { Code, ConnectError } from '@connectrpc/connect'
import { describe, it, expect, vi, afterEach } from 'vitest'

import {
  CompileResponseSchema,
  InspectionSchema,
  NoteKind,
  SettingKind,
  Severity,
  TargetSchema,
} from '@/gen/mio/v1/config_pb'
import {
  DraftConflictSchema,
  PublishDiagnosticsSchema,
  CreateProfileRequestSchema,
  CreateProfileResponseSchema,
  ProfileInfoSchema,
} from '@/gen/mio/v1/profile_pb'
import { RuleSetSchema } from '@/gen/mio/v1/rule_set_pb'
import { SourceSchema, SourceStatus, DropReason } from '@/gen/mio/v1/source_pb'
import { LogLevel, WatchLogsResponseSchema } from '@/gen/mio/v1/system_pb'

import { api, draftConflict, errorMessage, publishDiagnostics, setUnauthorizedHandler } from './api'
import {
  compiled,
  inspection,
  logPage,
  profileInfo,
  ruleInput,
  ruleSet,
  source,
  sourceInput,
  SUM,
  target,
  usageInput,
} from './messages'
import type { SourceSpec, RuleSetSpec } from './types'

describe('panel messages', () => {
  it('keeps multi-valued headers, explicit false and ordered renames through binary encoding', () => {
    const spec: SourceSpec = {
      kind: 'subscription',
      name: 'A',
      url: 'https://example.org',
      interval: 3600,
      header: { 'X-Mio': ['one', 'two'] },
      set: { udp: true, tfo: false },
      flag: 'remove',
      rename: [
        { pattern: 'a', target: '' },
        { pattern: 'b', target: 'c' },
      ],
    }
    const item = create(SourceSchema, {
      id: 'a',
      rev: 3n,
      spec: sourceInput(spec),
      state: { status: SourceStatus.OK, count: 2 },
    })
    const { id, rev, created, updated, users, state, ...result } = source(
      fromBinary(SourceSchema, toBinary(SourceSchema, item)),
    )
    expect({ id, rev, created, updated, users }).toEqual({
      id: 'a',
      rev: 3,
      created: 0,
      updated: 0,
      users: [],
    })
    expect(state.total ?? state.count).toBe(2)
    expect(result).toStrictEqual(spec)
  })
  it('keeps empty optional fields out of manual rule sets', () => {
    const spec: RuleSetSpec = {
      kind: 'manual',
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
        preview: [
          { index: 0, node: { name: 'tokyo' } },
          { index: 1, node: { name: 'hk', original: 'Hong Kong' }, dropped: DropReason.EXCLUDE },
        ],
      }),
    )
    expect(result.nodes[0]?.original).toBeUndefined()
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
  it('reads the settings of a client and what is different in its files', () => {
    const ipVersion = {
      path: ['dns', 'ipversion_prefer'],
      kind: SettingKind.CHOICE,
      options: [{ value: '4', label: 'IPv4' }],
      also: { four: '4' },
      anyCase: true,
    }
    const { settings, groupSettings } = target(
      create(TargetSchema, {
        settings: [{ title: 'DNS', settings: [ipVersion] }],
        groupSettings: [{ path: ['policy'], kind: SettingKind.TEXT }],
      }),
    )
    expect(settings[0]?.settings[0]).toMatchObject({ ...ipVersion, kind: 'choice' })
    expect(groupSettings[0]).toMatchObject({ path: ['policy'], kind: 'text', options: [] })
    expect(JSON.stringify([settings, groupSettings])).not.toContain('$typeName')

    const path = [{ segment: { case: 'key' as const, value: 'rules' } }]
    const first = { segment: { case: 'index' as const, value: 0 } }
    const reply = create(CompileResponseSchema, {
      text: '{}',
      bytes: 2n,
      gzip: 1n,
      notes: [
        { kind: NoteKind.LOST, path: [...path, first], message: 'a' },
        { kind: NoteKind.CHANGED, path, message: 'b' },
      ],
    })
    expect(compiled(reply)).toEqual({
      text: '{}',
      bytes: 2,
      gzip: 1,
      notes: [
        { kind: 'lost', path: ['rules', 0], message: 'a' },
        { kind: 'changed', path: ['rules'], message: 'b' },
      ],
    })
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
})
