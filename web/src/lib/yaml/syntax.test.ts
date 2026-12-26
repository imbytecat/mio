import { expect, it } from 'vitest'

import { parseDoc } from './doc'

const BRACKET = '方括号未闭合，或其中的内容有误'
const BRACE = '花括号未闭合，或其中的内容有误'
const COLON = '冒号的位置无效，请检查缩进，或用引号包裹含有冒号的值'

it.each<[text: string, line: number, message: string]>([
  ['x: 1\ny: [a, b\nz: 1\n', 2, BRACKET],
  ['x: [a,\n  b]\ny: {a: 1\nz: 1\n', 3, BRACE],
  ['x:\n  - {a: [1, 2}\n  - b\n', 2, BRACKET],
  ['x: [a "b"]\ny: ["a" "b"]\n', 2, BRACKET],
  ['x: 1\ny: "a\nz: 1\n\nw: 1\n', 2, '引号未闭合'],
  ['x: "a\n  b"\ny: \'a\nz: 1\n', 3, '引号未闭合'],
  ['x: a: b\ny: 1\n', 1, COLON],
  ['x:\n  a: 1\n    b: 2\n', 3, COLON],
  ['x: 1\nnonsense\ny: 1\n', 2, '键的后面缺少冒号'],
  ['x: 1\nnonsense\n', 2, '键的后面缺少冒号'],
  ['x:\n  a: 1\n b: 2\n', 3, '缩进未对齐'],
  ['x:\n  - a\n - b\n', 3, '缩进未对齐'],
  ['x:\n  - a: 1\n   b: 2\n', 3, '缩进未对齐'],
  ['x: 1\ny: - a\n', 2, '列表的位置无效，请检查缩进'],
  ['x:\n\t- a\n', 2, '不能用 Tab 缩进，请改用空格'],
  ['x: 1\ny: @a\n', 2, '内容以特殊字符开头，请用引号包裹'],
  ['x: 1\ny: "a\\/b\\q"\n', 2, '双引号中的转义（\\）无效，请改用单引号'],
  ['x: 1\ny: 1\nx: 2\n', 3, 'x 重复，第 1 行已经写过'],
  ['x:\n  - {a: 1,\n    "a": 2}\n', 3, 'a 重复，第 2 行已经写过'],
  ['x:\n  - *.lan\n', 2, '以 * 开头的内容请用引号包裹'],
  ['x: 1\n---\ny: 1\n', 2, '一份配置只能有一个 YAML 文档，请删除这里的「---」和之后的内容'],
])('says plainly what is wrong with %j', (text, line, message) => {
  const [e] = parseDoc(text).errors
  expect([e?.linePos?.[0].line, e?.message]).toEqual([line, message])
})
