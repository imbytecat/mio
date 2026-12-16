import type { ClientInfo } from './types'

/** Use only server-supplied fields. An unknown client has no reliable version. */
export function clientLabel(client: ClientInfo | undefined, fallback = '未知客户端') {
  const name = client?.name ? [client.name, client.version].filter(Boolean).join(' ') : fallback
  return [name, client?.os].filter(Boolean).join(' · ')
}
