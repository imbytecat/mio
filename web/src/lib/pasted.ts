import type { ChangeEvent, ClipboardEvent } from 'react'

/** Inputs that put all of a text in at once. */
const PASTED = new Set(['insertFromPaste', 'insertFromPasteAsQuotation', 'insertFromDrop'])

/** More than anyone types at once. Keyboards of phones offer what was copied, and call that typing. */
const AT_ONCE = 20

/** Whether what came into a field, on top of what it had `before`, was pasted rather than typed. */
export const isPasted = (
  e: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>,
  before: string,
): boolean =>
  PASTED.has((e.nativeEvent as InputEvent).inputType) ||
  e.target.value.length - before.length >= AT_ONCE

/** Hands on several lines pasted into a field for one, which would run them into each other. */
export function takeLines(e: ClipboardEvent, take: (text: string) => void) {
  const text = e.clipboardData.getData('text')
  if (!/[\r\n]/.test(text.trim())) return
  e.preventDefault()
  take(text)
}
