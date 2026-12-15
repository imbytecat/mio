import { isScalar, Scalar, YAMLSeq } from 'yaml'

// Mirrors Mihomo's rules/common.ParseRulePayload.
const WHOLE_PAYLOAD = new Set([
  'NOT',
  'OR',
  'AND',
  'SUB-RULE',
  'DOMAIN-REGEX',
  'PROCESS-NAME-REGEX',
  'PROCESS-PATH-REGEX',
])

export interface RuleParts {
  type: string
  payload: string
  target: string
  params: string[]
}

export function splitRule(raw: string): RuleParts {
  const items = raw.split(',').map((s) => s.trim())
  const type = (items[0] ?? '').toUpperCase()
  const parts: RuleParts = { type, payload: '', target: '', params: [] }
  if (items.length < 2) return parts
  if (type === 'MATCH') {
    parts.target = items[1]!
  } else if (WHOLE_PAYLOAD.has(type)) {
    if (items.length > 2) parts.target = items[items.length - 1]!
    parts.payload = items.slice(1, items.length > 2 ? -1 : undefined).join(',')
  } else {
    parts.payload = items[1]!
    if (items.length > 2) parts.target = items[2]!
    parts.params = items.slice(3)
  }
  return parts
}

export function joinRule(p: RuleParts): string {
  if (p.type === 'MATCH') return `MATCH,${p.target}`
  return [p.type, p.payload, p.target, ...p.params].join(',')
}

export function withTarget(raw: string, target: string): string {
  return joinRule({ ...splitRule(raw), target })
}

export type RuleCategory =
  | 'domain'
  | 'ip'
  | 'geo'
  | 'set'
  | 'logic'
  | 'port'
  | 'process'
  | 'source'
  | 'match'

export interface RuleType {
  type: string
  label: string
  category: RuleCategory
  placeholder: string
  /** Accepts the no-resolve parameter. */
  resolve?: boolean
}

const RULE_TYPES: RuleType[] = [
  { type: 'DOMAIN-SUFFIX', label: '域名后缀', category: 'domain', placeholder: 'google.com' },
  { type: 'DOMAIN', label: '完整域名', category: 'domain', placeholder: 'www.google.com' },
  { type: 'DOMAIN-KEYWORD', label: '域名关键字', category: 'domain', placeholder: 'google' },
  { type: 'DOMAIN-WILDCARD', label: '域名通配', category: 'domain', placeholder: '*.google.com' },
  { type: 'DOMAIN-REGEX', label: '域名正则', category: 'domain', placeholder: '^ad\\d+\\.' },
  { type: 'GEOSITE', label: '域名分类', category: 'geo', placeholder: 'netflix' },
  { type: 'RULE-SET', label: '规则集合', category: 'set', placeholder: '集合名称', resolve: true },
  { type: 'IP-CIDR', label: 'IP 段', category: 'ip', placeholder: '1.1.1.0/24', resolve: true },
  {
    type: 'IP-CIDR6',
    label: 'IPv6 段',
    category: 'ip',
    placeholder: '2001:db8::/32',
    resolve: true,
  },
  { type: 'IP-SUFFIX', label: 'IP 后缀', category: 'ip', placeholder: '8.8.8.8/24', resolve: true },
  { type: 'IP-ASN', label: 'IP 所属 ASN', category: 'ip', placeholder: '13335', resolve: true },
  { type: 'GEOIP', label: 'IP 归属地', category: 'geo', placeholder: 'CN', resolve: true },
  { type: 'DST-PORT', label: '目标端口', category: 'port', placeholder: '443 或 8000-9000' },
  { type: 'NETWORK', label: '网络协议', category: 'port', placeholder: 'tcp 或 udp' },
  { type: 'PROCESS-NAME', label: '进程名', category: 'process', placeholder: 'Telegram' },
  { type: 'PROCESS-PATH', label: '进程路径', category: 'process', placeholder: '/usr/bin/curl' },
  { type: 'PROCESS-NAME-WILDCARD', label: '进程名通配', category: 'process', placeholder: '*.exe' },
  {
    type: 'PROCESS-NAME-REGEX',
    label: '进程名正则',
    category: 'process',
    placeholder: '(?i)chrome',
  },
  {
    type: 'PROCESS-PATH-WILDCARD',
    label: '进程路径通配',
    category: 'process',
    placeholder: '/opt/*',
  },
  {
    type: 'PROCESS-PATH-REGEX',
    label: '进程路径正则',
    category: 'process',
    placeholder: '.*/bin/.*',
  },
  { type: 'UID', label: '用户 ID', category: 'process', placeholder: '1000' },
  { type: 'SRC-IP-CIDR', label: '来源 IP 段', category: 'source', placeholder: '192.168.1.0/24' },
  {
    type: 'SRC-IP-SUFFIX',
    label: '来源 IP 后缀',
    category: 'source',
    placeholder: '192.168.1.8/24',
  },
  { type: 'SRC-IP-ASN', label: '来源 ASN', category: 'source', placeholder: '13335' },
  { type: 'SRC-GEOIP', label: '来源归属地', category: 'source', placeholder: 'CN' },
  { type: 'SRC-PORT', label: '来源端口', category: 'source', placeholder: '7777' },
  { type: 'IN-PORT', label: '入站端口', category: 'source', placeholder: '7890' },
  { type: 'IN-TYPE', label: '入站类型', category: 'source', placeholder: 'SOCKS/HTTP' },
  { type: 'IN-USER', label: '入站用户', category: 'source', placeholder: 'mihomo' },
  { type: 'IN-NAME', label: '入站名称', category: 'source', placeholder: 'ss-in' },
  { type: 'DSCP', label: 'DSCP 标记', category: 'source', placeholder: '4' },
  {
    type: 'AND',
    label: '同时满足',
    category: 'logic',
    placeholder: '((DOMAIN,a.com),(NETWORK,udp))',
  },
  {
    type: 'OR',
    label: '满足其一',
    category: 'logic',
    placeholder: '((DOMAIN,a.com),(DOMAIN,b.com))',
  },
  { type: 'NOT', label: '不满足', category: 'logic', placeholder: '((DOMAIN,a.com))' },
  { type: 'SUB-RULE', label: '子规则', category: 'logic', placeholder: '(NETWORK,tcp)' },
  { type: 'MATCH', label: '兜底', category: 'match', placeholder: '' },
]

