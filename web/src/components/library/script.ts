// The script of a source: what it can start from, where it gets its nodes from,
// and the variables it reads.
import type { Option } from '@/components/ui/menu'

import type { SourceForm } from './model'

const ABOUT = `// env：变量，例如用户名和密码
// 返回节点列表，每项为 Mihomo 格式的节点或节点链接
`

/** What is in the examples until someone says where the nodes are. */
const PLACEHOLDER = 'https://example.com/servers'

/** Examples of scripts, by what they are for at an address. */
const EXAMPLES = {
  /** A page with a table, which mostly has another order of the columns. */
  page: (address: string) => String.raw`${ABOUT}async function main(env) {
  const response = await fetch('${address}')
  const page = await response.text()
  const nodes = []
  for (const [row] of page.matchAll(/<tr[\s\S]*?<\/tr>/g)) {
    const cells = row.match(/<td[\s\S]*?<\/td>/g) ?? []
    // 按表格中各列的顺序填写
    const [name, server, port] = cells.map(text)
    if (!server) continue
    nodes.push({
      name,
      type: 'socks5',
      server,
      port: Number(port),
      username: env.username,
      password: env.password,
    })
  }
  return nodes
}

function text(cell) {
  return cell.replace(/<[^>]*>/g, '').trim()
}
`,
  /** What an API answers. */
  data: (address: string) => `${ABOUT}async function main(env) {
  const response = await fetch('${address}')
  const servers = await response.json()
  // 按接口返回的字段填写
  return servers.map((server) => ({
    name: server.name,
    type: 'socks5',
    server: server.host,
    port: server.port,
    username: env.username,
    password: env.password,
  }))
}
`,
  /** A list that has a server in every line. */
  list: (address: string) => `${ABOUT}async function main(env) {
  const response = await fetch('${address}')
  const list = await response.text()
  const nodes = []
  for (const line of list.split('\\n')) {
    // 按每行的格式填写，例如 1.2.3.4:1080
    const [server, port] = line.trim().split(':')
    if (!port) continue
    nodes.push({
      name: server,
      type: 'socks5',
      server,
      port: Number(port),
      username: env.username,
      password: env.password,
    })
  }
  return nodes
}
`,
}

/** The first address in a script, as on the server, which names the source after it. */
const firstAddress = (script: string): string => /https?:\/\/[^\s'"`]+/.exec(script)?.[0] ?? ''

/** Whether a script still has the address of the examples, where there is nothing. */
export const lacksAddress = (script: string): boolean => script.includes(PLACEHOLDER)

/** Where a script gets its nodes from, as far as it says so; '' before someone has put that in. */
export const addressIn = (script: string): string =>
  lacksAddress(script) ? '' : firstAddress(script)

export type Example = keyof typeof EXAMPLES

/** The examples to choose from. */
export const EXAMPLE_OPTIONS: Option<Example>[] = [
  { value: 'page', label: '网页表格示例' },
  { value: 'data', label: 'JSON 示例' },
  { value: 'list', label: '文本列表示例' },
]

/** The script to start from for an address: there is most to see in the one for a page. */
export function exampleFor(address: string, example: Example = 'page'): string {
  // It goes between quotes.
  const written = address.replace(
    /['"`\\\s]/g,
    (sign) => `%${sign.charCodeAt(0).toString(16).toUpperCase().padStart(2, '0')}`,
  )
  return EXAMPLES[example](written || PLACEHOLDER)
}

/** Which of the examples a script is, for whatever address; undefined when it is none. */
export const exampleIn = (script: string): Example | undefined =>
  EXAMPLE_OPTIONS.find(({ value }) => EXAMPLES[value](firstAddress(script)) === script)?.value

const NAME = String.raw`[A-Za-z_$][\w$]*`

/** Where a script reads a variable: env.a, env['a'], and { a, b } that is env. */
const READS = new RegExp(
  [
    String.raw`\benv\s*\??\.\s*(?<name>${NAME})`,
    String.raw`\benv\s*(?:\?\.\s*)?\[\s*(['"])(?<text>.+?)\2\s*\]`,
    String.raw`\bmain\s*(?:=\s*(?:async\s*)?)?\(\s*\{(?<given>[^{}]*)\}`,
    String.raw`\{(?<taken>[^{}]*)\}\s*=\s*env\b`,
  ].join('|'),
  'g',
)

/** One of several between commas: what is read, whatever it is called from there on. */
const READ = new RegExp(String.raw`^\s*(?:(?<name>${NAME})|(['"])(?<text>.+?)\2)`)

/** The variables that a script reads, as far as that is seen without running it. */
export function mentioned(script: string): string[] {
  const code = script.replace(/^\s*\/\/.*/gm, '')
  const names = [...code.matchAll(READS)].flatMap(({ groups }) => {
    const several = groups?.given ?? groups?.taken
    const each =
      several === undefined ? [groups] : several.split(',').map((s) => READ.exec(s)?.groups)
    return each.flatMap((read) => read?.name ?? read?.text ?? [])
  })
  return [...new Set(names)]
}

/**
 * The variables to fill in, which are those a script reads, in its order, and the `unused` ones
 * that are left from another script. It `asked` for some the last time nothing was wrong with it,
 * before which nobody knows for sure what it has no use for, and may be `asking` for more by now.
 */
export function variablesOf(
  { script, variables }: Pick<SourceForm, 'script' | 'variables'>,
  asked: string[] | null,
  asking: string[] = [],
): { names: string[]; unused: string[] } {
  if (!script.trim()) return { names: [], unused: [] }
  const known = Object.keys(variables)
  const names = [...new Set([...mentioned(script), ...(asked ?? known), ...asking])]
  return { names, unused: known.filter((name) => variables[name]!.value && !names.includes(name)) }
}
