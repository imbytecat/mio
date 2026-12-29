import { Code } from '@connectrpc/connect'
import { useMemo } from 'react'
import { toast } from 'sonner'
import { create } from 'zustand'

import { api, isCode, draftConflict, errorMessage } from '@/lib/api'
import { BUILTINS, outboundNames } from '@/lib/config'
import { downloading, isRead } from '@/lib/library'
import { queries, queryClient } from '@/lib/query'
import { pruneRuleSets, ruleSetsInUse } from '@/lib/rulesets'
import type { Diagnostic, Inspection, Profile } from '@/lib/types'
import type { Shared } from '@/lib/yaml/anchors'
import { type Doc, docOf, edit } from '@/lib/yaml/doc'

interface Entry {
  text: string
  label: string
}

/** A draft is gone when its profile was deleted elsewhere. */
type SaveStatus = 'idle' | 'saving' | 'error' | 'conflict' | 'gone'

/** What the server finds in a config it can read. */
export type Found = Omit<Inspection, 'error'>

interface EditorState {
  profileId: string | null
  name: string
  /** The draft as edited in this browser. */
  text: string
  /**
   * The last of its texts that could be read, or what is published before
   * there is one: what the pages show while the YAML has an error. Null when
   * there is neither.
   */
  readable: string | null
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
  /** What the server found in the draft, the last one it could read. */
  inspection: Found | null
  /** The draft that was. */
  inspected: string | null
  /** Why it cannot read the draft there is now. */
  unreadable: Diagnostic | null
  /** Why it could not be asked about that. It is asked again until it answers. */
  unchecked: string | null
  past: Entry[]
  future: Entry[]
  lastEdit: { key: string; at: number } | null
}

const initial: EditorState = {
  profileId: null,
  name: '',
  text: '',
  readable: null,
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
  inspected: null,
  unreadable: null,
  unchecked: null,
  past: [],
  future: [],
  lastEdit: null,
}

export const useEditor = create<EditorState>()(() => initial)

const get = useEditor.getState
const set = useEditor.setState

const canRead = (text: string) => docOf(text).errors.length === 0

/** A text for the draft, which the pages show as well if they can. */
const draft = (text: string) => (canRead(text) ? { text, readable: text } : { text })

/** The text the pages show, which is not that of the draft while its YAML has an error. */
export const shownText = (s: EditorState) => s.readable ?? s.text

const HISTORY_LIMIT = 200
/** How long to wait for more of what is being typed before it is saved. */
const TYPING = 500
/** How long to wait before the server is asked again for what it did not answer. */
const RETRY = 4000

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
const unanswered = new Set<string>()

/** Whether the server may have another draft than the one shown. */
export function isUnsaved(): boolean {
  const { text, saved } = get()
  return text !== saved || unanswered.size > 0
}

