import type { UseMutationResult } from '@tanstack/react-query'
import { RefreshCwIcon } from 'lucide-react'

import { Button } from '@/components/ui/button'

/** Downloads several entries of a library again. */
export function RefreshAll({
  entries,
  refresh,
}: {
  entries: { id: string }[]
  refresh: UseMutationResult<unknown, Error, string[]>
}) {
  if (entries.length < 2) return null
  return (
    <Button
      variant="outline"
      size="sm"
      onClick={() => refresh.mutate(entries.map(({ id }) => id))}
      disabled={refresh.isPending}
    >
      <RefreshCwIcon className={refresh.isPending ? 'animate-spin' : ''} />
      <span className="max-sm:sr-only">全部更新</span>
    </Button>
  )
}
