import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'

import { Button } from '@/components/ui/button'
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
import { api, publishDiagnostics } from '@/lib/api'
import { complain } from '@/lib/complain'
import { queries } from '@/lib/query'
import type { Device, DeviceSpec } from '@/lib/types'
import { NAME_LENGTH } from '@/lib/utils'
import { saveFirst, useEditor } from '@/store/editor'

import { devicesChanged } from './model'

/**
 * Asks what a device is called and which profile it has, for a new one or one
 * there is. A profile that was never published is with its first device.
 */
export function DeviceDialog({
  device,
  start,
  onSaved,
  onRefused,
}: {
  /** The device to edit; null to add one. */
  device: Device | null
  /** What a new one is taken to be. */
  start: DeviceSpec
  /** Called once it is saved, with the name of its profile. */
  onSaved: (device: Device, profile: string) => void
  /** Called when the open profile cannot be published for a new one. */
  onRefused?: () => void
}) {
  const [spec, setSpec] = useState<DeviceSpec>(
    device ? { name: device.name, profileId: device.profileId } : start,
  )
  const profiles = useQuery(queries.profiles).data ?? []
  const ready = spec.name.trim() !== ''
  const chosen = profiles.find((p) => p.id === spec.profileId)
  const publishes = chosen?.published === null
  const save = useMutation({
    mutationFn: async () => {
      const wanted = { ...spec, name: spec.name.trim() }
      if (device) return api.updateDevice(device.id, wanted)
      // What is published has to be on the server.
      if (useEditor.getState().publishedNumber === null) await saveFirst()
      return api.createDevice(wanted)
    },
    onSuccess: devicesChanged,
    onError: (err) => {
      if (onRefused && publishDiagnostics(err)) onRefused()
      else complain(err)
    },
  })
  useHold(save.isPending)
  return (
    <DialogContent className="max-w-md">
      <DialogHeader>
        <DialogTitle>{device ? '编辑设备' : '添加设备'}</DialogTitle>
        {!device && publishes && (
          <DialogDescription>配置还没有发布，会同时发布第 1 版。</DialogDescription>
        )}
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
            maxLength={NAME_LENGTH}
            onChange={(e) => setSpec({ ...spec, name: e.target.value })}
            placeholder="例如 手机"
          />
        </Field>
        {device && profiles.length > 1 && (
          <Field
            label="使用的配置"
            hint={
              spec.profileId !== device.profileId &&
              `设备下次更新时生效，不用重新导入${publishes ? '。这份配置会同时发布第 1 版' : ''}`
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
