import { useQuery } from '@tanstack/react-query'
import { ArrowRightIcon } from 'lucide-react'
import { navigate } from 'wouter/use-browser-location'

import { Button } from '@/components/ui/button'
import { DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { request } from '@/lib/intent'
import { queries } from '@/lib/query'
import type { RuleSet, Source } from '@/lib/types'

/** Why an entry of the library cannot be deleted, with the way to where each profile uses it. */
export function InUse({
  entry: { id, name, users },
  page,
}: {
  entry: Source | RuleSet
  /** The one of a profile that has the likes of it. */
  page: 'proxies' | 'rules'
}) {
  const profiles = useQuery(queries.profiles).data ?? []
  return (
    <DialogContent className="max-w-md">
      <DialogHeader>
        <DialogTitle>“{name}”正在使用，无法删除</DialogTitle>
        <DialogDescription>请先从这些配置中移除并发布。</DialogDescription>
      </DialogHeader>
      <div className="grid gap-2">
        {profiles
          .filter((p) => users.includes(p.name))
          .map((p) => (
            <Button
              key={p.id}
              variant="outline"
              className="justify-between"
              onClick={() => {
                navigate(`/p/${p.id}/${page}`)
                request({ kind: 'use-of', id })
              }}
            >
              <span className="truncate">{p.name}</span>
              <ArrowRightIcon />
            </Button>
          ))}
      </div>
    </DialogContent>
  )
}
