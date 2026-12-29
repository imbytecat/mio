import { useMutation } from '@tanstack/react-query'
import {
  CopyIcon,
  EyeIcon,
  HistoryIcon,
  PencilIcon,
  QrCodeIcon,
  RotateCcwKeyIcon,
  Trash2Icon,
} from 'lucide-react'
import type { ComponentProps, Dispatch, SetStateAction } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { Facts, Item } from '@/components/ui/item'
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu, Tooltip } from '@/components/ui/menu'
import type { Tone } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { clientLabel } from '@/lib/client'
import { complain } from '@/lib/complain'
import type { Device } from '@/lib/types'
import { timeAgo } from '@/lib/utils'
import { useEditor } from '@/store/editor'

import type { About } from './dialogs'
import { copyLink, devicesChanged, iconOf, stateOf } from './model'

const TEXT: Partial<Record<Tone, string>> = { amber: 'text-warning', red: 'text-destructive' }

/** A device with where it is with its config, when it last asked for it and with what. */
export function DeviceItem({
  device,
  ...props
}: { device: Device } & Pick<ComponentProps<typeof Item>, 'actions' | 'onOpen'>) {
  const published = useEditor((s) => s.publishedNumber)
  const { tone, text } = stateOf(device, published)
  const visit = device.lastVisit
  return (
    <Item
      icon={iconOf(device)}
      dot={{ tone }}
      name={device.name}
      detail={
        <Facts
          of={[
            <span className={TEXT[tone]}>{text}</span>,
            visit && timeAgo(visit.at),
            visit?.client.name && clientLabel(visit.client),
          ]}
        />
      }
      {...props}
    />
  )
}

/** A device with all there is to do with it. */
export function ManagedDevice({
  device,
  show,
}: {
  device: Device
  show: Dispatch<SetStateAction<About | null>>
}) {
  const open = (what: Exclude<About['what'], 'add'>) => show({ what, device })

  const rotate = useMutation({
    mutationFn: () => api.rotateDevice(device.id),
    onSuccess: (device) => {
      devicesChanged(device)
      toast.success('已重置配置链接')
      // Unless there is another dialog by now.
      show((now) => now ?? { what: 'import', device })
    },
    onError: complain,
  })
  const remove = useMutation({
    mutationFn: () => api.deleteDevice(device.id),
    onSuccess: () => {
      devicesChanged()
      toast.success(`已删除“${device.name}”`)
    },
    onError: complain,
  })

  const askRotate = async () => {
    const ok = await confirm({
      title: `重置“${device.name}”的配置链接？`,
      description: '现有链接立即失效，这台设备需要重新导入。',
      confirm: '重置链接',
      destructive: true,
    })
    if (ok) rotate.mutate()
  }
  const askRemove = async () => {
    const ok = await confirm({
      title: `删除设备“${device.name}”？`,
      description: '这台设备无法再更新配置，已下载的配置仍可使用。',
      confirm: '删除',
      destructive: true,
    })
    if (ok) remove.mutate()
  }

  return (
    <DeviceItem
      device={device}
      actions={
        <>
          <Button variant="outline" size="sm" onClick={() => open('import')}>
            <QrCodeIcon />
            导入
          </Button>
          <Tooltip content="复制配置链接">
            <Button
              variant="ghost"
              size="icon-sm"
              className="max-sm:hidden"
              aria-label={`复制“${device.name}”的配置链接`}
              onClick={() => void copyLink(device)}
            >
              <CopyIcon />
            </Button>
          </Tooltip>
          <MoreMenu label={`管理“${device.name}”`}>
            <DropdownMenuItem onSelect={() => open('edit')}>
              <PencilIcon />
              编辑
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => open('preview')}>
              <EyeIcon />
              查看配置
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => open('visits')}>
              <HistoryIcon />
              访问记录
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => void askRotate()}>
              <RotateCcwKeyIcon />
              重置链接
            </DropdownMenuItem>
            <DropdownMenuItem destructive onSelect={() => void askRemove()}>
              <Trash2Icon />
              删除
            </DropdownMenuItem>
          </MoreMenu>
        </>
      }
    />
  )
}
