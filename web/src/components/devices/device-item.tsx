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
import type { Dispatch, SetStateAction } from 'react'
import { toast } from 'sonner'

import { useTargets } from '@/components/targets/targets'
import { Button } from '@/components/ui/button'
import { confirm } from '@/components/ui/confirm'
import { Facts, Item } from '@/components/ui/item'
import { DropdownMenuItem, DropdownMenuSeparator, MoreMenu, Tooltip } from '@/components/ui/menu'
import { Badge } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { clientLabel } from '@/lib/client'
import { complain } from '@/lib/complain'
import type { Device } from '@/lib/types'
import { timeAgo } from '@/lib/utils'
import { useEditor } from '@/store/editor'

import type { About } from './dialogs'
import { copyWay } from './import-dialog'
import { devicesChanged, iconOf, stateOf, waysInto } from './model'

const TONES = { quiet: '', warning: 'text-warning', error: 'text-destructive' }

/** Where a device is with its config, when it last asked for it and with what. */
export function DeviceStatus({ device }: { device: Device }) {
  const published = useEditor((s) => s.publishedNumber)
  const { tone, text } = stateOf(device, published)
  const visit = device.lastVisit
  return (
    <Facts
      of={[
        <span className={TONES[tone]}>{text}</span>,
        visit && timeAgo(visit.at),
        visit?.client.name && clientLabel(visit.client),
      ]}
    />
  )
}

export function DeviceItem({
  device,
  show,
}: {
  device: Device
  show: Dispatch<SetStateAction<About | null>>
}) {
  const published = useEditor((s) => s.publishedNumber !== null)
  const name = useEditor((s) => s.name)
  const target = useTargets().data?.find((t) => t.id === device.target)
  const open = (what: Exclude<About['what'], 'add'>) => show({ what, device })

  const rotate = useMutation({
    mutationFn: () => api.rotateDevice(device.id),
    onSuccess: (device) => {
      devicesChanged(device)
      toast.success('已重置配置链接', { description: '请在设备上重新导入。' })
      // Unless there is another dialog by now.
      show((now) => now ?? { what: 'import', device })
    },
    onError: complain,
  })
  const remove = useMutation({
    mutationFn: () => api.deleteDevice(device.id),
    onSuccess: () => {
      devicesChanged()
      toast.success(`已删除「${device.name}」`)
    },
    onError: complain,
  })

  const askRotate = async () => {
    const ok = await confirm({
      title: `重置「${device.name}」的配置链接？`,
      description: '现在的链接立即失效，这台设备需要重新导入。',
      confirm: '重置链接',
      destructive: true,
    })
    if (ok) rotate.mutate()
  }
  const askRemove = async () => {
    const ok = await confirm({
      title: `删除设备「${device.name}」？`,
      description: '它的配置链接会失效，无法继续获取更新。已经下载到设备上的配置不受影响。',
      confirm: '删除',
      destructive: true,
    })
    if (ok) remove.mutate()
  }

  return (
    <Item
      icon={iconOf(device, target)}
      name={device.name}
      marks={target && <Badge variant="outline">{target.name}</Badge>}
      detail={<DeviceStatus device={device} />}
      actions={
        <>
          <Button variant="outline" size="sm" onClick={() => open('import')}>
            <QrCodeIcon />
            导入
          </Button>
          <Tooltip content={target?.command ? '复制命令' : '复制配置链接'}>
            <Button
              variant="ghost"
              size="icon-sm"
              className="max-sm:hidden"
              aria-label={`复制「${device.name}」的${target?.command ? '命令' : '配置链接'}`}
              onClick={() => void copyWay(waysInto(device, target, name))}
            >
              <CopyIcon />
            </Button>
          </Tooltip>
          <MoreMenu label={`管理「${device.name}」`}>
            <DropdownMenuItem onSelect={() => open('edit')}>
              <PencilIcon />
              编辑
            </DropdownMenuItem>
            <DropdownMenuItem disabled={!published} onSelect={() => open('preview')}>
              <EyeIcon />
              {published ? '查看获取到的配置' : '发布后可查看配置'}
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
