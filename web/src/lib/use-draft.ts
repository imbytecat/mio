import { useState, type ChangeEvent, type KeyboardEvent } from 'react'
import { flushSync } from 'react-dom'

import { composing } from './keys'

// Going back or away takes no focus from a field: what is typed in it would be
// lost. Whoever else listens finds it saved.
if (typeof window !== 'undefined')
  for (const leaving of ['popstate', 'beforeunload'])
    window.addEventListener(
      leaving,
      () => {
        if (document.activeElement instanceof HTMLInputElement) document.activeElement.blur()
      },
      { capture: true },
    )

interface Draft {
  text: string
  /** Once it could not be saved: the value it was typed over. */
  over?: string
}

/**
 * Runs a text field that is saved as a whole, on Enter or when it loses
 * focus, so that typing is one undo step. Escape goes back to the saved
 * value. As long as nothing is typed the field shows that value, which may
 * change meanwhile, and saves nothing.
 *
 * What `save` returns false for stays in the field, until the value changes.
 * `onDraft` hears of what is typed, and of null once the saved value is shown
 * again.
 */
export function useDraft(
  value: string,
  save: (text: string) => boolean | void,
  onDraft?: (text: string | null) => void,
) {
  const [draft, setDraft] = useState<Draft | null>(null)
  const typed = draft && (draft.over ?? value) === value ? draft.text : null

  const show = (text: string | null) => {
    setDraft(text === null ? null : { text })
    onDraft?.(text)
  }
  const finish = () => {
    if (typed === null) return
    if (save(typed) === false) setDraft({ text: typed, over: value })
    else show(null)
  }
  return {
    /** What is in the field and could not be saved. */
    refused: draft?.over === undefined ? null : typed,
    field: {
      value: typed ?? value,
      onChange: (e: ChangeEvent<HTMLInputElement>) => show(e.target.value),
      onBlur: finish,
      onKeyDown: (e: KeyboardEvent<HTMLInputElement>) => {
        if (composing(e)) return
        if (e.key === 'Enter') {
          e.preventDefault()
          finish()
        } else if (e.key === 'Escape') {
          e.preventDefault()
          e.stopPropagation()
          const field = e.currentTarget
          // Leaving the field finds nothing typed then.
          flushSync(() => show(null))
          field.blur()
        }
      },
    },
  }
}
