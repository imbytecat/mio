import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'

import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import {
  Cancel,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  useHold,
} from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { complain } from '@/lib/complain'
import { queries } from '@/lib/query'
import type { Device, DeviceSpec } from '@/lib/types'
import { NAME_LENGTH } from '@/lib/utils'

import { devicesChanged } from './model'
import { SharedNodes } from './shared-nodes'

/** Asks which nodes someone else gets, and what that is called. */
export function ShareNodes({
  share,
  start,
  onSaved,
}: {
  /** The one to edit; null for a new one. */
  share: Device | null
  start: DeviceSpec
  onSaved: (share: Device) => void
}) {
  const [spec, setSpec] = useState(start)
  const library = useQuery(queries.sources)
  const ready = spec.name.trim() !== '' && spec.sources.length > 0
  const save = useMutation({
    mutationFn: () => {
      const wanted = { ...spec, name: spec.name.trim() }
      return share ? api.updateDevice(share.id, wanted) : api.createDevice(wanted)
    },
    onSuccess: devicesChanged,
    onError: complain,
  })
  useHold(save.isPending)
  return (
    <DialogContent className="max-w-lg">
      <DialogHeader>
        <DialogTitle className="wrap-anywhere">
          {share ? `编辑分享“${share.name}”` : '分享节点'}
        </DialogTitle>
      </DialogHeader>
      <form
        className="grid grid-cols-1 gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (ready && !save.isPending) save.mutate(undefined, { onSuccess: onSaved })
        }}
      >
        <Field label="名称" hint="也是对方客户端中显示的订阅名称">
          <Input
            autoFocus={!share}
            value={spec.name}
            maxLength={NAME_LENGTH}
            onChange={(e) => setSpec({ ...spec, name: e.target.value })}
            placeholder="例如 小王的节点"
          />
        </Field>
        <Field group label="节点" hint="对方更新订阅时获取最新的节点，来源中新增的节点也会分享">
          {library.data ? (
            <SharedNodes
              library={library.data}
              shared={spec.sources}
              onChange={(sources) => setSpec({ ...spec, sources })}
            />
          ) : (
            <Awaiting of={library} className="py-8" />
          )}
        </Field>
        <DialogFooter>
          <Cancel />
          <Button type="submit" pending={save.isPending} disabled={!ready}>
            {share ? '保存' : '创建链接'}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
