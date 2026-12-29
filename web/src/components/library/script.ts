// The script of a source: what it can start from, and the variables it asks for.
import type { SourceForm } from './model'

const ABOUT = `// content：下载的内容
// env：变量，例如用户名和密码
// 返回节点列表，每项为 Mihomo 格式的节点或分享链接
`

/** A script for a page with a table, which mostly takes another order of the columns. */
export const PAGE_EXAMPLE = String.raw`${ABOUT}function main(content, env) {
  const nodes = []
  for (const [row] of content.matchAll(/<tr[\s\S]*?<\/tr>/g)) {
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
`

/** A script for what an API answers. */
export const DATA_EXAMPLE = `${ABOUT}function main(content, env) {
  const servers = JSON.parse(content)
  return servers.map((server) => ({
    name: server.name,
    type: 'socks5',
    server: server.host,
    port: server.port,
    username: env.username,
    password: env.password,
  }))
}
`

/**
 * The variables to fill in, which are those a script asks for, in its order, and the `unused` ones
 * that are left from another script. It `asked` for some the last time nothing was wrong with it,
 * before which nobody knows what it has no use for, and may be `asking` for more by now.
 */
export function variablesOf(
  { script, variables }: Pick<SourceForm, 'script' | 'variables'>,
  asked: string[] | null,
  asking: string[] = [],
): { names: string[]; unused: string[] } {
  if (!script.trim()) return { names: [], unused: [] }
  const known = Object.keys(variables)
  const names = [...new Set([...(asked ?? known), ...asking])]
  return { names, unused: known.filter((name) => variables[name]!.value && !names.includes(name)) }
}
