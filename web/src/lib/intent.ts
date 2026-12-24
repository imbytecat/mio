import { useEffect, useRef } from 'react'
import { create } from 'zustand'

import type { Path } from './rules'
import { isMac } from './utils'

/**
 * Cross-page requests: the tester, diagnostics or the palette ask a page to
 * reveal something. Pages consume and clear the request they handle.
 */
export type Intent =
  /** By its number among all rules, or its place in the config, which may be that of a group. */
  | { kind: 'rule'; at: number | Path }
  | { kind: 'group'; name: string }
  | { kind: 'proxy-provider'; name: string }
  | { kind: 'rule-provider'; name: string }
  | { kind: 'proxy'; name: string }
  /** The row of a setting, or its line when the form has none for it. */
  | { kind: 'setting'; path: Path; line?: number | undefined }
  | { kind: 'line'; line: number }
  | { kind: 'add-rule' }
  | { kind: 'new-rule-group' }
  | { kind: 'add-nodes' }
  | { kind: 'add-link' }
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

/** Scrolls an element into view and plays the highlight animation. */
export function reveal(el: Element | null) {
  if (!el) return
  el.scrollIntoView({ block: 'center', behavior: 'smooth' })
  el.classList.remove('flash')
  // Restart the animation when it is still running: force a reflow.
  el.getBoundingClientRect()
  el.classList.add('flash')
  setTimeout(() => el.classList.remove('flash'), 1900)
}

// ---------------------------------------------------------------------------

function isTyping(target: EventTarget | null): boolean {
  return (
    target instanceof HTMLElement &&
    target.closest('input, textarea, select, [contenteditable="true"], .cm-editor') !== null
  )
}

export interface Hotkey {
  /** "mod+k", "mod+shift+z", "/" … */
  combo: string
  handler: (e: KeyboardEvent) => void
  /** Also fire while typing in a field. */
  inInputs?: boolean
}

function matches(e: KeyboardEvent, combo: string): boolean {
  const parts = combo.toLowerCase().split('+')
  const key = parts[parts.length - 1]!
  const mod = parts.includes('mod')
  const shift = parts.includes('shift')
  const alt = parts.includes('alt')
  const modPressed = isMac ? e.metaKey : e.ctrlKey
  if (mod !== modPressed || shift !== e.shiftKey || alt !== e.altKey) return false
  if (!mod && (e.metaKey || e.ctrlKey)) return false
  return e.key.toLowerCase() === key || e.code.toLowerCase() === `key${key}`
}

export function useHotkeys(keys: Hotkey[]) {
  const ref = useRef(keys)
  ref.current = keys
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.isComposing || e.defaultPrevented) return
      if (e.target instanceof Element && e.target.closest('[role="dialog"],[role="alertdialog"]'))
        return
      for (const k of ref.current) {
        if (!matches(e, k.combo)) continue
        if (!k.inInputs && isTyping(e.target)) continue
        e.preventDefault()
        k.handler(e)
        return
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
}
