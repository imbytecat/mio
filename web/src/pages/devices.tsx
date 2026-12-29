import { useQuery } from '@tanstack/react-query'
import { MonitorSmartphoneIcon, PlusIcon } from 'lucide-react'
import { useState } from 'react'

import { ManagedDevice } from '@/components/devices/device-item'
import { DeviceDialogs, type About } from '@/components/devices/dialogs'
import { newDevice } from '@/components/devices/model'
import { UsageChoice } from '@/components/devices/usage-choice'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { Items } from '@/components/ui/item'
import { Card, Empty, SectionHeader } from '@/components/ui/misc'
import { Page } from '@/components/ui/page'
import { useIntentOf } from '@/lib/intent'
import { queries } from '@/lib/query'
import { useEditor } from '@/store/editor'

/** What gets its config from the profile, each by an address of its own. */
export function DevicesPage() {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const devices = useQuery({
    ...queries.devices(profileId),
    refetchInterval: 15_000,
  })
  const [about, show] = useState<About | null>(null)
  const list = devices.data ?? []
  const addOne = () => show({ what: 'add', start: newDevice(list, profileId) })
  useIntentOf('add-device', addOne, devices.isSuccess)

  const add = (
    <Button size="sm" onClick={addOne}>
      <PlusIcon />
      添加设备
    </Button>
  )
  return (
    <Page>
      {!devices.data ? (
        <Awaiting of={devices} className="py-16" />
      ) : list.length === 0 ? (
        <Card>
          <Empty icon={<MonitorSmartphoneIcon />} title="暂无设备" action={add}>
            添加手机、电脑或路由器，扫描二维码即可导入配置。
          </Empty>
        </Card>
      ) : (
        <>
          <section className="grid gap-3">
            <SectionHeader title="设备" count={list.length} actions={add} />
            <Items>
              {list.map((device) => (
                <ManagedDevice key={device.id} device={device} show={show} />
              ))}
            </Items>
          </section>
          <UsageChoice />
        </>
      )}
      <DeviceDialogs about={about} show={show} />
    </Page>
  )
}
