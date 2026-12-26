import { useEffect } from 'react'

const CONTROLS =
  ':is(a[href], button, input, select, textarea, [tabindex]):not(:disabled, [tabindex="-1"], [inert] *)'

/** An element and all that it is in, each with its number among its siblings. */
type Place = { node: Element; number: number }[]

function placeOf(node: Element): Place {
  const out: Place = []
  for (let at: Element | null = node; at; at = at.parentElement)
    out.push({ node: at, number: [...(at.parentElement?.children ?? [])].indexOf(at) })
  return out
}

/** The control that is now where one was: the same one of what took its place, or the next there is. */
function heirOf(place: Place): Element | undefined {
  const at = place.findIndex(({ node }) => node.isConnected)
  const [around, gone] = [place[at]?.node, place[at - 1]]
  if (!around || !gone) return
  // Long lists have only what is on screen, each row with its number.
  const row = gone.node.getAttribute('data-index')
  const next = row
    ? around.querySelector(`:scope > [data-index="${row}"]`)
    : (around.children[gone.number] ?? around.lastElementChild ?? around)
  if (!next) return
  const same = place
    .slice(0, at - 1)
    .reduceRight<Element | undefined>((node, { number }) => node?.children[number], next)
  if (same?.matches(CONTROLS)) return same
  const all = [...document.querySelectorAll(`#root ${CONTROLS}`)].filter((c) => c.checkVisibility())
  const follows = (c: Element) =>
    c === next || next.compareDocumentPosition(c) & Node.DOCUMENT_POSITION_FOLLOWING
  return all.find(follows) ?? all.at(-1)
}

/**
 * Keeps the place of someone who goes by the keyboard. When what has the focus is taken away, as
 * the button that deletes a row is with that row, the focus goes on to what is there instead. Left
 * alone, the browser has it nowhere.
 */
export function useKeptFocus() {
  useEffect(() => {
    const root = document.getElementById('root')
    let place: Place = []
    let path = ''
    const isLost = () =>
      place[0]?.node.isConnected === false && document.activeElement === document.body
    const remember = ({ target }: FocusEvent) => {
      // Dialogs and menus are elsewhere. They give the focus back, to what may be gone by then.
      if (!(target instanceof Element) || !root?.contains(target)) return
      place = target.matches(':focus-visible') ? placeOf(target) : []
      path = window.location.pathname
    }
    const forget = () => {
      place = []
    }
    const keep = () => {
      // Another page starts at its beginning.
      if (window.location.pathname !== path) return
      const heir = isLost() && heirOf(place)
      if (heir instanceof HTMLElement) heir.focus({ preventScroll: true })
    }
    // Whoever has something to say about it is heard first.
    const observer = new MutationObserver(() => isLost() && setTimeout(keep))
    observer.observe(document.body, { childList: true, subtree: true })
    document.addEventListener('focusin', remember)
    document.addEventListener('pointerdown', forget)
    return () => {
      observer.disconnect()
      document.removeEventListener('focusin', remember)
      document.removeEventListener('pointerdown', forget)
    }
  }, [])
}
