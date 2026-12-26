import { useMutation } from '@tanstack/react-query'
import { useRef } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { api } from '@/lib/api'
import { complain } from '@/lib/complain'
import { queries, queryClient } from '@/lib/query'
import type { Profile } from '@/lib/types'
import { uniqueName } from '@/lib/utils'
import { forgetProfile, resolveConflict, useEditor } from '@/store/editor'

/** What to do when the server has something else than the draft edited here. */
export function DraftDialogs() {
  return (
    <>
      <Conflict />
      <Gone />
    </>
  )
}

function Conflict() {
  const conflict = useEditor((s) => s.conflict)
  return (
    <Dialog open={conflict !== null}>
      <DialogContent locked>
        <DialogHeader>
          <DialogTitle>草稿版本冲突</DialogTitle>
          <DialogDescription>
            服务器上已有更新的草稿。可加载最新版本，或用当前修改覆盖服务器草稿。
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={() => resolveConflict('theirs')}>
            加载最新草稿
          </Button>
          <Button onClick={() => resolveConflict('mine')}>覆盖服务器草稿</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** For edits of a profile that was deleted: they can go on in one of their own. */
function Gone() {
  const gone = useEditor((s) => s.status === 'gone')
  const leave = (to: string) => {
    const { profileId } = useEditor.getState()
    if (profileId) forgetProfile(profileId)
    navigate(to, { replace: true })
  }
  // Another try goes on with the profile the last one made.
  const made = useRef<Profile>(null)
  const keep = useMutation({
    mutationFn: async () => {
      const { name, text } = useEditor.getState()
      if (!made.current) {
        // The list from before may still have the one that is gone.
        const others = await queryClient.fetchQuery({ ...queries.profiles, staleTime: 0 })
        const free = uniqueName(
          name,
          others.map((p) => p.name),
        )
        made.current = await api.createProfile(free, {
          case: 'template',
          value: { id: 'blank', sourceIds: [] },
        })
      }
      // As it is, also with an error in its YAML.
      await api.saveDraft(made.current.id, text, made.current.draftRev)
      return made.current
    },
    onSuccess: (p) => {
      made.current = null
      leave(`/p/${p.id}`)
      toast.success(`已另存为「${p.name}」`)
    },
    onError: complain,
  })
  return (
    <Dialog open={gone}>
      <DialogContent locked>
        <DialogHeader>
          <DialogTitle>配置已被删除</DialogTitle>
          <DialogDescription>
            这份配置已在其他地方删除，这里还有没保存的修改。可以把现在的内容另存为新配置，或放弃修改。
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" disabled={keep.isPending} onClick={() => leave('/')}>
            放弃修改
          </Button>
          <Button pending={keep.isPending} onClick={() => keep.mutate()}>
            另存为新配置
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
