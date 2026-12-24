import { create } from '@bufbuild/protobuf'
import { Code, ConnectError } from '@connectrpc/connect'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { DraftConflictSchema } from '@/gen/mio/v1/profile_pb'
import { api } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { Inspection, Profile } from '@/lib/types'

import {
  change,
  fetchProfile,
  flush,
  isUnsaved,
  loadProfile,
  refreshInspection,
  resolveConflict,
  setText,
  setTextFrom,
  syncProfile,
  undo,
  unloadProfile,
  useEditor,
} from './editor'

const inspection: Inspection = {
  diagnostics: [],
  providers: {},
  ruleSets: {},
  nodes: [],
  groups: {},
}

// One profile, stored as the server does it.
const server = vi.hoisted(() => ({
  rev: 1,
  text: 'mode: rule\n',
  down: false,
  /** Stores a draft, but the connection breaks before it says so. */
  mute: false,
}))

vi.mock('@/lib/api', async (original) => ({
  ...(await original<typeof import('@/lib/api')>()),
  api: {
    inspect: async () => inspection,
    profile: async () => stored(),
    saveDraft: async (_id: string, text: string, rev: number) => {
      if (server.down) throw new ConnectError('磁盘已满', Code.Internal)
      if (rev !== server.rev) {
        const { rev: at, text: draft } = server
        throw new ConnectError('草稿已更新', Code.Aborted, undefined, [
          {
            desc: DraftConflictSchema,
            value: create(DraftConflictSchema, { rev: BigInt(at), text: draft }),
          },
        ])
      }
      server.text = text
      server.rev++
      if (server.mute) throw new ConnectError('连接中断', Code.Unavailable)
      return { rev: server.rev, inspection }
    },
  },
}))

const stored = (more: Partial<Profile> = {}) =>
  ({
    id: 'p1',
    name: '家里',
    draft: server.text,
    draftRev: server.rev,
    publishedBody: '',
    published: null,
    usage: '',
    ...more,
  }) as Profile

/** Someone else, such as an agent, saves a draft. */
function saveElsewhere(text: string) {
  server.text = text
  server.rev++
}

const state = useEditor.getState
const sync = async () => syncProfile(await fetchProfile('p1'))

beforeEach(() => {
  vi.useFakeTimers()
  Object.assign(server, { rev: 1, text: 'mode: rule\n', down: false, mute: false })
  loadProfile(stored())
})