const TYPE_INDEX = new Map(RULE_TYPES.map((t) => [t.type, t]))

export function ruleType(type: string): RuleType | undefined {
  return TYPE_INDEX.get(type.toUpperCase())
}

/** The hue of each kind of rule, as a `tone-*` class (see styles.css). */
export const CATEGORY_TONE: Record<RuleCategory, string> = {
  domain: 'tone-blue',
  geo: 'tone-violet',
  set: 'tone-indigo',
  ip: 'tone-green',
  port: 'tone-amber',
  process: 'tone-orange',
  source: 'tone-pink',
  logic: 'tone-red',
  match: 'tone-gray',
}

// ---------------------------------------------------------------------------
// Rows: the `rules` list as the panel shows it. Comment paragraphs between
// rules become section headers, commented-out rules ("# - DOMAIN,…") become
// disabled rules, and a trailing comment stays with its rule as a note.

interface HeaderRow {
  kind: 'header'
  id: string
  text: string
  /** A blank line before it. */
  blank?: boolean
  /** The comment lines it was read from, reused while the text is unchanged. */
  lines?: string[]
}

interface RuleItem {
  kind: 'rule'
  id: string
  raw: string
  note: string
  /** Position in the YAML list; -1 for disabled and new rules. */
  index: number
  node: Scalar | null
  /** Commented out: kept in the file, ignored by Mihomo. */
  disabled?: boolean
  blank?: boolean
  lines?: string[]
}

export type RuleRow = HeaderRow | RuleItem

function uncomment(line: string): string {
  return line.startsWith(' ') ? line.slice(1) : line
}

function commentText(comment: string | null | undefined): string {
  if (!comment) return ''
  return comment.split('\n').map(uncomment).join('\n').trim()
}

function toComment(text: string): string {
  return text
    .split('\n')
    .map((l) => (l ? ` ${l}` : ''))
    .join('\n')
}

function headerText(lines: string[]): string {
  return lines
    .map((l) => uncomment(l).trimEnd())
    .join('\n')
    .trim()
}

