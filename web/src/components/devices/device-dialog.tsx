import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'

import { useTargets } from '@/components/targets/targets'
import { Button } from '@/components/ui/button'
import { Choices } from '@/components/ui/choices'
import {
  Cancel,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  useHold,
} from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/menu'
import { api } from '@/lib/api'
import { complain } from '@/lib/complain'
import { queries } from '@/lib/query'
import type { Device, DeviceSpec } from '@/lib/types'

import { devicesChanged } from './model'

/** Asks what a device is called and what it runs, for a new one or one there is. */
export function DeviceDialog({
  device,
  start,
  onSaved,
}: {
  /** The device to edit; null to add one. */
  device: Device | null
  /** What a new one is taken to be. */
  start: DeviceSpec
  /** Called once it is saved, with the name of its profile. */
  onSaved: (device: Device, profile: string) => void
}) {
  const [spec, setSpec] = useState<DeviceSpec>(
    device ? { name: device.name, profileId: device.profileId, target: device.target } : start,
  )
  const targets = useTargets().data ?? []
  const profiles = useQuery(queries.profiles).data ?? []
  const ready = spec.name.trim() !== '' && spec.target !== ''
  const chosen = profiles.find((p) => p.id === spec.profileId)
  const save = useMutation({
    mutationFn: () => {
      const wanted = { ...spec, name: spec.name.trim() }
      return device ? api.updateDevice(device.id, wanted) : api.createDevice(wanted)
    },
    onSuccess: devicesChanged,
    onError: complain,
  })
  useHold(save.isPending)
  return (
    <DialogContent className="max-w-md">
      <DialogHeader>
        <DialogTitle>{device ? '编辑设备' : '添加设备'}</DialogTitle>
        <DialogDescription>
          {!device
            ? '每台设备有自己的配置链接，互不影响。'
            : spec.target === device.target
              ? '配置链接不变，设备下次更新时生效。'
              : '更换客户端后，需要在设备上重新导入。'}
        </DialogDescription>
      </DialogHeader>
      <form
        className="grid gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (!ready || save.isPending) return
          save.mutate(undefined, { onSuccess: (saved) => onSaved(saved, chosen?.name ?? '') })
        }}
      >
        <Field label="名称">
          <Input
            autoFocus
            value={spec.name}
            maxLength={60}
            onChange={(e) => setSpec({ ...spec, name: e.target.value })}
            placeholder="例如 手机、笔记本或路由器"
          />
        </Field>
        <Field label="客户端" group>
          <Choices
            value={spec.target}
            onChange={(target) => setSpec({ ...spec, target })}
            options={targets.map((t) => ({
              value: t.id,
              label: t.name,
              hint: `${t.clients}。${t.requires && `需要 ${t.requires}。`}`,
            }))}
          />
        </Field>
        {device && profiles.length > 1 && (
          <Field
            label="使用的配置"
            hint={
              chosen &&
              !chosen.published &&
              `「${chosen.name}」还没有发布。发布后，设备才能获取到内容。`
            }
          >
            <Select
              value={spec.profileId}
              onChange={(profileId) => setSpec({ ...spec, profileId })}
              options={profiles.map((p) => ({ value: p.id, label: p.name }))}
            />
          </Field>
        )}
        <DialogFooter>
          <Cancel />
          <Button type="submit" pending={save.isPending} disabled={!ready}>
            {device ? '保存' : '添加'}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