afterEach(() => {
  unloadProfile()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('saving', () => {
  it('reports what could not be saved, and keeps it', async () => {
    server.down = true
    setText('mode: global\n')
    expect(await flush()).toBe(false)
    expect(state()).toMatchObject({
      text: 'mode: global\n',
      status: 'error',
      saveError: '磁盘已满',
    })

    server.down = false
    await vi.advanceTimersByTimeAsync(4000)
    expect(server.text).toBe('mode: global\n')
    expect(state().status).toBe('idle')
  })

  it('asks which draft to keep when both changed', async () => {
    saveElsewhere('mode: direct\n')
    setText('mode: global\n')
    expect(await flush()).toBe(false)
    expect(state().conflict).toEqual({ rev: 2, text: 'mode: direct\n' })

    resolveConflict('theirs')
    expect(state()).toMatchObject({ text: 'mode: direct\n', rev: 2, conflict: null })
    // Nothing typed here is lost for good.
    undo()
    expect(await flush()).toBe(true)
    expect(server.text).toBe('mode: global\n')
  })

  it('goes on from its own draft when the reply to a save was lost', async () => {
    server.mute = true
    setText('mode: global\n')
    expect(await flush()).toBe(false)
    setText('mode: global\nipv6: true\n')
    expect(await flush()).toBe(false)
    server.mute = false
    // The server is at the second one, which was never confirmed either.
    setText('mode: global\nipv6: false\n')
    await flush()
    await vi.runAllTimersAsync()
    expect(server.text).toBe('mode: global\nipv6: false\n')
    expect(state()).toMatchObject({ conflict: null, status: 'idle', saveError: null })

    // Neither is it a change made elsewhere.
    server.mute = true
    setText('mode: direct\n')
    await flush()
    server.mute = false
    expect(await sync()).toBe(false)
    await vi.runAllTimersAsync()
    expect(state()).toMatchObject({ rev: server.rev, saved: 'mode: direct\n', status: 'idle' })
    expect(isUnsaved()).toBe(false)
  })

  it('takes back what was undone, though its saving seemed to fail', async () => {
    server.mute = true
    setText('mode: global\n')
    await flush()
    undo()
    expect(isUnsaved()).toBe(true)
    server.mute = false
    await vi.runAllTimersAsync()
    expect(server.text).toBe('mode: rule\n')
    expect(state()).toMatchObject({ saved: 'mode: rule\n', status: 'idle', saveError: null })
  })

  it('has nothing left to report once a failed edit is undone', async () => {
    server.down = true
    setText('mode: global\n')
    await flush()
    undo()
    await vi.advanceTimersByTimeAsync(500)
    expect(state().status).toBe('error')
    server.down = false
    await vi.advanceTimersByTimeAsync(4000)
    expect(state()).toMatchObject({ status: 'idle', saveError: null })
    expect(await flush()).toBe(true)
  })

  it('replaces the other draft with an unchanged one that is kept', async () => {
    // Publishing finds the conflict here, with nothing to save.
    saveElsewhere('mode: direct\n')
    useEditor.setState({ status: 'conflict', conflict: { rev: server.rev, text: server.text } })
    resolveConflict('mine')
    expect(await flush()).toBe(true)
    expect(server).toMatchObject({ rev: 3, text: 'mode: rule\n' })
    expect(state()).toMatchObject({ rev: 3, saved: 'mode: rule\n', status: 'idle' })
  })
})

describe('changes made elsewhere', () => {
  it('are loaded when nothing is unsaved', async () => {
    saveElsewhere('mode: direct\n')
    expect(await sync()).toBe(true)
    expect(state()).toMatchObject({ text: 'mode: direct\n', saved: 'mode: direct\n', rev: 2 })
    expect(await sync()).toBe(false)
    undo()
    expect(state().text).toBe('mode: rule\n')
  })

  it('are a conflict with unsaved ones', async () => {
    saveElsewhere('mode: direct\n')
    setText('mode: global\n')
    expect(await sync()).toBe(false)
    expect(state()).toMatchObject({
      text: 'mode: global\n',
      conflict: { rev: 2, text: 'mode: direct\n' },
    })
    resolveConflict('mine')
    expect(await flush()).toBe(true)
    expect(server.text).toBe('mode: global\n')
  })

  it('are none when they end up the same', async () => {
    saveElsewhere('mode: global\n')
    setText('mode: global\n')
    const { past } = state()
    expect(await sync()).toBe(false)
    expect(state()).toMatchObject({ rev: 2, saved: 'mode: global\n', conflict: null })
    expect(state().past).toBe(past)
  })

  it('may bring back an earlier revision, from a backup', async () => {
    setText('mode: global\n')
    await flush()
    Object.assign(server, { rev: 1, text: 'mode: direct\n' })
    expect(await sync()).toBe(true)
    expect(state()).toMatchObject({ text: 'mode: direct\n', rev: 1 })
  })

  it('cannot be told from a reply older than a save made here', async () => {
    const again = vi.spyOn(queryClient, 'invalidateQueries')
    const late = await fetchProfile('p1')
    setText('mode: global\n')
    await flush()
    expect(await syncProfile(late)).toBe(false)
    expect(state()).toMatchObject({ text: 'mode: global\n', rev: 2, conflict: null })
    expect(again).toHaveBeenCalledWith({ queryKey: ['profile', 'p1'] })
  })

  it('include the name and what is published', async () => {
    const { since } = await fetchProfile('p1')
    const published = { number: 4, created: 9 } as Profile['published']
    await syncProfile({
      profile: stored({ name: '公司', published, publishedBody: server.text }),
      since,
    })
    expect(state()).toMatchObject({ name: '公司', publishedNumber: 4, published: server.text })
    expect(state().past).toEqual([])
  })
})

it('shows the syntax errors only the server finds, others as they are typed', async () => {
  const error = { level: 'error' as const, path: [], line: 1, message: '锚点的名称无效' }
  const inspect = vi.spyOn(api, 'inspect').mockResolvedValue({ ...inspection, error })
  // The parser here takes this one.
  setText('x: &默认 1\n')
  await refreshInspection()
  expect(state().inspection?.error).toEqual(error)
  setText('x: [\n')
  await refreshInspection()
  expect(state().inspection?.error).toBeUndefined()
  expect(inspect).toHaveBeenCalledTimes(2)
})

it('keeps rule sets that were unused before an edit', () => {
  const set = (id: string) => `  ${id}: {type: http, url: mio://rulesets/${id}}\n`
  const rules = 'rules:\n  - RULE-SET,used,DIRECT\n  - MATCH,DIRECT\n'
  setText('rule-providers:\n  # for later\n' + set('later') + set('used') + rules)
  change('编辑', (doc) => doc.set('mode', 'global'))
  expect(state().text).toContain(set('later') + set('used'))
  change('编辑', (doc) => doc.deleteIn(['rules', 0]))
  expect(state().text).toBe(
    'rule-providers:\n  # for later\n' + set('later') + 'rules:\n  - MATCH,DIRECT\nmode: global\n',
  )
})

it('takes the result of a request only for the text it was made from', () => {
  const from = state()
  expect(setTextFrom(from, 'mode: direct\n', '导入')).toBe(true)
  expect(setTextFrom(from, 'mode: global\n', '导入')).toBe(false)
  expect(state().text).toBe('mode: direct\n')
  loadProfile(stored({ id: 'p2' }))
  expect(setTextFrom(from, 'mode: global\n', '导入')).toBe(false)
})