/** A commented-out rule: "- DOMAIN,a.com,DIRECT # note". */
function parseDisabled(line: string): { raw: string; note: string } | null {
  const m = /^-\s+(.+)$/.exec(line.trim())
  if (!m) return null
  let body = m[1]!
  let note = ''
  const hash = body.search(/\s#/)
  if (hash >= 0) {
    note = body
      .slice(hash)
      .replace(/^\s#\s?/, '')
      .trim()
    body = body.slice(0, hash)
  }
  body = body.trim().replace(/^(['"])(.*)\1$/, '$2')
  if (!body.includes(',') || !ruleType(body.split(',')[0]!.trim())) return null
  return { raw: body, note }
}

/** Stable ids from content and occurrence, so React and drag state survive re-parsing. */
function idMaker() {
  const seen = new Map<string, number>()
  return (key: string) => {
    const n = (seen.get(key) ?? 0) + 1
    seen.set(key, n)
    return n === 1 ? key : `${key}#${n}`
  }
}

export function readRows(seq: YAMLSeq | null): RuleRow[] {
  if (!seq) return []
  const rows: RuleRow[] = []
  const id = idMaker()

  // Adds the rows of a comment block. Returns whether a blank line follows it.
  const block = (comment: string | null | undefined, blank: boolean): boolean => {
    if (!comment) return blank
    let open: HeaderRow | null = null
    const close = (h: HeaderRow | null): null => {
      if (h) {
        h.text = headerText(h.lines!)
        h.id = id(`h:${h.text}`)
      }
      return null
    }
    for (const line of comment.split('\n')) {
      const text = uncomment(line)
      if (!text.trim()) {
        open = close(open)
        blank = true
        continue
      }
      const off = parseDisabled(text)
      if (off) {
        open = close(open)
        rows.push({
          kind: 'rule',
          id: id(`r:${off.raw}`),
          raw: off.raw,
          note: off.note,
          index: -1,
          node: null,
          disabled: true,
          blank,
          lines: [line],
        })
      } else if (open) {
        open.lines!.push(line)
      } else {
        open = { kind: 'header', id: '', text: '', blank, lines: [line] }
        rows.push(open)
      }
      blank = false
    }
    close(open)
    return blank
  }

  seq.items.forEach((item, index) => {
    const node = isScalar(item) ? item : null
    const meta = item as {
      commentBefore?: string | null
      comment?: string | null
      spaceBefore?: boolean
    }
    // Before the first item the parser attaches comments to the list itself.
    let blank = index === 0 ? block(seq.commentBefore, false) : Boolean(meta.spaceBefore)
    blank = block(meta.commentBefore, blank)
    const v = node?.value
    const raw =
      typeof v === 'string'
        ? v
        : typeof v === 'number' || typeof v === 'boolean'
          ? String(v)
          : node
            ? ''
            : String(item)
    rows.push({
      kind: 'rule',
      id: id(`r:${raw}`),
      raw,
      note: commentText(meta.comment),
      index,
      node,
      blank,
    })
  })
  block(seq.comment, false)
  return rows
}

function headerLines(row: HeaderRow): string[] {
  if (row.lines && headerText(row.lines) === row.text) return row.lines
  return row.text
    .split('\n')
    .filter((l) => l.trim())
    .map((l) => ` ${l.trim()}`)
}

function disabledLines(row: RuleItem): string[] {
  const kept = row.lines?.length === 1 ? parseDisabled(uncomment(row.lines[0]!)) : null
  if (kept && kept.raw === row.raw && kept.note === row.note) return row.lines!
  return [` - ${row.raw}${row.note ? ` # ${row.note}` : ''}`]
}

/** Rewrites seq from rows. Unchanged rules and comments keep their exact text. */
export function writeRows(seq: YAMLSeq, rows: RuleRow[]) {
  // A blank line between the last comment and the next key belongs to the list.
  const tailBlank = typeof seq.comment === 'string' && seq.comment.endsWith('\n')
  const items: Scalar[] = []
  let block: string[] = []
  let blockBlank = false
  let last: 'header' | 'disabled' | null = null
  seq.commentBefore = null
  seq.comment = null
  for (const row of rows) {
    if (row.kind === 'header' || row.disabled) {
      const own = row.kind === 'header' ? headerLines(row) : disabledLines(row)
      if (own.length === 0) continue
      if (block.length === 0) blockBlank = Boolean(row.blank)
      // Two headers in a row need a blank line, or they read back as one.
      else if (row.blank || (row.kind === 'header' && last === 'header')) block.push('')
      block.push(...own)
      last = row.kind === 'header' ? 'header' : 'disabled'
      continue
    }
    const node = row.node && String(row.node.value) === row.raw ? row.node : new Scalar(row.raw)
    if (node !== row.node || commentText(node.comment) !== row.note)
      node.comment = row.note ? toComment(row.note) : null
    let comment: string | null = null
    let space = Boolean(row.blank)
    if (block.length > 0) {
      if (row.blank) block.push('')
      comment = block.join('\n')
      space = blockBlank
    }
    if (items.length === 0) {
      seq.commentBefore = comment
      node.commentBefore = null
      node.spaceBefore = false
    } else {
      node.commentBefore = comment
      node.spaceBefore = space
    }
    block = []
    blockBlank = false
    last = null
    items.push(node)
  }
  if (block.length > 0) seq.comment = block.join('\n') + (tailBlank ? '\n' : '')
  seq.items = items
  seq.flow = false
}

/** The section each row belongs to, by position. Disabled rules count separately. */
export function sections(
  rows: RuleRow[],
): { id: string; title: string; start: number; count: number; disabled: number }[] {
  const out: { id: string; title: string; start: number; count: number; disabled: number }[] = []
  rows.forEach((row, i) => {
    if (row.kind === 'header')
      out.push({ id: row.id, title: headerTitle(row.text), start: i, count: 0, disabled: 0 })
    else if (out.length > 0) out[out.length - 1]![row.disabled ? 'disabled' : 'count']++
  })
  return out
}

/**
 * Adds rules at the top of the list, or first in the section under a header.
 * Returns the row index of the first one.
 */
export function insertRules(rows: RuleRow[], raws: string[], section?: string | null): number {
  const at = section ? rows.findIndex((r) => r.kind === 'header' && r.id === section) + 1 : 0
  const next = rows[at]
  // Rules added above the first section stay a paragraph of their own.
  if (at === 0 && next?.kind === 'header') rows[at] = { ...next, blank: true }
  const added = raws.map((raw, i): RuleRow => ({
    kind: 'rule',
    id: `new-${i}`,
    raw,
    note: '',
    index: -1,
    node: null,
  }))
  rows.splice(at, 0, ...added)
  return at
}

/** The first line of a header without decoration like "# ==== 广告 ====". */
export function headerTitle(text: string): string {
  const first = text.split('\n')[0] ?? ''
  return first.replace(/^[\s#=*~\-–—>|]+|[\s#=*~\-–—<|]+$/g, '') || first.trim()
}

// ---------------------------------------------------------------------------
// Quick add: turn what people paste into rules.

const IPV4 = /^(\d{1,3})(\.\d{1,3}){3}$/
const IPV4_CIDR = /^(\d{1,3})(\.\d{1,3}){3}\/\d{1,2}$/
const DOMAIN = /^(?:[\p{L}\p{N}_-]+\.)+[\p{L}\p{N}_-]+$/u

function isIPv6(s: string): boolean {
  return s.includes(':') && /^[0-9a-f:.]+(\/\d{1,3})?$/i.test(s)
}

function hostOf(s: string): string | null {
  try {
    const u = new URL(s.includes('://') ? s : `https://${s}`)
    return u.hostname.replace(/^\[|\]$/g, '').toLowerCase()
  } catch {
    return null
  }
}

/**
 * One rule per non-empty line. Full rules are kept (a missing target is
 * filled in); domains, URLs, IPs and geosite codes get a sensible type.
 */
export function quickRules(input: string, target: string): string[] {
  const out: string[] = []
  for (let line of input.split(/\r?\n/)) {
    line = line.trim()
    if (!line || line.startsWith('#')) continue
    const rule = quickRule(line, target)
    if (rule) out.push(rule)
  }
  return out
}

export function quickRule(line: string, target: string): string | null {
  const first = line.split(',')[0]!.trim().toUpperCase()
  if (line.includes(',') && ruleType(first)) {
    const parts = splitRule(line)
    if (parts.type === 'MATCH') return `MATCH,${parts.target || target}`
    if (!parts.target) parts.target = target
    return joinRule(parts)
  }
  const lower = line.toLowerCase()
  if (lower.startsWith('geosite:')) return `GEOSITE,${line.slice(8).trim()},${target}`
  if (lower.startsWith('geoip:'))
    return `GEOIP,${line.slice(6).trim().toUpperCase()},${target},no-resolve`
  if (/^:?\d{1,5}(-\d{1,5})?$/.test(line)) return `DST-PORT,${line.replace(/^:/, '')},${target}`
  if (IPV4.test(line)) return `IP-CIDR,${line}/32,${target},no-resolve`
  if (IPV4_CIDR.test(line)) return `IP-CIDR,${line},${target},no-resolve`
  if (isIPv6(line))
    return `IP-CIDR6,${line.includes('/') ? line : `${line}/128`},${target},no-resolve`
  if (line.startsWith('*.') || line.includes('*')) {
    return `DOMAIN-WILDCARD,${line.toLowerCase()},${target}`
  }
  let domain = line.replace(/^\+?\./, '')
  if (line.includes('://') || line.includes('/')) {
    const host = hostOf(line)
    if (!host) return null
    if (IPV4.test(host)) return `IP-CIDR,${host}/32,${target},no-resolve`
    domain = host.replace(/^www\./, '')
  }
  domain = domain.toLowerCase()
  if (DOMAIN.test(domain)) return `DOMAIN-SUFFIX,${domain},${target}`
  if (/^[\p{L}\p{N}_-]+$/u.test(domain)) return `DOMAIN-KEYWORD,${domain},${target}`
  return null
}