function scheduleSave(delay = 0) {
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
  unanswered.add(text)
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
      if (pending) scheduleSave()
    } catch (err) {
      if (get().profileId !== id) return
      const conflict = draftConflict(err)
      if (conflict) {
        meet(conflict)
      } else if (isCode(err, Code.NotFound)) {
        set({ status: 'gone', saveError: '这份配置已在其他地方删除' })
      } else if (isCode(err, Code.Unauthenticated)) {
        set({ status: 'error', saveError: '登录已过期，请重新登录后继续' })
      } else {
        set({ status: 'error', saveError: errorMessage(err) })
        scheduleSave(RETRY)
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
  unanswered.clear()
  set({ rev, saved: text })
  refer(before, text)
  void queryClient.invalidateQueries(queries.profiles)
}

/** Has the lists of the library asked for again that say which profiles use an entry, or have a new one. */
function refer(before: string, now: string) {
  for (const kind of ['sources', 'rulesets']) {
    const refs = (v: string) => v.match(new RegExp('mio://' + kind + '/[a-z0-9]+', 'gi'))?.join('|')
    if (refs(before) !== refs(now)) void queryClient.invalidateQueries({ queryKey: [kind] })
  }
}

/** The server has another draft than was known here. Returns whether it is loaded in place of the text. */
function meet(theirs: Draft): boolean {
  const s = get()
  if (unanswered.has(theirs.text)) {
    // Saved from here, only the reply got lost.
    stored(theirs)
    if (s.text === theirs.text) void refreshInspection()
    scheduleSave()
    return false
  }
  unanswered.clear()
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

/** Saves what the server has to have before what comes next. */
export async function saveFirst(): Promise<void> {
  if (!(await flush())) throw new Error('修改还没有保存，请稍后再试')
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
  unanswered.clear()
  stopFollowing()
  set({
    ...initial,
    ...about(p),
    profileId: p.id,
    readable: p.published && canRead(p.publishedBody) ? p.publishedBody : null,
    ...draft(p.draft),
    saved: p.draft,
    rev: p.draftRev,
  })
  void refreshInspection()
}

/**
 * Takes in how the server has the loaded profile now: an agent, another
 * window or a restored backup may have changed it. Its draft is loaded when
 * nothing is unsaved here, and is a conflict otherwise. Of the same draft,
 * something else may come, as when its sources changed. Resolves to whether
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
  if (about(p).publishedNumber !== get().publishedNumber)
    void queryClient.invalidateQueries({ queryKey: ['versions'] })
  set(about(p))
  const s = get()
  if (p.draftRev === s.rev && p.draft === s.saved) {
    void refreshInspection()
    return false
  }
  return meet({ rev: p.draftRev, text: p.draft })
}

/** Goes on with the server's draft. Undoable, so nothing typed here is lost for good. */
function takeDraft({ rev, text }: Draft) {
  const s = get()
  set({ rev, saved: text, status: 'idle', saveError: null, conflict: null })
  refer(s.saved, text)
  if (text !== s.text) {
    set({
      ...draft(text),
      past: [...s.past, { text: s.text, label: '使用其他地方的修改' }].slice(-HISTORY_LIMIT),
      future: [],
      lastEdit: null,
    })
  }
  void refreshInspection()
}

export function unloadProfile() {
  if (timer) clearTimeout(timer)
  timer = null
  unanswered.clear()
  stopFollowing()
  set(initial)
}

/** Lets go of a profile that does not exist anymore. */
export function forgetProfile(id: string) {
  if (get().profileId === id) unloadProfile()
  // Whoever asks for the list before it comes anew must not be led back.
  queryClient.setQueryData(queries.profiles.queryKey, (list) => list?.filter((p) => p.id !== id))
  void queryClient.invalidateQueries(queries.profiles)
}

// ---------------------------------------------------------------------------
// Editing

/**
 * Replaces the draft text and saves it. Edits with the same coalesce key in
 * quick succession, as of someone typing, share one undo step and are saved
 * once they pause.
 */
export function setText(text: string, label = '编辑', coalesce?: string) {
  const s = get()
  if (text === s.text) return
  const now = Date.now()
  const merge = coalesce !== undefined && s.lastEdit?.key === coalesce && now - s.lastEdit.at < 1500
  const past = merge ? s.past : [...s.past, { text: s.text, label }].slice(-HISTORY_LIMIT)
  set({
    ...draft(text),
    past,
    future: [],
    lastEdit: coalesce === undefined ? null : { key: coalesce, at: now },
  })
  scheduleSave(coalesce === undefined ? 0 : TYPING)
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
export function change(label: string, fn: (doc: Doc, shared: Shared) => void): boolean {
  const next = edit(get().text, (doc, shared) => {
    const used = ruleSetsInUse(doc)
    fn(doc, shared)
    pruneRuleSets(doc, used)
  })
  if (next === null) {
    toast.error(
      canRead(get().text)
        ? '无法在保留其余内容的情况下写入，请在 YAML 编辑器中修改'
        : 'YAML 语法错误，请先在 YAML 编辑器中修复',
    )
    return false
  }
  setText(next, label)
  return true
}

/** The toast that has a button to take the last change back, and how many had one. */
let offer: string | null = null
let offers = 0

/** For a toast about the last change: a button to take it back. It goes with whatever is changed next. */
export function undoable() {
  const id = `change-${++offers}`
  offer = id
  return { id, duration: 8000, action: { label: '撤销', onClick: () => offer === id && undo() } }
}

useEditor.subscribe((s, before) => {
  if (offer === null || (s.text === before.text && s.profileId === before.profileId)) return
  toast.dismiss(offer)
  offer = null
})

/** Goes to the last text of one list, and leaves the one there is now in the other. */
function step(from: 'past' | 'future', to: 'past' | 'future', did: string) {
  const s = get()
  const entry = s[from].at(-1)
  if (!entry) return
  set({
    ...draft(entry.text),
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
  // Undoing brings theirs back.
  const past = [...get().past, { text: c.text, label: '保留这里的修改' }].slice(-HISTORY_LIMIT)
  set({
    conflict: null,
    rev: c.rev,
    saved: c.text,
    status: 'saving',
    past,
    future: [],
    lastEdit: null,
  })
  scheduleSave()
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

/** Asks the server about what the pages show again, as when a source it uses changed. */
export async function refreshInspection() {
  const { profileId } = get()
  if (!profileId) return
  const text = shownText(get())
  const current = () => get().profileId === profileId && shownText(get()) === text
  try {
    const inspection = await api.inspect(text)
    if (current()) setInspection(inspection, text)
  } catch (err) {
    if (!current()) return
    set({ unchecked: errorMessage(err) })
    // Signing in again brings the profile anew.
    if (!isCode(err, Code.Unauthenticated)) askAgain(RETRY)
  }
}

let follow: ReturnType<typeof setTimeout> | null = null

function stopFollowing() {
  if (follow) clearTimeout(follow)
  follow = null
}

function askAgain(after: number) {
  stopFollowing()
  follow = setTimeout(() => {
    follow = null
    void refreshInspection()
  }, after)
}

/** Takes in what the server says about a text. */
function setInspection({ error, ...inspection }: Inspection, about: string) {
  stopFollowing()
  // The parser here tells of the errors it finds too, and as one types.
  if (error) set({ unreadable: [about, get().text].every(canRead) ? error : null, unchecked: null })
  else set({ inspection, inspected: about, unreadable: null, unchecked: null })
  // While subscriptions or rule sets download in the background, their status
  // and nodes show up on their own. What cannot be read stays that way.
  const known = get().inspection
  if (!known || (error && about === shownText(get()))) return
  const states = [...Object.values(known.providers), ...Object.values(known.ruleSets)]
  if (states.some(downloading)) askAgain(1500)
}

// ---------------------------------------------------------------------------
// Derived state

/** What the pages show: the draft, or the last one there was without an error in its YAML. */
export function useDoc(): Doc {
  const text = useEditor(shownText)
  return useMemo(() => docOf(text), [text])
}

/** The draft as it is in the YAML editor, errors and all. */
export function useDraftDoc(): Doc {
  const text = useEditor((s) => s.text)
  return useMemo(() => docOf(text), [text])
}

/** Whether the pages have nothing to show, as the draft could never be read. */
export const useNothingReadable = (): boolean => useEditor((s) => s.readable === null)

/** The names groups and rules can use. */
export interface Outbounds {
  groups: string[]
  /** Every node devices get, those of the node library under the names devices see. */
  proxies: string[]
  /** What there is under a name that devices do not get, in words: it is switched off, or left out. */
  off: ReadonlyMap<string, string>
  /** There may be others, as the nodes of a source are known once it was read. */
  unsure: boolean
}

export function useOutboundNames(): Outbounds {
  const doc = useDoc()
  const nodes = useEditor((s) => s.inspection?.nodes)
  const left = useEditor((s) => s.inspection?.off)
  const sources = useEditor((s) => s.inspection?.providers)
  return useMemo(() => {
    const { groups, proxies: own, off } = outboundNames(doc)
    // Those of the config itself are all listed there, also what it has switched off.
    const listed = (nodes ?? []).filter((n) => n.provider || !off.includes(n.name))
    const proxies = [...new Set([...own, ...listed.map((n) => n.name)])]
    const there = new Set([...groups, ...proxies])
    const gone = [
      ...(left ?? []).map((n) => [n.name, '已停用或被排除'] as const),
      ...off.map((name) => [name, '已停用'] as const),
    ]
    return {
      groups,
      proxies,
      off: new Map(gone.filter(([name]) => !there.has(name))),
      unsure: !sources || Object.values(sources).some((state) => !isRead(state)),
    }
  }, [doc, nodes, left, sources])
}

/** The name of everything a rule can point at. */
export function useKnownOutbounds(): ReadonlySet<string> {
  const { groups, proxies } = useOutboundNames()
  return useMemo(() => new Set([...groups, ...proxies, ...BUILTINS]), [groups, proxies])
}

/** Why the draft cannot be read as YAML: said here as one types, else by the server, which decides. */
export function useSyntaxError(): Diagnostic | null {
  const doc = useDraftDoc()
  const theirs = useEditor((s) => s.unreadable)
  return useMemo(() => {
    const [mine] = doc.errors
    const error = mine ? { message: mine.message, line: mine.linePos?.[0].line ?? 1 } : theirs
    if (!error) return null
    return { ...error, level: 'error', path: [], message: `YAML 语法错误：${error.message}` }
  }, [doc, theirs])
}

/** Whether the pages cannot be edited: what they show is from before the YAML got an error. */
export const useLocked = (): boolean => useSyntaxError() !== null

const NONE: Diagnostic[] = []

/** What is wrong with the draft. Of one that cannot be read, nothing else is known. */
export function useDiagnostics(): Diagnostic[] {
  const syntax = useSyntaxError()
  const found = useEditor((s) => s.inspection?.diagnostics ?? NONE)
  return useMemo(() => (syntax ? [syntax] : found), [syntax, found])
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
