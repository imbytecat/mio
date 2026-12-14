// Discard everything except the canonical host *before* it can reach storage
// or the query API. Don't interpret a share link or userinfo as a website.
export function normalizeHost(input: string): string {
  const text = input.trim()
  if (/[\r\n\t\\]/.test(text)) return ''
  const bare = text.replace(/^https?:\/\//i, '')
  const authority = bare.split(/[/?#]/, 1)[0]
  if (!authority || !/^[^:@%\s]+(?::\d+)?$/.test(authority)) return ''
  try {
    const host = new URL('https://' + bare).hostname.replace(/\.$/, '')
    if (host.length > 253 || /^\d+\.\d+\.\d+\.\d+$/.test(host)) return ''
    const valid = host
      .split('.')
      .every((label) => /^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$/.test(label))
    return valid ? host : ''
  } catch {
    return ''
  }
}

// Read back only literal, already normalized hosts. Ignore stale or malformed
// entries rather than copying them back into the next write.
export function readHosts(value: string): string[] {
  try {
    const items: unknown = JSON.parse(value)
    if (Array.isArray(items)) {
      const valid = items.filter(
        (item): item is string =>
          typeof item === 'string' && item !== '' && normalizeHost(item) === item,
      )
      return Array.from(new Set(valid))
    }
  } catch {
    // A broken local copy must not prevent the routing page from rendering.
  }
  return []
}
