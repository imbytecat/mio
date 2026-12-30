import { ArrowRightIcon } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { RuleSet, Source } from '@/lib/types'

import { useUses, type Use, type UsePage } from './used-by'

/** Why an entry of the library cannot be deleted, with the way to each place that uses it. */
export function InUse({
  entry,
  page,
  others = [],
}: {
  entry: Source | RuleSet
  page: UsePage
  /** The shares that do. */
  others?: Use[]
}) {
  const uses = useUses(entry, page, others)
  return (
    <DialogContent className="max-w-md">
      <DialogHeader>
        <DialogTitle>无法删除“{entry.name}”</DialogTitle>
        <DialogDescription>
          {others.length === 0
            ? '以下配置正在使用，请先从中移除并发布。'
            : entry.users.length === 0
              ? '以下分享正在使用，请先从中移除，或删除分享。'
              : '以下配置和分享正在使用，请先从中移除，并发布修改后的配置。'}
        </DialogDescription>
      </DialogHeader>
      <div className="grid gap-2">
        {uses.map(({ id, name, icon: Icon, open }) => (
          <Button key={id} variant="outline" className="justify-between" onClick={open}>
            <span className="flex min-w-0 items-center gap-2">
              {Icon && <Icon />}
              <span className="truncate">{name}</span>
            </span>
            <ArrowRightIcon />
          </Button>
        ))}
      </div>
    </DialogContent>
  )
}
