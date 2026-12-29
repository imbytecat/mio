// The script of a source: what it can start from, and the params it asks for.

const ABOUT = `// content：下载的内容
// params：脚本参数，例如用户名和密码
// 返回节点列表，每项为 Mihomo 格式的节点或分享链接
`

/** A script for a page with a table, which mostly takes another order of the columns. */
export const PAGE_EXAMPLE = String.raw`${ABOUT}function main(content, params) {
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
      username: params.username,
      password: params.password,
    })
  }
  return nodes
}

function text(cell) {
  return cell.replace(/<[^>]*>/g, '').trim()
}
`

/** A script for what an API answers. */
export const DATA_EXAMPLE = `${ABOUT}function main(content, params) {
  const servers = JSON.parse(content)
  return servers.map((server) => ({
    name: server.name,
    type: 'socks5',
    server: server.host,
    port: server.port,
    username: params.username,
    password: params.password,
  }))
}
`

/** Whether a param is not for everyone to see, by its name. */
export const isSecret = (name: string): boolean =>
  /pass|pwd|psk|secret|token|key|auth|credential|cookie|密码|密钥|口令|令牌/i.test(name)

/** The params to fill in: those a script asks for, in its order, and what is left from another one. */
export const paramsOf = (asked: string[], filled: Record<string, string>): string[] => [
  ...new Set([...asked, ...Object.keys(filled).filter((name) => filled[name])]),
]
