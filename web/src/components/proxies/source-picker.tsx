import { PlusIcon } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'

import { SourceChecks } from '@/components/library/source-checks'
import { Button } from '@/components/ui/button'
import {
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { SearchInput } from '@/components/ui/input'
import type { Source } from '@/lib/types'
import { finds } from '@/lib/utils'
import { undoable } from '@/store/editor'

import { takeSources } from './use-source'

/** A list as long as this has a field to search it. */
const MANY = 6

/** Lists the sources of the library to pick some for the profile. */
export function SourcePicker({
  choices,
  onNew,
  onDone,
}: {
  /** Sources of the library that the profile does not use yet. */
  choices: Source[]
  onNew: () => void
  onDone: () => void
}) {
  const [search, setSearch] = useState('')
  const [selected, setSelected] = useState<string[]>([])
  const found = choices.filter((s) => finds(search, s.name))
  const picked = choices.filter((s) => selected.includes(s.id))

  const take = () => {
    const description = takeSources(picked)
    if (description === undefined) return
    onDone()
    toast.success(`已添加 ${picked.length} 个来源`, { description, ...undoable() })
  }
  return (
    <DialogContent className="max-w-md">
      <DialogHeader>
        <DialogTitle>添加节点</DialogTitle>
        <DialogDescription>选择节点库中已有的来源，或添加新的节点。</DialogDescription>
      </DialogHeader>
      {choices.length >= MANY && (
        <SearchInput
          placeholder="搜索订阅或自建节点"
          aria-label="搜索节点库"
          value={search}
          onChange={setSearch}
        />
      )}
      <SourceChecks
        sources={found}
        selected={selected}
        onChange={setSelected}
        empty="未找到匹配的来源"
      />
      <DialogFooter>
        <Button className="sm:mr-auto" variant="ghost" onClick={onNew}>
          <PlusIcon />
          新的节点
        </Button>
        <Button disabled={picked.length === 0} onClick={take}>
          添加{picked.length > 0 && ` ${picked.length} 个来源`}
        </Button>
      </DialogFooter>
    </DialogContent>
  )
}
