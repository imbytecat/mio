import type { UseQueryResult } from '@tanstack/react-query'
import { CloudAlertIcon } from 'lucide-react'

import { errorMessage, mayPass } from '@/lib/api'

import { Button } from './button'
import { Empty, Loading } from './misc'

type Query = Pick<UseQueryResult, 'error' | 'refetch'>

/**
 * Stands for what queries have not brought yet: it is on its way, or could
 * not be had, for a reason and with a button to try again if that may help.
 */
export function Awaiting({
  of,
  failure = '加载失败',
  className,
}: {
  of: Query | Query[]
  /** What it says when it could not be had. */
  failure?: string
  className?: string
}) {
  const failed = [of].flat().filter((query) => query.error)
  if (failed.length === 0) return <Loading {...(className && { className })} />
  return (
    <Empty
      icon={<CloudAlertIcon />}
      title={failure}
      {...(className && { className })}
      action={
        failed.some((query) => mayPass(query.error)) && (
          <Button
            variant="outline"
            size="sm"
            onClick={() => failed.forEach((query) => void query.refetch())}
          >
            重试
          </Button>
        )
      }
    >
      <span role="alert">{errorMessage(failed[0]!.error)}</span>
    </Empty>
  )
}
