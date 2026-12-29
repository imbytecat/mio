import { parseURL } from '@/lib/library'

/** Where a list comes from, for a wide screen. */
export function Origin({ url }: { url: string }) {
  const at = parseURL(url)
  return (
    <span data-wide title={url}>
      {at ? [at.host, at.file].filter(Boolean).join(' · ') : url}
    </span>
  )
}
