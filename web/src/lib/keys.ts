import { useEffect, useRef, type KeyboardEvent as KeyPress } from 'react'

import { isMac } from './utils'

/**
 * Whether a key is for an input method: Enter takes the letters typed so far, Escape drops them.
 * Safari only tells by the code of the key when that ends the input.
 */
export function composing(e: KeyboardEvent | KeyPress): boolean {
  const { isComposing, keyCode } = 'nativeEvent' in e ? e.nativeEvent : e
  return isComposing || keyCode === 229
}

function isTyping(target: EventTarget | null): boolean {
  return (
    target instanceof HTMLElement &&
    target.closest(
      'input:not([type="checkbox"]), textarea, select, [contenteditable="true"], .cm-editor',
    ) !== null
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
  const typed = e.key.toLowerCase()
  // Where a key is on the keyboard counts for layouts without Latin letters only.
  return typed === key || (!/^[a-z]$/.test(typed) && e.code.toLowerCase() === `key${key}`)
}

export function useHotkeys(keys: Hotkey[]) {
  const ref = useRef(keys)
  ref.current = keys
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (composing(e) || e.defaultPrevented) return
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
