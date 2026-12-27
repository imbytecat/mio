import {
  isMap,
  isScalar,
  Scalar,
  visit,
  type Document,
  type ErrorCode,
  type LineCounter,
} from 'yaml'

// Syntax errors in plain words, and where to look for them, both as the
// server has them; see internal/yaml/tree/read.go.

const PLAIN: Partial<Record<ErrorCode, string>> = {
  BAD_DQ_ESCAPE: '双引号中的转义（\\）无效，请改用单引号',
  BAD_INDENT: '缩进未对齐',
  BAD_SCALAR_START: '内容以特殊字符开头，请用引号包裹',
  BLOCK_AS_IMPLICIT_KEY: '冒号的位置无效，请检查缩进，或用引号包裹含有冒号的值',
  BLOCK_IN_FLOW: '括号未闭合，或其中的内容有误',
  MISSING_CHAR: '缺少空格或换行',
  MULTILINE_IMPLICIT_KEY: '键的后面缺少冒号',
  MULTIPLE_DOCS: '一份配置只能有一个 YAML 文档，请删除这里的“---”和之后的内容',
  TAB_AS_INDENT: '不能用 Tab 缩进，请改用空格',
  UNEXPECTED_TOKEN: '有多余的内容',
}

/** For messages that say more than their code. */
const PLAINER: [RegExp, string][] = [
  [/^Missing closing/, '引号未闭合'],
  [/^(?!Unexpected).*flow sequence/i, '方括号未闭合，或其中的内容有误'],
  [/^(?!Unexpected).*flow map/i, '花括号未闭合，或其中的内容有误'],
  [/^Implicit map keys/, '键的后面缺少冒号'],
  [/^(A block sequence|Sequence item)/, '缩进未对齐'],
  [/^Unexpected block-seq-ind/, '列表的位置无效，请检查缩进'],
]

const QUOTED = new Set<unknown>([Scalar.QUOTE_SINGLE, Scalar.QUOTE_DOUBLE])

/** Says the parser's errors plainly. What no one is likely to write stays as the parser says it. */
export function explain({ contents, errors, warnings }: Document, lines: LineCounter) {
  const all = [...errors, ...warnings]
  if (all.length === 0) return
  /** Where the brackets and quotes were opened that end, or should, at an offset. */
  const opened = new Map<number, number>()
  /** The colons that make a mapping of the value at an offset. */
  const colons = new Map<number, number>()
  /** What is wrong with the keys at an offset. */
  const repeated = new Map<number, string>()
  visit(contents, {
    Value: (_, node) => {
      const [start, end] = node.range ?? [0, 0]
      if (isScalar(node) ? QUOTED.has(node.type) : node.flow) {
        if (!opened.has(end)) opened.set(end, start)
      } else if (isMap(node)) {
        const key = node.items[0]?.key
        if (isScalar(key) && key.range) colons.set(start, key.range[1])
      }
      if (!isMap(node)) return
      const written = new Map<unknown, number>()
      for (const { key } of node.items) {
        if (!isScalar(key) || !key.range) continue
        const line = written.get(key.value)
        if (line === undefined) written.set(key.value, lines.linePos(key.range[0]).line)
        else repeated.set(key.range[0], `${String(key.value)} 重复，第 ${line} 行已经写过`)
      }
    },
  })
  for (const e of all) {
    const { code, message } = e
    const [noticed] = e.pos
    const at = /^Missing closing| end with a /.test(message)
      ? opened.get(noticed)
      : message.startsWith('Nested mappings')
        ? colons.get(noticed)
        : noticed
    e.message =
      (code === 'DUPLICATE_KEY' && repeated.get(noticed)) ||
      (PLAINER.find(([says]) => says.test(message))?.[1] ?? PLAIN[code] ?? message)
    e.linePos = [lines.linePos(at ?? noticed)]
  }
}
