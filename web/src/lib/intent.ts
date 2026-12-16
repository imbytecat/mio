import { useEffect, useRef } from 'react'
import { create } from 'zustand'

import { isMac } from './utils'

/**
 * Cross-page requests: the tester, diagnostics or the palette ask a page to
 * reveal something. Pages consume and clear the request they handle.
 */
export type Intent =
  | { kind: 'rule'; index: number }
  | { kind: 'group'; name: string }
  | { kind: 'proxy-provider'; name: string }
  | { kind: 'rule-provider'; name: string }
  | { kind: 'proxy'; name: string }
  | { kind: 'line'; line: number }
  | { kind: 'add-rule' }
  | { kind: 'new-section' }
  | { kind: 'add-nodes' }
  | { kind: 'add-link' }
  | { kind: 'ruleset'; id: string }

const useIntent = create<{ intent: Intent | null; nonce: number }>(() => ({
  intent: null,
  nonce: 0,
}))

export function request(intent: Intent) {
  useIntent.setState((s) => ({ intent, nonce: s.nonce + 1 }))
}

function consume() {
  useIntent.setState({ intent: null })
}

/** Runs handler for intents of one kind, once each. */
export function useIntentOf<K extends Intent['kind']>(
  kind: K,
  handler: (intent: Extract<Intent, { kind: K }>) => void,
) {
  const intent = useIntent((s) => s.intent)
  const nonce = useIntent((s) => s.nonce)
  const ref = useRef(handler)
  ref.current = handler
  useEffect(() => {
    if (intent?.kind === kind) {
      consume()
      // Let the page render the target first.
      requestAnimationFrame(() => ref.current(intent as Extract<Intent, { kind: K }>))
    }
  }, [intent, nonce, kind])
}

// ---------------------------------------------------------------------------

function isTyping(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  return Boolean(
    target.closest(
      'input, textarea, select, [contenteditable="true"], .cm-editor, [role="dialog"] [cmdk-input]',
    ),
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
