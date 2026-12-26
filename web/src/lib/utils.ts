export { twMerge as cn } from 'tailwind-merge'

/** A number with its thousands parted, such as 12,345. */
export const formatCount = (n: number): string => n.toLocaleString('zh-CN')

/** The first of some things, and how many they are: A、B、C 等 12 处. */
export const firstFew = (things: string[], unit: string, most = 3): string =>
  things.slice(0, most).join('、') +
  (things.length > most ? ` 等 ${formatCount(things.length)} ${unit}` : '')

/** Names in a row: 「A」「B」. */
export const quoted = (names: string[]): string => names.map((name) => `「${name}」`).join('')

/** The same for a row that may be long: 「A」「B」「C」等 12 个. */
export const quotedFew = (names: string[], unit: string, most = 3): string =>
  quoted(names.slice(0, most)) +
  (names.length > most ? `等 ${formatCount(names.length)} ${unit}` : '')

const letters = new Intl.Segmenter()

/** The first letter of a text, which can be a whole emoji. */
export const initial = (text: string): string =>
  [...letters.segment(text.trim())][0]?.segment.toUpperCase() ?? ''

/** The beginning of a text, in at most as many characters as the server counts, with no emoji in parts. */
export function beginning(text: string, most: number): string {
  let out = ''
  for (const { segment } of letters.segment(text)) {
    if (Array.from(out + segment).length > most) break
    out += segment
  }
  return out
}

/** Whether some texts have every word of a search. */
export function finds(search: string, ...texts: (string | undefined)[]): boolean {
  const all = texts.join('\n').toLowerCase()
  return search
    .toLowerCase()
    .split(/\s+/)
    .every((word) => all.includes(word))
}

export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  const i = Math.min(units.length - 1, Math.floor(Math.log(n) / Math.log(1024)))
  const v = n / 1024 ** i
  return `${v >= 100 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`
}

const relativeTime = new Intl.RelativeTimeFormat('zh-CN', { numeric: 'auto' })
const relative = (n: number, unit: Intl.RelativeTimeFormatUnit) =>
  relativeTime.format(n, unit).replace(/\d+/, '$& ')

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 31_536_000_000],
  ['month', 2_592_000_000],
  ['day', 86_400_000],
  ['hour', 3_600_000],
  ['minute', 60_000],
]

/** "3 分钟前", "昨天" … for unix seconds. */
export function timeAgo(unix: number, now = Date.now()): string {
  if (!unix) return '从未'
  const diff = unix * 1000 - now
  for (const [unit, length] of UNITS)
    if (Math.abs(diff) >= length) return relative(Math.trunc(diff / length), unit)
  return '刚刚'
}

const dateTime = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
})

export function formatTime(unix: number): string {
  return unix ? dateTime.format(new Date(unix * 1000)) : '—'
}

const dateOnly = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
})

export function formatDate(unix: number): string {
  return unix ? dateOnly.format(new Date(unix * 1000)) : '—'
}

export const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
export const modKey = isMac ? '⌘' : 'Ctrl'
export const altKey = isMac ? '⌥' : 'Alt'

/** A file name for a config, safe on every system. */
export function yamlFileName(name: string): string {
  const safe = name.replace(/[\\/:*?"<>|\s]+/g, ' ').trim()
  return `${safe || 'config'}.yaml`
}

/** Saves YAML as a file through the browser. */
export function saveYAML(fileName: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'application/yaml;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = fileName
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** A name not used yet: "name", "name 2", "name 3" … */
export function uniqueName(base: string, taken: Iterable<string>): string {
  const set = new Set(taken)
  if (!set.has(base)) return base
  for (let i = 2; ; i++) {
    const candidate = `${base} ${i}`
    if (!set.has(candidate)) return candidate
  }
}

/** A name for a copy of something that has a name. Those of profiles must not be too long. */
export const copyName = (name: string, taken: Iterable<string>): string =>
  uniqueName(`${beginning(name, 50)} 副本`, taken)
