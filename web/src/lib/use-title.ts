import { useEffect } from 'react'

/** Names the page in the browser's tab and history, the most particular first. */
export function useTitle(...parts: (string | undefined)[]) {
  const title = [...parts, 'Mio'].filter(Boolean).join(' · ')
  useEffect(() => {
    document.title = title
  }, [title])
}
