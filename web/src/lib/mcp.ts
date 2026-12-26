import { McpAccess } from '@/gen/mio/v1/mcp_key_pb'

export const permissions = [
  {
    value: 'inspect',
    label: '仅查询',
    access: McpAccess.INSPECT,
    hint: '查看配置概览、检查结果和版本列表，测试分流。',
  },
  {
    value: 'read',
    label: '读取配置',
    access: McpAccess.READ,
    hint: '可查询并读取节点列表、共享库目录、草稿和已发布的 YAML，内容可能包含敏感信息。',
  },
  {
    value: 'edit',
    label: '编辑草稿',
    access: McpAccess.EDIT,
    hint: '可读取完整配置、校验和保存草稿。发布仍需在面板中完成。',
  },
  {
    value: 'publish',
    label: '编辑并发布',
    access: McpAccess.PUBLISH,
    hint: '可读取完整配置、修改草稿并直接发布。设备下次更新配置时生效。',
  },
] as const

export const clients = [
  { value: 'json', label: '通用 JSON', file: '.mcp.json' },
  { value: 'cursor', label: 'Cursor', file: '.cursor/mcp.json' },
  { value: 'codex', label: 'Codex', file: 'config.toml' },
] as const

export type McpClient = (typeof clients)[number]['value']

export function mcpEndpoint(origin: string): string {
  return new URL('/mcp', origin).href
}

export function mcpConfig(client: McpClient, url: string, secret: string): string {
  const headers = { Authorization: 'Bearer ' + secret }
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
