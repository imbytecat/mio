import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'

import { OutputPreview } from '@/components/output-preview'
import { usePublish } from '@/components/publish-dialog'
import { DialogFor } from '@/components/ui/dialog'
import type { Device, DeviceSpec } from '@/lib/types'

import { DeviceDialog } from './device-dialog'
import { ImportDialog } from './import-dialog'
import { isShare, specOf } from './model'
import { ShareNodes } from './share-nodes'
import { VisitsDialog } from './visits-dialog'

/** What there is a dialog about: a new device or share, or something about one. */
export type About =
  | { what: 'add'; start: DeviceSpec }
  | { what: 'edit' | 'import' | 'preview' | 'visits'; device: Device }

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
  return (
    <DialogFor value={about} onClose={close}>
      {(about) => {
        switch (about.what) {
          case 'add':
            return isShare(about.start) ? (
              <ShareNodes
                share={null}
                start={about.start}
                onSaved={(device) => show({ what: 'import', device })}
              />
            ) : (
              <DeviceDialog
                device={null}
                start={about.start}
                onSaved={(device) => show({ what: 'import', device })}
                onRefused={() => {
                  close()
                  // This says what is wrong.
                  usePublish.setState({ open: true })
                }}
              />
            )
          case 'edit': {
            const { device } = about
            const start = specOf(device)
            return isShare(device) ? (
              <ShareNodes
                share={device}
                start={start}
                onSaved={() => {
                  close()
                  toast.success('已保存')
                }}
              />
            ) : (
              <DeviceDialog
                device={device}
                start={start}
                onSaved={(saved, profile) => {
                  close()
                  if (saved.profileId === device.profileId) return
                  // It has left the list.
                  toast.success(`“${saved.name}”已改用“${profile}”`, {
                    action: {
                      label: '查看',
                      onClick: () => navigate(`/p/${saved.profileId}/devices`),
                    },
                  })
                }}
              />
            )
          }
          case 'import':
            return <ImportDialog device={about.device} />
          case 'preview':
            return <OutputPreview device={about.device} />
          case 'visits':
            return <VisitsDialog device={about.device} />
        }
      }}
    </DialogFor>
  )
}
