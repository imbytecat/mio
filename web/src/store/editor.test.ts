import { create } from '@bufbuild/protobuf'
import { Code, ConnectError } from '@connectrpc/connect'
import { toast } from 'sonner'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { DraftConflictSchema } from '@/gen/mio/v1/profile_pb'
import { api } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { Inspection, Profile } from '@/lib/types'

import {
  change,
  fetchProfile,
  flush,
  forgetProfile,
  isUnsaved,
  loadProfile,
  redo,
  refreshInspection,
  resolveConflict,
  setText,
  setTextFrom,
  syncProfile,
  undo,
  undoable,
  unloadProfile,
  useEditor,
} from './editor'

const inspection: Inspection = {
  diagnostics: [],
  providers: {},
  ruleSets: {},
  nodes: [],
  off: [],
  groups: {},
}

// One profile, stored as the server does it.
const server = vi.hoisted(() => ({
  rev: 1,
  text: 'mode: rule\n',
  down: false,
  /** Someone has deleted the profile. */
  gone: false,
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
      if (server.gone) throw new ConnectError('指定的项目不存在', Code.NotFound)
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
  Object.assign(server, { rev: 1, text: 'mode: rule\n', down: false, gone: false, mute: false })
  loadProfile(stored())
})

afterEach(() => {
  unloadProfile()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('saving', () => {
  it('waits for a pause in what is typed, and not after other edits', async () => {
    for (const text of ['mode: g\n', 'mode: gl\n']) {
      setText(text, '编辑', 'yaml')
      await vi.advanceTimersByTimeAsync(400)
    }
    expect(server.text).toBe('mode: rule\n')
    await vi.advanceTimersByTimeAsync(100)
    expect(server.text).toBe('mode: gl\n')
    change('编辑', (doc) => doc.set('mode', 'global'))
    await vi.advanceTimersByTimeAsync(0)
    expect(server.text).toBe('mode: global\n')
    expect(state()).toMatchObject({ inspected: 'mode: global\n', status: 'idle' })
  })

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

  it('does not try again when the profile is gone', async () => {
    server.gone = true
    setText('mode: global\n')
    expect(await flush()).toBe(false)
    expect(state()).toMatchObject({ text: 'mode: global\n', status: 'gone' })
    server.gone = false
    await vi.runAllTimersAsync()
    expect(server.text).toBe('mode: rule\n')
    forgetProfile('p1')
    expect(state()).toMatchObject({ profileId: null, status: 'idle' })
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

  it('goes on from its own draft after a long time without a connection', async () => {
    server.mute = true
    setText('mode: global\n')
    expect(await flush()).toBe(false)
    server.mute = false
    server.down = true
    setText('mode: direct\n')
    // It tries again and again.
    await vi.advanceTimersByTimeAsync(20 * 60_000)
    expect(state().status).toBe('error')

    server.down = false
    await vi.advanceTimersByTimeAsync(5000)
    expect(state()).toMatchObject({ status: 'idle', conflict: null })
    expect(server.text).toBe('mode: direct\n')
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
    // Neither of them is lost for good.
    undo()
    expect(await flush()).toBe(true)
    expect(server.text).toBe('mode: direct\n')
    redo()
    expect(state().text).toBe('mode: global\n')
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
  expect(state().unreadable).toEqual(error)
  // What was known before still is.
  expect(state().inspection).toEqual(inspection)
  setText('x: [\n')
  await refreshInspection()
  expect(state().unreadable).toBeNull()
  expect(inspect).toHaveBeenCalledTimes(2)
})

describe('while the YAML has an error', () => {
  const broken = 'mode: [rule\n'

  it('shows the last text that could be read', () => {
    setText('mode: global\n')
    setText(broken)
    setText(broken + 'ipv6: true\n')
    expect(state()).toMatchObject({ readable: 'mode: global\n', text: broken + 'ipv6: true\n' })
    undo()
    undo()
    setText('mode: direct\n')
    expect(state().readable).toBe('mode: direct\n')
  })

  it('shows what is published when the draft came with it, or nothing', () => {
    const published = { number: 1, created: 1 } as Profile['published']
    unloadProfile()
    loadProfile(stored({ draft: broken, publishedBody: 'mode: direct\n', published }))
    expect(state().readable).toBe('mode: direct\n')
    for (const more of [{}, { publishedBody: broken, published }]) {
      unloadProfile()
      loadProfile(stored({ draft: broken, ...more }))
      expect(state().readable).toBeNull()
    }
  })

  it('goes on asking about what it shows', async () => {
    const busy = { ...inspection, providers: { 机场: { status: 'pending' as const, count: 0 } } }
    const inspect = vi.spyOn(api, 'inspect').mockResolvedValue(busy)
    const error = { level: 'error' as const, path: [], line: 1, message: '缺少 ]' }
    vi.spyOn(api, 'saveDraft').mockResolvedValue({ rev: 2, inspection: { ...inspection, error } })
    await refreshInspection()
    setText(broken)
    await vi.advanceTimersByTimeAsync(1000)
    expect(state()).toMatchObject({ saved: broken, inspection: busy, unreadable: null })
    inspect.mockResolvedValue(inspection)
    await vi.advanceTimersByTimeAsync(2000)
    expect(inspect).toHaveBeenLastCalledWith('mode: rule\n')
    expect(state().inspection).toEqual(inspection)
  })
})

describe('what is known of the draft', () => {
  const refused = (code: Code) => new ConnectError('连接中断', code)

  it('is asked for until the server says it', async () => {
    unloadProfile()
    const inspect = vi.spyOn(api, 'inspect').mockRejectedValue(refused(Code.Unavailable))
    loadProfile(stored())
    await vi.advanceTimersByTimeAsync(100)
    expect(state()).toMatchObject({ inspection: null, unchecked: '连接中断' })
    await vi.advanceTimersByTimeAsync(4000)
    expect(inspect).toHaveBeenCalledTimes(2)
    inspect.mockResolvedValue(inspection)
    await vi.advanceTimersByTimeAsync(4000)
    expect(state()).toMatchObject({ inspection, unchecked: null })
    await vi.advanceTimersByTimeAsync(60_000)
    expect(inspect).toHaveBeenCalledTimes(3)
  })

  it('has to wait until one has signed in again', async () => {
    const inspect = vi.spyOn(api, 'inspect').mockRejectedValue(refused(Code.Unauthenticated))
    await refreshInspection()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(inspect).toHaveBeenCalledOnce()
    // That brings the profile anew.
    inspect.mockResolvedValue(inspection)
    await sync()
    await vi.advanceTimersByTimeAsync(0)
    expect(state()).toMatchObject({ inspection, unchecked: null })
  })

  it('is asked for again with the same draft, as its sources may have changed', async () => {
    await refreshInspection()
    const more = { ...inspection, providers: { 机场: { status: 'ok' as const, count: 3 } } }
    vi.spyOn(api, 'inspect').mockResolvedValue(more)
    expect(await sync()).toBe(false)
    await vi.advanceTimersByTimeAsync(0)
    expect(state().inspection).toEqual(more)
  })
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

it('offers to take back only the last change', () => {
  const dismiss = vi.spyOn(toast, 'dismiss').mockReturnValue('')
  loadProfile(stored({ draft: 'a: 1\n' }))
  setText('a: 2\n')
  const first = undoable()
  expect(dismiss).not.toHaveBeenCalled()

  setText('a: 3\n')
  expect(dismiss).toHaveBeenLastCalledWith(first.id)
  first.action.onClick()
  expect(useEditor.getState().text).toBe('a: 3\n')

  const second = undoable()
  second.action.onClick()
  expect(useEditor.getState().text).toBe('a: 2\n')
  // As with a double click.
  second.action.onClick()
  expect(useEditor.getState().text).toBe('a: 2\n')
  expect(dismiss).toHaveBeenCalledTimes(2)
  dismiss.mockRestore()
})
