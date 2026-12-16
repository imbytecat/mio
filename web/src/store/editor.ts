import { useMemo } from 'react'
import { create } from 'zustand'

import { api, ApiError, errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'
import { pruneRuleSets } from '@/lib/rulesets'
import type { Diagnostic, Inspection, Profile } from '@/lib/types'
import { describeYamlError, edit, outboundNames, parseDoc, type Doc } from '@/lib/yaml'

interface Entry {
  text: string
  label: string
}

type SaveStatus = 'idle' | 'saving' | 'error' | 'conflict'

interface EditorState {
  profileId: string | null
  name: string
  /** The draft as edited in this browser. */
  text: string
  /** The draft as last stored on the server, at revision rev. */
  saved: string
  rev: number
  published: string
  publishedNumber: number | null
  publishedAt: number
  /** Whose traffic and expiry devices are shown; see ProfileInfo.usage. */
  usage: string
  status: SaveStatus
  saveError: string | null
  conflict: { rev: number; text: string } | null
  inspection: Inspection | null
  past: Entry[]
  future: Entry[]
  lastEdit: { key: string; at: number } | null
}

const initial: EditorState = {
  profileId: null,
  name: '',
  text: '',
  saved: '',
  rev: 0,
  published: '',
  publishedNumber: null,
  publishedAt: 0,
  usage: '',
  status: 'idle',
  saveError: null,
  conflict: null,
  inspection: null,
  past: [],
  future: [],
  lastEdit: null,
}

export const useEditor = create<EditorState>()(() => initial)

const get = useEditor.getState
const set = useEditor.setState

const HISTORY_LIMIT = 200
const SAVE_DELAY = 500

// ---------------------------------------------------------------------------
// Saving

let timer: ReturnType<typeof setTimeout> | null = null
let inflight: Promise<void> | null = null

function scheduleSave(delay = SAVE_DELAY) {
  if (timer) clearTimeout(timer)
  timer = setTimeout(() => {
    timer = null
    void save()
  }, delay)
}

async function save(): Promise<void> {
  while (inflight) await inflight
  const s = get()
  if (!s.profileId || s.conflict || s.text === s.saved) {
    if (s.status === 'saving') set({ status: 'idle' })
    return
  }
  const { profileId: id, text, rev } = s
  set({ status: 'saving' })
  inflight = (async () => {
    try {
      const res = await api.saveDraft(id, text, rev)
      if (get().profileId !== id) return
      const pending = get().text !== text
      set({ rev: res.rev, saved: text, status: pending ? 'saving' : 'idle', saveError: null })
      setInspection(res.inspection)
      if (pending) scheduleSave(0)
      // The global library rows show the profiles using each resource.
      for (const kind of ['sources', 'rulesets']) {
        const refs = (v: string) =>
          v.match(new RegExp('mio://' + kind + '/[a-z0-9]+', 'gi'))?.join('|')
        if (refs(s.saved) !== refs(text)) void queryClient.invalidateQueries({ queryKey: [kind] })
      }
      void queryClient.invalidateQueries({ queryKey: ['profiles'] })
    } catch (err) {
      if (get().profileId !== id) return
      if (err instanceof ApiError && err.status === 409) {
        const rev = Number(err.details['rev'])
        const theirs = typeof err.details['text'] === 'string' ? err.details['text'] : ''
        set({ status: 'conflict', conflict: { rev, text: theirs } })
      } else if (err instanceof ApiError && err.status === 401) {
        set({ status: 'error', saveError: '登录已过期，请重新登录后继续' })
      } else {
        set({ status: 'error', saveError: errorMessage(err) })
        scheduleSave(4000)
      }
    } finally {
      inflight = null
    }
  })()
  await inflight
}

/** Saves now. Resolves once the server has the current text. */
export async function flush(): Promise<boolean> {
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
  await save()
  const s = get()
  return s.text === s.saved && !s.conflict
}

// ---------------------------------------------------------------------------
// Editing

export function loadProfile(p: Profile) {
  if (timer) clearTimeout(timer)
  timer = null
  stopFollowing()
  set({
    ...initial,
    profileId: p.id,
    name: p.name,
    text: p.draft,
    saved: p.draft,
    rev: p.draftRev,
    published: p.publishedBody,
    publishedNumber: p.published?.number ?? null,
    publishedAt: p.published?.created ?? 0,
    usage: p.usage,
  })
  void refreshInspection()
}

export function unloadProfile() {
  if (timer) clearTimeout(timer)
  timer = null
  stopFollowing()
  set(initial)
}

/**
 * Replaces the draft text. Edits with the same coalesce key in quick
 * succession (typing) share one undo step.
 */
export function setText(text: string, label = '编辑', coalesce?: string) {
  const s = get()
  if (text === s.text) return
  const now = Date.now()
  const merge = coalesce !== undefined && s.lastEdit?.key === coalesce && now - s.lastEdit.at < 1500
  const past = merge ? s.past : [...s.past, { text: s.text, label }].slice(-HISTORY_LIMIT)
  set({
    text,
    past,
    future: [],
    lastEdit: coalesce === undefined ? null : { key: coalesce, at: now },
  })
  scheduleSave()
}

/**
 * Applies a structured edit to the draft as one undo step. Returns false
 * when the draft has YAML errors and cannot be edited structurally.
 * Rule-providers of library sets that nothing refers to anymore go with
 * the edit that left them unused.
 */
export function apply(fn: (doc: Doc) => void, label = '编辑'): boolean {
  const next = edit(get().text, (doc) => {
    fn(doc)
    pruneRuleSets(doc)
  })
  if (next === null) return false
  setText(next, label)
  return true
}

// A toast may outlive the page or the profile that created it.
export function undoAction() {
  const { profileId, past, text } = get()
  return {
    label: '撤销',
    onClick: () => {
      const current = get()
      if (current.profileId === profileId && current.past === past && current.text === text) undo()
    },
  }
}

export function undo(): string | null {
  const s = get()
  const last = s.past[s.past.length - 1]
  if (!last) return null
  set({
    text: last.text,
    past: s.past.slice(0, -1),
    future: [...s.future, { text: s.text, label: last.label }],
    lastEdit: null,
  })
  scheduleSave()
  return last.label
}

export function redo(): string | null {
  const s = get()
  const next = s.future[s.future.length - 1]
  if (!next) return null
  set({
    text: next.text,
    future: s.future.slice(0, -1),
    past: [...s.past, { text: s.text, label: next.label }],
    lastEdit: null,
  })
  scheduleSave()
  return next.label
}

/** After a conflict: keep this browser's text, or take the server's. */
export function resolveConflict(choice: 'mine' | 'theirs') {
  const c = get().conflict
  if (!c) return
  if (choice === 'mine') {
    set({ conflict: null, rev: c.rev, status: 'saving' })
    scheduleSave(0)
    return
  }
  const s = get()
  // Taking theirs is undoable, so nothing typed here is lost for good.
  set({
    conflict: null,
    rev: c.rev,
    saved: c.text,
    text: c.text,
    status: 'idle',
    past: [...s.past, { text: s.text, label: '载入其他窗口的修改' }].slice(-HISTORY_LIMIT),
    future: [],
  })
  void refreshInspection()
}

export function markPublished(text: string, number: number, at: number) {
  set({ published: text, publishedNumber: number, publishedAt: at })
  void queryClient.invalidateQueries({ queryKey: ['profiles'] })
  void queryClient.invalidateQueries({ queryKey: ['versions'] })
  for (const kind of ['sources', 'rulesets'])
    void queryClient.invalidateQueries({ queryKey: [kind] })
}

export function renameLoaded(name: string) {
  set({ name })
}

/** Asks the server about the current draft again, as when a source it uses changed. */
export async function refreshInspection() {
  const { profileId, text } = get()
  if (!profileId) return
  try {
    const inspection = await api.inspect(text)
    const current = get()
    if (current.profileId === profileId && current.text === text) setInspection(inspection)
  } catch {
    // The next save brings a new inspection.
  }
}

// While subscriptions or rule sets download in the background, ask again
// until they are done, so their status and nodes show up on their own.
let follow: ReturnType<typeof setTimeout> | null = null

function stopFollowing() {
  if (follow) clearTimeout(follow)
  follow = null
}

function setInspection(inspection: Inspection) {
  set({ inspection })
  stopFollowing()
  const sources = [
    ...Object.values(inspection.providers ?? {}),
    ...Object.values(inspection.ruleSets ?? {}),
  ]
  if (sources.some((s) => s.status === 'pending' || s.refreshing)) {
    follow = setTimeout(() => {
      follow = null
      void refreshInspection()
    }, 1500)
  }
}

// ---------------------------------------------------------------------------
// Derived state

let cachedText: string | null = null
let cachedDoc: Doc | null = null

/** The parsed draft. Shared and read-only: edit through apply(). */
export function docOf(text: string): Doc {
  if (text !== cachedText || !cachedDoc) {
    cachedDoc = parseDoc(text)
    cachedText = text
  }
  return cachedDoc
}

export function useDoc(): Doc {
  const text = useEditor((s) => s.text)
  return useMemo(() => docOf(text), [text])
}

/**
 * The names groups and rules can use: groups, and every node devices get,
 * those of the node library under the names devices see.
 */
export function useOutboundNames(): { groups: string[]; proxies: string[] } {
  const doc = useDoc()
  const nodes = useEditor((s) => s.inspection?.nodes)
  return useMemo(() => {
    const { groups, proxies } = outboundNames(doc)
    return { groups, proxies: [...new Set([...proxies, ...(nodes ?? []).map((n) => n.name)])] }
  }, [doc, nodes])
}

/** YAML syntax problems of the current text, before the server sees it. */
export function useSyntaxError(): string | null {
  const doc = useDoc()
  const e = doc.errors[0]
  if (!e) return null
  const line = e.linePos?.[0].line
  return line ? `${describeYamlError(e)}（第 ${line} 行）` : describeYamlError(e)
}

const EMPTY: Diagnostic[] = []

export function useDiagnostics(): Diagnostic[] {
  return useEditor((s) => s.inspection?.diagnostics ?? EMPTY)
}

/** Diagnostics whose path starts with the given prefix. */
export function diagnosticsAt(list: Diagnostic[], ...prefix: (string | number)[]): Diagnostic[] {
  return list.filter((d) => prefix.every((p, i) => d.path[i] === p))
}

export function useDirty(): boolean {
  return useEditor((s) => s.publishedNumber === null || s.text !== s.published)
}

if (typeof window !== 'undefined') {
  window.addEventListener('beforeunload', (e) => {
    const s = get()
    if (s.profileId && s.text !== s.saved) {
      void flush()
      e.preventDefault()
    }
  })
}
