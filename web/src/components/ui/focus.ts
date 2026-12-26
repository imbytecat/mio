/** Where the focus goes when what covers the page goes away: back to what opened it. */

const DIALOGS = '[role="dialog"], [role="alertdialog"]'

/**
 * What had the focus last and did not give it up: a button that is disabled
 * while something is saved only loses it. Not every browser says so.
 */
let last: Element | null = null

/** Follows the focus. For the whole page, once. */
export function watchFocus() {
  document.addEventListener('focusin', ({ target }) => (last = target as Element))
  document.addEventListener('focusout', ({ target }) => {
    if (!(target as Element).matches(':disabled')) last = null
  })
}

/** What has the focus, or the button of the menu that does: a dialog gives it back there. */
export function openerNow(): HTMLElement | null {
  const active = document.activeElement
  const at = active === document.body ? (last ?? active) : active
  const menu = at?.closest('[role="menu"]')
  const opener = menu ? document.getElementById(menu.getAttribute('aria-labelledby') ?? '') : at
  return opener instanceof HTMLElement ? opener : null
}

/** What opened the dialogs that are gone. */
const openers = new WeakMap<EventTarget, HTMLElement | null>()

/**
 * Gives the focus back to what opened a dialog that closes, unless it is
 * somewhere by now, as in the dialog that took the place of this one. What was
 * in a dialog that is gone as well leaves it to what opened that.
 */
export function giveBack(closing: Event, opener: HTMLElement | null) {
  closing.preventDefault()
  if (closing.currentTarget) openers.set(closing.currentTarget, opener)
  if (document.activeElement !== document.body) return
  let to = opener
  while (to && !to.isConnected) {
    const dialog = to.closest(DIALOGS)
    to = (dialog && openers.get(dialog)) ?? null
  }
  to?.focus()
  // A button may still be disabled.
  if (document.activeElement === document.body) to?.closest<HTMLElement>(DIALOGS)?.focus()
}
