import { Code } from '@connectrpc/connect'
import { useMemo } from 'react'
import { toast } from 'sonner'
import { create } from 'zustand'

import { api, isCode, draftConflict, errorMessage } from '@/lib/api'
import { downloading } from '@/lib/library'
import { queries, queryClient } from '@/lib/query'
import { pruneRuleSets, ruleSetNamesInUse } from '@/lib/rulesets'
import type { Diagnostic, Inspection, Profile } from '@/lib/types'
import { edit, outboundNames, parseDoc, type Doc } from '@/lib/yaml'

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
/** Counts the changes made from here, to tell replies from before one from those after. */
let changes = 0
/**
 * What was sent since the server last answered. It may have any of it, as
 * when only the reply got lost.
 */
let unanswered: string[] = []

/** Whether the server may have another draft than the one shown. */
export function isUnsaved(): boolean {
  const { text, saved } = get()
  return text !== saved || unanswered.length > 0
}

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
  if (!s.profileId || s.conflict) return
  if (!isUnsaved()) {
    if (s.status !== 'idle') set({ status: 'idle', saveError: null })
    return
  }
  const { profileId: id, text, rev } = s
  unanswered = [...unanswered, text].slice(-HISTORY_LIMIT)
  set({ status: 'saving' })
  inflight = (async () => {
    try {
      const res = await api.saveDraft(id, text, rev)
      changes++
      if (get().profileId !== id) return
      const pending = get().text !== text
      stored({ rev: res.rev, text })
      set({ status: pending ? 'saving' : 'idle', saveError: null })
      setInspection(res.inspection, text)
      if (pending) scheduleSave(0)
    } catch (err) {
      if (get().profileId !== id) return
      const conflict = draftConflict(err)
      if (conflict) {
        meet(conflict)
      } else if (isCode(err, Code.Unauthenticated)) {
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

interface Draft {
  rev: number
  text: string
}

/** The server has a draft that came from here. */
function stored({ rev, text }: Draft) {
  const before = get().saved
  unanswered = []
  set({ rev, saved: text })
  // The global library rows show the profiles using each resource.
  for (const kind of ['sources', 'rulesets']) {
    const refs = (v: string) => v.match(new RegExp('mio://' + kind + '/[a-z0-9]+', 'gi'))?.join('|')
    if (refs(before) !== refs(text)) void queryClient.invalidateQueries({ queryKey: [kind] })
  }
  void queryClient.invalidateQueries(queries.profiles)
}

/** The server has another draft than was known here. Returns whether it is loaded in place of the text. */
function meet(theirs: Draft): boolean {
  const s = get()
  if (unanswered.includes(theirs.text)) {
    // Saved from here, only the reply got lost.
    stored(theirs)
    if (s.text === theirs.text) void refreshInspection()
    scheduleSave(0)
    return false
  }
  unanswered = []
  if (s.text !== s.saved && s.text !== theirs.text) {
    set({ status: 'conflict', conflict: theirs })
    return false
  }
  takeDraft(theirs)
  return s.text !== theirs.text
}

/** Saves now. Resolves once the server has the current text. */
export async function flush(): Promise<boolean> {
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
  await save()
  return !isUnsaved() && !get().conflict
}

// ---------------------------------------------------------------------------
// Loading

/** What the editor shows of a profile besides its draft. */
const about = (p: Profile) => ({
  name: p.name,
  published: p.publishedBody,
  publishedNumber: p.published?.number ?? null,
  publishedAt: p.published?.created ?? 0,
  usage: p.usage,
})

/** A profile as the server had it after `since` changes made from here. */
export interface Snapshot {
  profile: Profile
  since: number
}

export async function fetchProfile(id: string): Promise<Snapshot> {
  const since = changes
  return { profile: await api.profile(id), since }
}

export function loadProfile(p: Profile) {
  if (timer) clearTimeout(timer)
  timer = null
  unanswered = []
  stopFollowing()
  set({
    ...initial,
    ...about(p),
    profileId: p.id,
    text: p.draft,
    saved: p.draft,
    rev: p.draftRev,
  })
  void refreshInspection()
}

/**
 * Takes in how the server has the loaded profile now: an agent, another
 * window or a restored backup may have changed it. Its draft is loaded when
 * nothing is unsaved here, and is a conflict otherwise. Resolves to whether
 * the text was replaced.
 */
export async function syncProfile({ profile: p, since }: Snapshot): Promise<boolean> {
  while (inflight) await inflight
  if (get().profileId !== p.id) return false
  if (since !== changes) {
    // Sent before a change made here, the reply may be the older one.
    void queryClient.invalidateQueries({ queryKey: ['profile', p.id] })
    return false
  }
  set(about(p))
  const s = get()
  if (p.draftRev === s.rev && p.draft === s.saved) return false
  return meet({ rev: p.draftRev, text: p.draft })
}

/** Goes on with the server's draft. Undoable, so nothing typed here is lost for good. */
function takeDraft({ rev, text }: Draft) {
  const s = get()
  set({ rev, saved: text, status: 'idle', saveError: null, conflict: null })
  if (text !== s.text) {
    set({
      text,
      past: [...s.past, { text: s.text, label: '载入服务器上的草稿' }].slice(-HISTORY_LIMIT),
      future: [],
      lastEdit: null,
    })
  }
  void refreshInspection()
}

export function unloadProfile() {
  if (timer) clearTimeout(timer)
  timer = null
  unanswered = []
  stopFollowing()
  set(initial)
}

// ---------------------------------------------------------------------------
// Editing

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
 * Replaces the draft text with what a request made of it. Returns false,
 * changing nothing, when it was edited or another profile opened meanwhile.
 */
export function setTextFrom(
  from: Pick<EditorState, 'profileId' | 'text'>,
  text: string,
  label: string,
): boolean {
  const s = get()
  if (s.profileId !== from.profileId || s.text !== from.text) return false
  setText(text, label)
  return true
}

/**
 * Edits the draft as one undo step. When its YAML has errors it changes
 * nothing, says so and returns false. Rule-providers of library sets that
 * nothing refers to anymore go with the edit that left them unused.
 */
export function change(label: string, fn: (doc: Doc) => void): boolean {
  const next = edit(get().text, (doc) => {
    const used = ruleSetNamesInUse(doc)
    fn(doc)
    pruneRuleSets(doc, used)
  })
  if (next === null) {
    toast.error('YAML 语法错误，请先在 YAML 页修复')
    return false
  }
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

/** Goes to the last text of one list, and leaves the one there is now in the other. */
function step(from: 'past' | 'future', to: 'past' | 'future', did: string) {
  const s = get()
  const entry = s[from].at(-1)
  if (!entry) return
  set({
    text: entry.text,
    [from]: s[from].slice(0, -1),
    [to]: [...s[to], { text: s.text, label: entry.label }],
    lastEdit: null,
  })
  scheduleSave()
  toast(`${did}：${entry.label}`, { duration: 1500 })
}

export const undo = () => step('past', 'future', '已撤销')
export const redo = () => step('future', 'past', '已重做')

/** After a conflict: keep this browser's text, or take the server's. */
export function resolveConflict(choice: 'mine' | 'theirs') {
  const c = get().conflict
  if (!c) return
  if (choice === 'theirs') {
    takeDraft(c)
    return
  }
  // Theirs is what the server has now, so this text counts as unsaved again.
  set({ conflict: null, rev: c.rev, saved: c.text, status: 'saving' })
  scheduleSave(0)
}

export function markPublished(text: string, number: number, at: number) {
  changes++
  set({ published: text, publishedNumber: number, publishedAt: at })
  void queryClient.invalidateQueries(queries.profiles)
  void queryClient.invalidateQueries({ queryKey: ['versions'] })
  for (const kind of ['sources', 'rulesets'])
    void queryClient.invalidateQueries({ queryKey: [kind] })
}

export function renameLoaded(name: string) {
  changes++
  set({ name })
}

/** Asks the server about the current draft again, as when a source it uses changed. */
export async function refreshInspection() {
  const { profileId, text } = get()
  if (!profileId) return
  try {
    const inspection = await api.inspect(text)
    const current = get()
    if (current.profileId === profileId && current.text === text) setInspection(inspection, text)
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

/** Takes in what the server says about a text. */
function setInspection({ error, ...inspection }: Inspection, about: string) {
  // The parser here tells of the errors it finds too, and as one types.
  const more = error && docOf(about).errors.length === 0
  set({ inspection: more ? { ...inspection, error } : inspection })
  stopFollowing()
  const states = [...Object.values(inspection.providers), ...Object.values(inspection.ruleSets)]
  if (states.some(downloading)) {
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

/** The parsed draft. Shared and read-only: edit through change(). */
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

/** Why the text cannot be read as YAML: said here as one types, else by the server, which decides. */
export function useSyntaxError(): string | null {
  const e = useDoc().errors[0]
  const theirs = useEditor((s) => s.inspection?.error)
  const message = e ? e.message : theirs?.message
  const line = e ? e.linePos?.[0].line : theirs?.line
  return message ? message + (line ? `（第 ${line} 行）` : '') : null
}

const EMPTY: Diagnostic[] = []

export function useDiagnostics(): Diagnostic[] {
  return useEditor((s) => s.inspection?.diagnostics ?? EMPTY)
}

/** Diagnostics whose path starts with the given prefix. */
export function diagnosticsAt(list: Diagnostic[], ...prefix: (string | number)[]): Diagnostic[] {
  return list.filter((d) => prefix.every((p, i) => d.path[i] === p))
}

const dirty = (s: EditorState): boolean => s.publishedNumber === null || s.text !== s.published

/** Whether devices get something else than the draft. */
export const isDirty = (): boolean => dirty(get())
export const useDirty = (): boolean => useEditor(dirty)

if (typeof window !== 'undefined') {
  window.addEventListener('beforeunload', (e) => {
    if (get().profileId && isUnsaved()) {
      void flush()
      e.preventDefault()
    }
  })
}
