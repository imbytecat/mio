import { GlobeIcon, ListIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { GroupChecklist } from '@/components/proxies/group-checklist'
import { defaultProviderGroups, groupInfos } from '@/components/proxies/helpers'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field } from '@/components/ui/input'
import type { Source } from '@/lib/types'
import { cn } from '@/lib/utils'
import { apply, refreshInspection, useDoc } from '@/store/editor'

import { addRefs } from './model'

/** Sources of the library this profile does not use yet. */
export function unused(library: Source[] | undefined, used: Set<string>): Source[] {
  return (library ?? []).filter((s) => !used.has(s.id))
}

/** Adds sources of the library to the profile, and the groups that use them. */
export function LibraryPicker({
  sources,
  onClose,
}: {
  /** The sources to choose from. */
  sources: Source[]
  onClose: () => void
}) {
  const doc = useDoc()
  const groups = useMemo(() => groupInfos(doc), [doc])
  const [picked, setPicked] = useState<string[]>(() =>
    sources.length === 1 ? [sources[0]!.id] : [],
  )
  const [chosenGroups, setChosenGroups] = useState(() => defaultProviderGroups(groups))

  const add = () => {
    const chosen = sources.filter((s) => picked.includes(s.id))
    let names: string[] = []
    const ok = apply(
      (d) => {
        names = addRefs(d, chosen, chosenGroups)
      },
      `从订阅库添加 ${chosen.map((s) => s.name).join('、')}`,
    )
    if (!ok) {
      toast.error('YAML 有语法错误，请先在 YAML 页修复')
      return
    }
    void refreshInspection()
    toast.success(names.length === 1 ? `已添加「${names[0]}」` : `已添加 ${names.length} 项`)
    onClose()
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>从订阅库添加</DialogTitle>
          <DialogDescription>
            订阅库里的订阅和手动节点所有配置共用，在一处修改，用到它的配置都跟着变。
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-5">
          <div className="grid max-h-64 gap-px overflow-y-auto rounded-lg border p-1">
            {sources.map((s) => {
              const checked = picked.includes(s.id)
              return (
                <label
                  key={s.id}
                  className="flex min-w-0 cursor-pointer items-center gap-2.5 rounded-md px-2 py-1.5 text-sm hover:bg-accent"
                >
                  <input
                    type="checkbox"
                    className="size-4 shrink-0 accent-primary"
                    checked={checked}
                    onChange={(e) =>
                      setPicked((p) =>
                        e.target.checked ? [...p, s.id] : p.filter((id) => id !== s.id),
                      )
                    }
                  />
                  <span className="text-muted-foreground [&_svg]:size-3.5">
                    {s.kind === 'subscription' ? <GlobeIcon /> : <ListIcon />}
                  </span>
                  <span className="truncate">{s.name}</span>
                  <span
                    className={cn(
                      'ml-auto shrink-0 text-xs',
                      s.state.status === 'error' ? 'text-destructive' : 'text-muted-foreground',
                    )}
                  >
                    {s.state.status === 'error'
                      ? '无法读取'
                      : s.state.status === 'pending'
                        ? '正在下载'
                        : `${s.state.count} 个节点`}
                  </span>
                </label>
              )
            })}
          </div>
          <Field label="加入策略组" hint="勾选的策略组会通过 use 引用这些节点。">
            <GroupChecklist groups={groups} value={chosenGroups} onChange={setChosenGroups} />
          </Field>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            取消
          </Button>
          <Button onClick={add} disabled={picked.length === 0}>
            添加{picked.length > 1 ? ` ${picked.length} 项` : ''}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
