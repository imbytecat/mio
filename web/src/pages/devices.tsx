import { useQuery } from '@tanstack/react-query'
import { MonitorSmartphoneIcon, PlusIcon } from 'lucide-react'
import { useState } from 'react'

import { DeviceItem } from '@/components/devices/device-item'
import { DeviceDialogs, type About } from '@/components/devices/dialogs'
import { isLoopback } from '@/components/devices/model'
import { UsageChoice } from '@/components/devices/usage-choice'
import { Notice } from '@/components/form/fields'
import { usePublish } from '@/components/publish-dialog'
import { useTargets } from '@/components/targets/targets'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { Items } from '@/components/ui/item'
import { Card, Empty, SectionHeader } from '@/components/ui/misc'
import { Page } from '@/components/ui/page'
import { useIntentOf } from '@/lib/intent'
import { queries } from '@/lib/query'
import { useEditor } from '@/store/editor'

function Unpublished() {
  const open = usePublish((s) => s.setOpen)
  return (
    <Notice tone="warning">
      <span className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <span className="min-w-0 flex-1">配置还没有发布，设备暂时获取不到内容。</span>
        <Button size="sm" onClick={() => open(true)}>
          去发布
        </Button>
      </span>
    </Notice>
  )
}

/** What gets its config from the profile, each by an address of its own. */
export function DevicesPage() {
  const profileId = useEditor((s) => s.profileId) ?? ''
  const published = useEditor((s) => s.publishedNumber !== null)
  const targets = useTargets().data
  const devices = useQuery({
    ...queries.devices(profileId),
    refetchInterval: 15_000,
  })
  const [about, show] = useState<About | null>(null)
  const list = devices.data ?? []
  const addOne = () =>
    show({
      what: 'add',
      start: {
        name: list.length === 0 ? '我的设备' : '',
        profileId,
        target: list.at(-1)?.target ?? targets?.[0]?.id ?? '',
      },
    })
  useIntentOf('add-device', addOne, devices.isSuccess && targets !== undefined)

  const add = (
    <Button size="sm" onClick={addOne} disabled={!targets}>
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
            为手机、电脑或路由器各添加一台设备，用它自己的配置链接导入客户端。
          </Empty>
        </Card>
      ) : (
        <>
          {!published && <Unpublished />}
          <section className="grid gap-3">
            <SectionHeader
              title="设备"
              count={list.length}
              description="每台设备用自己的配置链接获取更新，可以单独重置或删除。"
              actions={add}
            />
            <Items>
              {list.map((device) => (
                <DeviceItem key={device.id} device={device} show={show} />
              ))}
            </Items>
            {isLoopback() && (
              <p className="text-xs leading-relaxed text-muted-foreground">
                现在打开的是本机地址，配置链接只能在这台电脑上使用。为其他设备导入前，请先用它们能访问的地址打开
                Mio。
              </p>
            )}
          </section>
          <UsageChoice />
        </>
      )}
      <DeviceDialogs about={about} show={show} />
    </Page>
  )
}
