// The name of an entry in the library is for people and can be anything. Its
// ID is what configs call it by. The server checks and makes these as well, see
// internal/ident, so what is suggested here is what it would give.
import { parseURL } from './library'
import { NAME_LENGTH } from './utils'

const LONGEST = 64
/** How much of a text goes into an ID. */
const LONGEST_MADE = 40

/** What keeps a text from being an ID, or null. */
export function idProblem(id: string): string | null {
  if (!id) return '请填写 ID'
  if (!/^[0-9A-Za-z][0-9A-Za-z_.@!+-]*$/.test(id))
    return 'ID 只能使用英文字母、数字和 - _ . @ ! +，并以字母或数字开头'
  return id.length > LONGEST ? `ID 不能超过 ${LONGEST} 个字符` : null
}

/** What a text has for an ID, '' when that says nothing, like the number in 机场 2. */
function made(text: string): string {
  const id = text
    .toLowerCase()
    .replace(/[^0-9a-z_.@!+]+/g, '-')
    .replace(/^[_.@!+-]+/, '')
    .slice(0, LONGEST_MADE)
    .replace(/[_.@!+-]+$/, '')
  return id.length > 2 || (id.length === 2 && /[a-z]/.test(id)) ? id : ''
}

/**
 * An ID that is not taken: the wanted one if it can be, or what the first of
 * some texts has that is enough for one. The last of them is.
 */
export function newID(taken: Iterable<string>, wanted: string, ...texts: string[]): string {
  const all = new Set(taken)
  const base =
    idProblem(wanted) === null ? wanted : ([wanted, ...texts].map(made).find(Boolean) ?? '')
  let id = base
  for (let i = 2; all.has(id); i++) {
    const number = `-${i}`
    id = base.slice(0, LONGEST - number.length) + number
  }
  return id
}

/** What there is to call an entry by: its name, and its ID as the key configs have it under. */
export interface Called {
  key: string
  name: string
}

/** What is wrong with how an entry is called, beside the others of its library. It gets an ID if it has none. */
export function callProblems(
  entry: Called,
  others: Called[],
  of: '来源' | '规则集',
): Partial<Called> {
  const library = of === '来源' ? '节点库' : '规则库'
  const problems: Partial<Called> = {}
  const [key, name] = [entry.key.trim(), entry.name.trim()]
  if (!name) problems.name = '请填写名称'
  else if (Array.from(name).length > NAME_LENGTH)
    problems.name = `名称不能超过 ${NAME_LENGTH} 个字符`
  else if (others.some((other) => other.name === name))
    problems.name = `${library}中已有同名的${of}`
  const unfit = key && idProblem(key)
  if (unfit) problems.key = unfit
  else if (others.some((other) => other.key === key)) problems.key = `${library}中已有相同的 ID`
  return problems
}

const SECOND_LEVEL = new Set(['com', 'net', 'org', 'co', 'edu', 'gov', 'ac'])
const PREFIXES = new Set([
  'www',
  'sub',
  'subs',
  'api',
  'rss',
  'link',
  'dy',
  'subscribe',
  'proxy',
  'cdn',
  's',
])

/**
 * What the address of a subscription says of whose it is: example for
 * https://sub.example.com/…, '' for one of numbers.
 */
export function siteOf(address: string): string {
  const { hostname = '' } = parseURL(address) ?? {}
  if (/^[\d.]*$/.test(hostname) || hostname.startsWith('[')) return ''
  const labels = hostname.split('.').filter(Boolean)
  if (labels.length > 1) labels.pop()
  while (labels.length > 1 && SECOND_LEVEL.has(labels.at(-1)!)) labels.pop()
  const site = labels.findLast((label) => !PREFIXES.has(label)) ?? labels.at(-1) ?? ''
  return site.startsWith('xn--') ? '' : site
}

/** What the file at an address is called: Netflix for …/Netflix.list. */
export const fileOf = (address: string): string =>
  (parseURL(address)?.file ?? '').replace(/\.(list|txt|ya?ml|conf|json|mrs|srs)$/i, '').trim()
