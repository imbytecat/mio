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

/** What the panel has a name for, such as a region, and the expression that finds it. */
export interface Known {
  name: string
  pattern: string
}

/**
 * Whether an expression looks for the same as a known one, in the words of whoever wrote it: the
 * known one finds them, but for the beginning of a word, as German is, or a character of the name.
 */
function saysSame(pattern: string, { name, pattern: known }: Known): boolean {
  const whole = new RegExp(`^(?:${known})$`, 'i')
  const { found = [], others = [] } = Object.groupBy(wordsOf(pattern), (word) =>
    whole.test(word) ? 'found' : 'others',
  )
  const words = wordsOf(known)
  return (
    found.length > 0 &&
    others.every((word) =>
      word.length === 1
        ? name.includes(word)
        : word.length > 3 && words.some((full) => full.startsWith(word)),
    )
  )
}

/** Adds a known expression to a filter, in place of what someone wrote for the same. */
export function choose(filter: string, known: Known): string {
  const parts = partsOf(filter)
  const others = parts.filter((p) => !saysSame(p, known))
  const at = parts.findIndex((p) => !others.includes(p))
  return listOf(others.toSpliced(at < 0 ? others.length : at, 0, known.pattern))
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
