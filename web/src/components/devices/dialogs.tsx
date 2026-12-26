import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import { OutputPreview } from '@/components/targets/output-preview'
import { DialogFor } from '@/components/ui/dialog'
import type { Device, DeviceSpec } from '@/lib/types'

import { DeviceDialog } from './device-dialog'
import { ImportDialog } from './import-dialog'
import { VisitsDialog } from './visits-dialog'

/** What there is a dialog about: a new device, or something about one. */
export type About =
  | { what: 'add'; start: DeviceSpec }
  | { what: 'edit' | 'preview' | 'visits'; device: Device }
  /** To import its config, once it has moved to another profile by that name if there is one. */
  | { what: 'import'; device: Device; moved?: string | undefined }

/**
 * The dialog about a device. It is not in the row of that, which goes away
 * when the device gets another profile.
 */
export function DeviceDialogs({
  about,
  show,
}: {
  about: About | null
  show: (about: About | null) => void
}) {
  const close = () => show(null)
  /** Says where a device is that has left the list, when no dialog is in the way. */
  const follow = (device: Device, profile: string | undefined) => {
    if (profile !== undefined)
      toast.success(`「${device.name}」已改用「${profile}」`, {
        action: { label: '查看', onClick: () => navigate(`/p/${device.profileId}/devices`) },
      })
  }
  const dismiss = () => {
    close()
    if (about?.what === 'import') follow(about.device, about.moved)
  }
  return (
    <DialogFor value={about} onClose={dismiss}>
      {(about) => {
        switch (about.what) {
          case 'add':
            return (
              <DeviceDialog
                device={null}
                start={about.start}
                onSaved={(device) => show({ what: 'import', device })}
              />
            )
          case 'edit': {
            const { device } = about
            return (
              <DeviceDialog
                device={device}
                start={device}
                onSaved={(saved, profile) => {
                  const moved = saved.profileId === device.profileId ? undefined : profile
                  if (saved.target !== device.target) {
                    show({ what: 'import', device: saved, moved })
                    return
                  }
                  close()
                  follow(saved, moved)
                }}
              />
            )
          }
          case 'import':
            return <ImportDialog device={about.device} onClose={close} />
          case 'preview':
            return <OutputPreview device={about.device} />
          case 'visits':
            return <VisitsDialog device={about.device} />
        }
      }}
    </DialogFor>
  )
}
