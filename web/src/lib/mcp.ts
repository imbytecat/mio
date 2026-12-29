import { McpAccess } from '@/gen/mio/v1/mcp_key_pb'

/** What an agent may do. Each of them includes those before. */
export const permissions = [
  {
    value: 'inspect',
    label: '仅查询',
    access: McpAccess.INSPECT,
    hint: '查看概览、问题和版本，测试分流',
  },
  {
    value: 'read',
    label: '读取配置',
    access: McpAccess.READ,
    hint: '还可以读取 YAML、节点和规则集，其中可能有密码等敏感信息',
  },
  {
    value: 'edit',
    label: '编辑配置',
    access: McpAccess.EDIT,
    hint: '还可以修改配置、节点库和规则库。设备不受影响，由你在面板中发布',
  },
  {
    value: 'publish',
    label: '全部操作',
    access: McpAccess.PUBLISH,
    hint: '面板能做的都可以，包括直接发布。只有密码、登录、密钥和备份除外',
    // What belongs to no profile is for those who may use all of them.
    single: '还可以直接发布，管理使用这份配置的设备',
  },
] as const

export const clients = [
  { value: 'claude', label: 'Claude Code' },
  { value: 'codex', label: 'Codex' },
  { value: 'cursor', label: 'Cursor' },
  { value: 'other', label: '其他' },
] as const

export type McpClient = (typeof clients)[number]['value']

/** The files that have the config of a client. Claude Code is told by a command. */
export const configFiles: Partial<Record<McpClient, string>> = {
  codex: '~/.codex/config.toml',
  cursor: '~/.cursor/mcp.json',
}

/** The client an agent is named after. */
export const clientOf = (name: string): McpClient =>
  clients.find((c) => name.toLowerCase().includes(c.value))?.value ?? 'claude'

/** What to give to a client so that it uses Mio. */
export function mcpConfig(client: McpClient, url: string, secret: string): string {
  const headers = { Authorization: 'Bearer ' + secret }
  if (client === 'claude') {
    return `claude mcp add --scope user --transport http mio ${url} --header "Authorization: ${headers.Authorization}"`
  }
  if (client === 'codex') {
    return [
      '[mcp_servers.mio]',
      'url = ' + JSON.stringify(url),
      'http_headers = { Authorization = ' + JSON.stringify(headers.Authorization) + ' }',
    ].join('\n')
  }
  const mio = client === 'cursor' ? { url, headers } : { type: 'http', url, headers }
  return JSON.stringify({ mcpServers: { mio } }, null, 2)
}
