import { useEffect, useRef } from 'react'
import { create } from 'zustand'

import type { Path } from './rules'

/**
 * Cross-page requests: the tester, diagnostics or the palette ask a page to
 * reveal something. Pages consume and clear the request they handle.
 */
export type Intent =
  /** By its number among all rules, or its place in the config, which may be that of a group. */
  | { kind: 'rule'; at: number | Path }
  /** With the place in it that is meant, if there is one. */
  | { kind: 'group'; name: string; path?: Path; line?: number | undefined }
  | { kind: 'proxy-provider'; key: string }
  | { kind: 'rule-provider'; key: string }
  /** Where the profile uses an entry of the library. */
  | { kind: 'use-of'; id: string }
  /** A node, of `proxies` when no source is given, which goes by its key. */
  | { kind: 'proxy'; name: string; source?: string }
  /** The row of a setting, or its line when the form has none for it. */
  | { kind: 'setting'; path: Path; line?: number | undefined }
  | { kind: 'line'; line: number }
  /** For a set of the rule library, if one is given. */
  | { kind: 'add-rule'; set?: string }
  | { kind: 'new-rule-group' }
  | { kind: 'add-nodes' }
  | { kind: 'share-nodes' }
  | { kind: 'add-device' }
  | { kind: 'ruleset'; id: string }

const useIntent = create<{ intent: Intent | null }>(() => ({ intent: null }))

export function request(intent: Intent) {
  useIntent.setState({ intent })
}

/** Runs handler for intents of one kind, once each, as soon as the page is ready for them. */
export function useIntentOf<K extends Intent['kind']>(
  kind: K,
  handler: (intent: Extract<Intent, { kind: K }>) => void,
  ready = true,
) {
  const intent = useIntent((s) => s.intent)
  const ref = useRef(handler)
  ref.current = handler
  useEffect(() => {
    if (ready && intent?.kind === kind) {
      useIntent.setState({ intent: null })
      // Let the page render the target first.
      requestAnimationFrame(() => ref.current(intent as Extract<Intent, { kind: K }>))
    }
  }, [intent, kind, ready])
}

/** The element that shows something, by an attribute that names it. */
export const shownAs = (attribute: string, name: string) =>
  document.querySelector(`[${attribute}="${CSS.escape(name)}"]`)

/** Scrolls to an element, at once for someone who wants less motion. */
export function scrollTo(el: Element | null, block: ScrollLogicalPosition) {
  const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  el?.scrollIntoView({ block, behavior: still ? 'auto' : 'smooth' })
}

/** Scrolls an element into view with the focus, for the next Tab to go on there, and highlights it. */
export function reveal(el: Element | null) {
  if (!(el instanceof HTMLElement)) return
  scrollTo(el, 'center')
  // Without a tabindex of its own it cannot have the focus.
  if (el.tabIndex < 0) el.tabIndex = -1
  el.focus({ preventScroll: true })
  el.classList.remove('flash')
  // Restart the animation when it is still running: force a reflow.
  el.getBoundingClientRect()
  el.classList.add('flash')
  setTimeout(() => el.classList.remove('flash'), 1900)
}
