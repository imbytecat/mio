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
