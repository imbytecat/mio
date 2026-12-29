import { ArrowRightIcon } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { RuleSet, Source } from '@/lib/types'

import { useUsers, type UsePage } from './used-by'

/** Why an entry of the library cannot be deleted, with the way to where each profile uses it. */
export function InUse({ entry, page }: { entry: Source | RuleSet; page: UsePage }) {
  const { users, open } = useUsers(entry, page)
  return (
    <DialogContent className="max-w-md">
      <DialogHeader>
        <DialogTitle>无法删除“{entry.name}”</DialogTitle>
        <DialogDescription>这些配置正在使用它，请先从中移除并发布。</DialogDescription>
      </DialogHeader>
      <div className="grid gap-2">
        {users.map((p) => (
          <Button key={p.id} variant="outline" className="justify-between" onClick={() => open(p)}>
            <span className="truncate">{p.name}</span>
            <ArrowRightIcon />
          </Button>
        ))}
      </div>
    </DialogContent>
  )
}
