// Filters go by names: lists of regular expressions with a backtick between
// them. The panel shows the ones it knows in a way of its own, such as a chip
// for each region, and has the others typed.

/** The expressions of a filter. */
export const partsOf = (filter: string): string[] => (filter.trim() ? filter.split('`') : [])

const listOf = (parts: string[]): string => parts.join('`')

/** Adds an expression to a filter, or takes it out when it is there. */
export function toggle(filter: string, pattern: string): string {
  const parts = partsOf(filter)
  return listOf(parts.includes(pattern) ? parts.filter((p) => p !== pattern) : [...parts, pattern])
}

/** A group with none in it, which only looks at what is around the match or has words itself. */
const GROUP = /\((\?<?[=!])?(?:\?i?:?)?((?:\[[^\]]*\]|[^()[\]])*)\)/g

/** The ways to write a word with a choice of letters, as in Maca[uo]. */
function spelled(word: string): string[] {
  const [choice, letters] = /\[([^\]^-]+)\]/.exec(word) ?? []
  if (!choice) return [word]
  return [...new Set(letters)].flatMap((letter) => spelled(word.replace(choice, letter)))
}

/** The words an expression looks for, in small letters and without the spaces they may have. */
export function wordsOf(pattern: string): string[] {
  const flat = pattern.replaceAll(GROUP, (_, around: string | undefined, inside: string) =>
    around ? '' : inside,
  )
  if (flat !== pattern) return wordsOf(flat)
  const words = flat
    .replaceAll(/\\b|(?: |\\s)[?*+]/g, '')
    .toLowerCase()
    .split('|')
  return [...new Set(words.flatMap(spelled))]
}

/** What a filter has besides the expressions known. */
export const typedIn = (filter: string, known: ReadonlySet<string>): string =>
  listOf(partsOf(filter).filter((p) => !known.has(p)))

/** The filter with another text in place of what was typed in it. */
export function withTyped(filter: string, typed: string, known: ReadonlySet<string>): string {
  const parts = partsOf(filter)
  const at = parts.findIndex((p) => !known.has(p))
  const rest = parts.filter((p) => known.has(p))
  rest.splice(at < 0 ? rest.length : at, 0, ...partsOf(typed))
  return listOf(rest)
}

/** An expression for one name only. */
export const exactly = (name: string): string =>
  `^${name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&').replaceAll('`', '\\x60')}$`

/** The one name an expression is for, or null when it may find others. */
export function onlyName(pattern: string): string | null {
  const name = pattern
    .slice(1, -1)
    .replaceAll(/\\(x60|.)/gs, (_, sign: string) => (sign === 'x60' ? '`' : sign))
  return exactly(name) === pattern ? name : null
}

/** The expressions of a filter that are for one name each, which switch nodes off, and the others. */
export function singledOut(filter: string): { single: string[]; others: string[] } {
  const { single = [], others = [] } = Object.groupBy(partsOf(filter), (pattern) =>
    onlyName(pattern) === null ? 'others' : 'single',
  )
  return { single, others }
}
