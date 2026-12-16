import { describe, expect, it } from 'vitest'

import { McpAccess } from '@/gen/mio/v1/mcp_key_pb'

import { mcpConfig, mcpEndpoint, permissions } from './mcp'

describe('MCP connection settings', () => {
  const url = 'https://mio.example.org:8443/mcp'
  const secret = 'test-key'
  const headers = { Authorization: 'Bearer ' + secret }
  it('uses the current origin without copying the page path or query', () => {
    expect(mcpEndpoint('https://mio.example.org:8443/settings?preview=1#fragment')).toBe(url)
    expect(mcpEndpoint('http://[::1]:8787/')).toBe('http://[::1]:8787/mcp')
  })
  it('includes the complete bearer credential in portable and Cursor JSON', () => {
    expect(JSON.parse(mcpConfig('json', url, secret))).toEqual({
      mcpServers: { mio: { type: 'http', url, headers } },
    })
    expect(JSON.parse(mcpConfig('cursor', url, secret))).toEqual({
      mcpServers: { mio: { url, headers } },
    })
  })
  it('produces a Codex Streamable HTTP entry with one static authorization header', () => {
    expect(mcpConfig('codex', url, secret)).toBe(
      '[mcp_servers.mio]\nurl = "https://mio.example.org:8443/mcp"\nhttp_headers = { Authorization = "Bearer test-key" }',
    )
  })
  it('orders permissions from inspection to publication', () => {
    expect(permissions.map((item) => item.access)).toEqual([
      McpAccess.INSPECT,
      McpAccess.READ,
      McpAccess.EDIT,
      McpAccess.PUBLISH,
    ])
  })
})
