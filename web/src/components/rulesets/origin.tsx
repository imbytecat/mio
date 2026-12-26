import { parseURL } from './model'

/** Where a list comes from. Phones only have room for its file, which says more than the host. */
export function Origin({ url }: { url: string }) {
  const at = parseURL(url)
  if (!at) return url
  if (!at.file) return at.host
  return (
    <span title={url}>
      <span className="max-sm:hidden">{at.host} · </span>
      {at.file}
    </span>
  )
}
