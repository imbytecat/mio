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
import {
  DropdownMenuItem,
  DropdownMenuSeparator,
  MoreMenu,
  SwitchItem,
  Tooltip,
} from '@/components/ui/menu'
import { Off, type Tone } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { clientLabel } from '@/lib/client'
import { complain } from '@/lib/complain'
import type { Device } from '@/lib/types'
import { timeAgo } from '@/lib/utils'
import { useEditor } from '@/store/editor'

import type { About } from './dialogs'
import { copyLink, devicesChanged, iconOf, isShare, linkName, specOf, stateOf } from './model'

const TEXT: Partial<Record<Tone, string>> = { amber: 'text-warning', red: 'text-destructive' }

/** A device with where it is with what it gets, when it last asked for that and with what. */
export function DeviceItem({
  device,
  ...props
}: { device: Device } & Pick<ComponentProps<typeof Item>, 'actions' | 'note' | 'onOpen'>) {
  const published = useEditor((s) => s.publishedNumber)
  const { tone, text } = stateOf(device, published)
  const off = device.disabled
  const visit = device.lastVisit
  return (
    <Item
      icon={iconOf(device)}
      dot={{ tone }}
      name={device.name}
      off={off && <Off />}
      detail={
        <Facts
          of={[
            <span className={off ? '' : TEXT[tone]}>{text}</span>,
            visit && timeAgo(visit.at),
            visit?.client.name && clientLabel(visit.client),
          ]}
        />
      }
      {...props}
    />
  )
}

/** A device or a share with all there is to do with it. */
export function ManagedDevice({
  device,
  note,
  show,
}: {
  device: Device
  /** What a share is of. */
  note?: string
  show: Dispatch<SetStateAction<About | null>>
}) {
  const open = (what: Exclude<About['what'], 'add'>) => show({ what, device })
  const share = isShare(device)
  const link = linkName(device)

  const change = useMutation({
    mutationFn: (disabled: boolean) => api.updateDevice(device.id, { ...specOf(device), disabled }),
    onSuccess: (saved, off) => {
      devicesChanged(saved)
      toast.success(`已${off ? '停用' : '启用'}“${device.name}”`, {
        ...(off && {
          description: share
            ? '对方将无法继续更新，已获取的节点仍可使用'
            : '设备将无法继续更新配置，已下载的配置仍可使用',
          action: { label: '撤销', onClick: () => change.mutate(false) },
        }),
      })
    },
    onError: complain,
  })

  const rotate = useMutation({
    mutationFn: () => api.rotateDevice(device.id),
    onSuccess: (device) => {
      devicesChanged(device)
      toast.success(`已重置${link}`)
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
      title: `重置“${device.name}”的${link}？`,
      description: share
        ? '现有链接将立即失效，对方需要重新添加订阅。'
        : '现有链接将立即失效，设备需要重新导入。',
      confirm: '重置链接',
      destructive: true,
    })
    if (ok) rotate.mutate()
  }
  const askRemove = async () => {
    const ok = await confirm({
      title: `删除${share ? '分享' : '设备'}“${device.name}”？`,
      description: share
        ? '对方将无法继续更新，已获取的节点仍可使用。'
        : '设备将无法继续更新配置，已下载的配置仍可使用。',
      confirm: '删除',
      destructive: true,
    })
    if (ok) remove.mutate()
  }

  return (
    <DeviceItem
      device={device}
      note={note}
      onOpen={share ? () => open('edit') : undefined}
      actions={
        <>
          <Button variant="outline" size="sm" onClick={() => open('import')}>
            <QrCodeIcon />
            {share ? '查看链接' : '导入'}
          </Button>
          <Tooltip content={`复制${link}`}>
            <Button
              variant="ghost"
              size="icon-sm"
              className="max-sm:hidden"
              aria-label={`复制“${device.name}”的${link}`}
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
            {!share && (
              <DropdownMenuItem onSelect={() => open('preview')}>
                <EyeIcon />
                查看配置
              </DropdownMenuItem>
            )}
            <DropdownMenuItem onSelect={() => open('visits')}>
              <HistoryIcon />
              访问记录
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <SwitchItem off={device.disabled} onSwitch={(off) => change.mutate(off)} />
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
